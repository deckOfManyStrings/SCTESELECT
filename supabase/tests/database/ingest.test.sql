-- agent_ingest_events: idempotency, ownership checks, break pairing.
-- Run with: supabase test db
begin;
select plan(14);

-- A second agent and feed in the same org, to test ownership.
insert into public.agents (id, org_id, name, token_hash)
values ('00000000-0000-4000-8000-0000000000c2', '00000000-0000-4000-8000-00000000a001', 'Other agent', repeat('b', 64));
insert into public.feeds (id, org_id, agent_id, name, input_address)
values ('00000000-0000-4000-8000-0000000000d2', '00000000-0000-4000-8000-00000000a001',
        '00000000-0000-4000-8000-0000000000c2', 'Other feed', '127.0.0.1:9001');

create temp table r (n int, res jsonb);

insert into r select 1, public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"cue-ing-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"cue","is_out":true,"summary":"Ad break start, event 101, 1m0s",
   "output_actions":{"00000000-0000-4000-8000-00000000e001":"kept"},
   "cue":{"pid":496,"received_at":"2026-01-01T00:00:56Z","command":"splice_insert","command_type":5,"crc_ok":true,
          "pts_adjustment":0,"splice_time_pts":5532000,"splice_time":"2026-01-01T00:01:00Z",
          "splice_insert":{"event_id":101,"out_of_network":true},"raw_hex":"fc3025"}},
  {"uid":"brk-ing-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"break_started",
   "break":{"uid":"brk-ing-0001","kind":"splice_insert","event_id":101,"start":"2026-01-01T00:01:00Z","start_pts":5532000,"planned_seconds":60,"auto_return":true}},
  {"uid":"cue-ing-0002","feed_id":"00000000-0000-4000-8000-0000000000d2","type":"cue",
   "cue":{"received_at":"2026-01-01T00:00:56Z","command":"splice_null","command_type":0,"crc_ok":true,"raw_hex":"fc"}},
  {"uid":"cue-ing-0003","feed_id":"00000000-0000-4000-8000-00000000d001","type":"bogus"},
  {"uid":"cue-ing-0004","feed_id":"00000000-0000-4000-8000-00000000d001","type":"cue",
   "cue":{"received_at":"not a time","command":"x","command_type":0,"crc_ok":true}}
]'::jsonb);

select is((select (res ->> 'accepted')::int from r where n = 1), 2, 'two good events accepted');
select is((select jsonb_array_length(res -> 'rejected') from r where n = 1), 3, 'three bad events rejected');
select ok((select res -> 'rejected' @> '[{"uid":"cue-ing-0002"}]' from r where n = 1), 'event for another agent''s feed rejected');
select ok((select (res -> 'rejected' -> 0 ->> 'error') like '%not assigned to this agent%' from r where n = 1), 'rejection says why');
select is((select count(*) from public.cue_events where feed_id = '00000000-0000-4000-8000-0000000000d2'), 0::bigint,
  'nothing written to the other agent''s feed');

select is((select event_id from public.cue_events where event_uid = 'cue-ing-0001'), 101::bigint, 'event id extracted');
select ok((select is_out and crc_ok and decoded ->> 'command' = 'splice_insert' from public.cue_events where event_uid = 'cue-ing-0001'),
  'cue columns and decoded JSON stored');

-- Same batch again: all duplicates, no new rows.
insert into r select 2, public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"cue-ing-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"cue",
   "cue":{"received_at":"2026-01-01T00:00:56Z","command":"splice_insert","command_type":5,"crc_ok":true,"raw_hex":"fc3025"}},
  {"uid":"brk-ing-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"break_started",
   "break":{"uid":"brk-ing-0001","kind":"splice_insert","event_id":101,"start":"2026-01-01T00:01:00Z"}}
]'::jsonb);
select is((select res from r where n = 2), '{"accepted":0,"duplicates":2,"rejected":[]}'::jsonb, 'resent batch is all duplicates');
select is((select count(*) from public.cue_events where event_uid = 'cue-ing-0001'), 1::bigint, 'no double cue row');

-- Completing the break updates the same row; completing again is a duplicate.
select is(public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"brk-ing-0001-end","feed_id":"00000000-0000-4000-8000-00000000d001","type":"break_completed",
   "break":{"uid":"brk-ing-0001","kind":"splice_insert","event_id":101,"start":"2026-01-01T00:01:00Z",
            "end":"2026-01-01T00:02:00Z","actual_seconds":60,"end_reason":"cue_in"}}
]'::jsonb) ->> 'accepted', '1', 'break completion accepted');
select ok((select status = 'completed' and actual_seconds = 60 and end_reason = 'cue_in' and planned_seconds = 60
  from public.breaks where break_uid = 'brk-ing-0001'), 'break row completed and keeps its start data');
select is(public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"brk-ing-0001-end","feed_id":"00000000-0000-4000-8000-00000000d001","type":"break_completed",
   "break":{"uid":"brk-ing-0001","kind":"splice_insert","event_id":101,"start":"2026-01-01T00:01:00Z","end":"2026-01-01T00:02:00Z"}}
]'::jsonb) ->> 'duplicates', '1', 'resent completion is a duplicate');

-- A completion whose start was never received still creates the break.
select public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"brk-ing-0002-end","feed_id":"00000000-0000-4000-8000-00000000d001","type":"break_completed",
   "break":{"uid":"brk-ing-0002","kind":"segmentation","event_id":5,"segmentation_type_id":52,"start":"2026-01-01T00:05:00Z",
            "end":"2026-01-01T00:06:00Z","actual_seconds":60,"end_reason":"segmentation_end"}}
]'::jsonb);
select is((select status from public.breaks where break_uid = 'brk-ing-0002'), 'completed', 'completion without start creates the break');

-- Stats upsert: the latest summary for a minute wins.
select public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"st-1","feed_id":"00000000-0000-4000-8000-00000000d001","type":"feed_stats","stats":{"minute":"2026-01-01T00:01:00Z","input_connected":true,"cues":1}},
  {"uid":"st-2","feed_id":"00000000-0000-4000-8000-00000000d001","type":"feed_stats","stats":{"minute":"2026-01-01T00:01:00Z","input_connected":true,"cues":3}}
]'::jsonb);
select is((select cues from public.feed_stats_minutely where minute = '2026-01-01T00:01:00Z'), 3, 'stats upserted per minute');

select * from finish();
rollback;
