-- agent_ingest_events: writes one batch of agent events. Called only by the
-- agent-events Edge Function (service role) after it has authenticated the
-- agent. Each event is applied on its own: a bad event is rejected with a
-- reason and the rest of the batch still lands.
--
-- Idempotent: cues are unique per (feed, event_uid) and breaks per
-- (feed, break_uid), so a batch that is resent after a timeout only
-- produces duplicates, never double rows.
--
-- Event shape: packages/schema/agent-events.schema.json.

create function public.agent_ingest_events(p_agent_id uuid, p_events jsonb)
returns jsonb
language plpgsql
set search_path = ''
as $$
declare
  e          jsonb;
  c          jsonb;
  b          jsonb;
  s          jsonb;
  v_uid      text;
  v_type     text;
  v_feed     uuid;
  v_org      uuid;
  v_rows     int;
  accepted   int := 0;
  duplicates int := 0;
  rejected   jsonb := '[]'::jsonb;
begin
  if jsonb_typeof(p_events) is distinct from 'array' then
    raise exception 'events must be an array';
  end if;

  for e in select * from jsonb_array_elements(p_events)
  loop
    v_uid  := e ->> 'uid';
    v_type := e ->> 'type';
    begin
      if v_uid is null or v_type is null or e ->> 'feed_id' is null then
        raise exception 'uid, type and feed_id are required';
      end if;

      -- The feed must belong to this agent.
      select f.id, f.org_id into v_feed, v_org
      from public.feeds f
      where f.id = (e ->> 'feed_id')::uuid and f.agent_id = p_agent_id;
      if v_feed is null then
        raise exception 'feed % is not assigned to this agent', e ->> 'feed_id';
      end if;

      case v_type
      when 'cue' then
        c := e -> 'cue';
        if c is null then raise exception 'cue event without cue'; end if;
        insert into public.cue_events (
          org_id, feed_id, agent_id, event_uid, received_at, splice_time, splice_time_pts,
          pts_adjustment, pid, command, command_type, crc_ok, error, event_id,
          segmentation_type_id, is_out, summary, decoded, raw_hex, output_actions)
        values (
          v_org, v_feed, p_agent_id, v_uid,
          (c ->> 'received_at')::timestamptz,
          (c ->> 'splice_time')::timestamptz,
          (c ->> 'splice_time_pts')::bigint,
          coalesce((c ->> 'pts_adjustment')::bigint, 0),
          (c ->> 'pid')::int,
          c ->> 'command',
          (c ->> 'command_type')::smallint,
          (c ->> 'crc_ok')::boolean,
          nullif(c ->> 'error', ''),
          coalesce((c -> 'splice_insert' ->> 'event_id')::bigint, (c -> 'segmentations' -> 0 ->> 'event_id')::bigint),
          (c -> 'segmentations' -> 0 ->> 'type_id')::smallint,
          coalesce((e ->> 'is_out')::boolean, false),
          coalesce(e ->> 'summary', ''),
          c,
          coalesce(c ->> 'raw_hex', ''),
          coalesce(e -> 'output_actions', '{}'::jsonb))
        on conflict (feed_id, event_uid) do nothing;

      when 'break_started' then
        b := e -> 'break';
        if b is null then raise exception 'break event without break'; end if;
        insert into public.breaks (
          org_id, feed_id, break_uid, kind, event_id, segmentation_type_id, segmentation_type_name,
          status, start_at, start_pts, planned_seconds, auto_return, repeats)
        values (
          v_org, v_feed, b ->> 'uid', b ->> 'kind', (b ->> 'event_id')::bigint,
          (b ->> 'segmentation_type_id')::smallint, b ->> 'segmentation_type_name',
          'open', (b ->> 'start')::timestamptz, (b ->> 'start_pts')::bigint,
          (b ->> 'planned_seconds')::double precision, coalesce((b ->> 'auto_return')::boolean, false),
          coalesce((b ->> 'repeats')::int, 0))
        on conflict (feed_id, break_uid) do nothing;

      when 'break_completed', 'break_cancelled' then
        b := e -> 'break';
        if b is null then raise exception 'break event without break'; end if;
        -- Upsert: works even if the start never arrived (queue overflow).
        -- Only an open break is closed, so a resent end is a duplicate.
        insert into public.breaks (
          org_id, feed_id, break_uid, kind, event_id, segmentation_type_id, segmentation_type_name,
          status, start_at, start_pts, planned_seconds, auto_return, end_at, end_pts,
          actual_seconds, end_reason, repeats)
        values (
          v_org, v_feed, b ->> 'uid', b ->> 'kind', (b ->> 'event_id')::bigint,
          (b ->> 'segmentation_type_id')::smallint, b ->> 'segmentation_type_name',
          case v_type when 'break_cancelled' then 'cancelled' else 'completed' end,
          (b ->> 'start')::timestamptz, (b ->> 'start_pts')::bigint,
          (b ->> 'planned_seconds')::double precision, coalesce((b ->> 'auto_return')::boolean, false),
          (b ->> 'end')::timestamptz, (b ->> 'end_pts')::bigint,
          (b ->> 'actual_seconds')::double precision, b ->> 'end_reason',
          coalesce((b ->> 'repeats')::int, 0))
        on conflict (feed_id, break_uid) do update set
          status         = excluded.status,
          end_at         = excluded.end_at,
          end_pts        = excluded.end_pts,
          actual_seconds = excluded.actual_seconds,
          end_reason     = excluded.end_reason,
          repeats        = excluded.repeats
        where public.breaks.status = 'open';

      when 'feed_stats' then
        s := e -> 'stats';
        if s is null then raise exception 'feed_stats event without stats'; end if;
        insert into public.feed_stats_minutely (
          feed_id, org_id, minute, input_connected, bytes_in, packets_in, input_mbps, cues,
          input_reconnects, monitor_dropped, receivers)
        values (
          v_feed, v_org, date_trunc('minute', (s ->> 'minute')::timestamptz),
          coalesce((s ->> 'input_connected')::boolean, false),
          coalesce((s ->> 'bytes_in')::bigint, 0),
          coalesce((s ->> 'packets_in')::bigint, 0),
          coalesce((s ->> 'input_mbps')::double precision, 0),
          coalesce((s ->> 'cues')::int, 0),
          coalesce((s ->> 'input_reconnects')::int, 0),
          coalesce((s ->> 'monitor_dropped')::int, 0),
          coalesce((s ->> 'receivers')::int, 0))
        on conflict (feed_id, minute) do update set
          input_connected  = excluded.input_connected,
          bytes_in         = excluded.bytes_in,
          packets_in       = excluded.packets_in,
          input_mbps       = excluded.input_mbps,
          cues             = excluded.cues,
          input_reconnects = excluded.input_reconnects,
          monitor_dropped  = excluded.monitor_dropped,
          receivers        = excluded.receivers;

      else
        raise exception 'unknown event type %', v_type;
      end case;

      get diagnostics v_rows = row_count;
      if v_rows > 0 then
        accepted := accepted + 1;
      else
        duplicates := duplicates + 1;
      end if;
    exception when others then
      rejected := rejected || jsonb_build_object('uid', v_uid, 'error', sqlerrm);
    end;
    v_feed := null;
  end loop;

  return jsonb_build_object('accepted', accepted, 'duplicates', duplicates, 'rejected', rejected);
end
$$;

revoke execute on function public.agent_ingest_events(uuid, jsonb) from public, anon, authenticated;
grant execute on function public.agent_ingest_events(uuid, jsonb) to service_role;
