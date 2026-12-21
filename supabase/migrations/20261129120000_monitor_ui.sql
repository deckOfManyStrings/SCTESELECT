-- Phase 3: what the monitor UI needs.
--   create_organization  first-login onboarding
--   feed_overview        feeds list (status, last cue, cues in the last hour)
--   Realtime             new cue_events / breaks pushed to the browser
--   feed:<id> channels   private broadcast of live input stats, members only

-- Onboarding ------------------------------------------------------------------

-- Creates an organization and makes the caller its admin. security definer
-- because users cannot insert organizations or the first member directly.
create function public.create_organization(p_name text)
returns uuid
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_uid uuid := (select auth.uid());
  v_org uuid;
begin
  if v_uid is null then
    raise exception 'not signed in' using errcode = '42501';
  end if;
  if length(btrim(coalesce(p_name, ''))) not between 1 and 200 then
    raise exception 'organization name must be 1-200 characters' using errcode = '22023';
  end if;
  -- Cheap guard against scripted abuse.
  if (select count(*) from public.members where user_id = v_uid and role = 'admin') >= 20 then
    raise exception 'too many organizations' using errcode = '54000';
  end if;
  insert into public.organizations (name) values (btrim(p_name)) returning id into v_org;
  insert into public.members (org_id, user_id, role) values (v_org, v_uid, 'admin');
  return v_org;
end
$$;
revoke execute on function public.create_organization(text) from public, anon;
grant execute on function public.create_organization(text) to authenticated;

-- Feeds list ------------------------------------------------------------------

-- One row per feed the caller can see. security invoker: RLS on feeds,
-- agents and cue_events applies, so users only get their own feeds.
create function public.feed_overview()
returns table (
  feed_id            uuid,
  org_id             uuid,
  name               text,
  enabled            boolean,
  agent_id           uuid,
  agent_name         text,
  agent_last_heartbeat timestamptz,
  agent_status       jsonb,
  last_cue_at        timestamptz,
  last_cue_summary   text,
  cues_last_hour     bigint
)
language sql
stable
security invoker
set search_path = ''
as $$
  select f.id, f.org_id, f.name, f.enabled, f.agent_id, a.name, a.last_heartbeat, a.status,
         lc.received_at, lc.summary,
         (select count(*) from public.cue_events c
           where c.feed_id = f.id and c.received_at > now() - interval '1 hour')
  from public.feeds f
  left join public.agents a on a.id = f.agent_id
  left join lateral (
    select c.received_at, c.summary from public.cue_events c
    where c.feed_id = f.id order by c.received_at desc limit 1
  ) lc on true
  order by f.name, f.id
$$;
revoke execute on function public.feed_overview() from public, anon;
grant execute on function public.feed_overview() to authenticated;

-- Realtime ----------------------------------------------------------------------

-- postgres_changes respects RLS, so subscribers only get their org's rows.
alter publication supabase_realtime add table public.cue_events, public.breaks;

-- Private broadcast channels "feed:<feed id>": the agent-heartbeat function
-- (service role) publishes live input stats; only members of the feed's
-- organization may receive them.
create policy "members receive their feeds' live stats" on realtime.messages
  for select to authenticated
  using (
    realtime.messages.extension = 'broadcast'
    and (select realtime.topic()) ~ '^feed:[0-9a-f-]{36}$'
    and exists (
      select 1 from public.feeds f
      where f.id = substring((select realtime.topic()) from 6)::uuid
        and public.has_org_role(f.org_id)
    )
  );
