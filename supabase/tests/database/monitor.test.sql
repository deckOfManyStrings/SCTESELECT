-- Phase 3 functions and policies: onboarding, feeds overview, live stats channels.
begin;
select plan(13);

insert into auth.users (id, email, aud, role) values
  ('00000000-0000-4000-8000-0000000000e1', 'newcomer@example.com', 'authenticated', 'authenticated');

-- Live stats message on the demo feed's channel (as the heartbeat function would).
select realtime.send('{"input_mbps":4}'::jsonb, 'stats', 'feed:00000000-0000-4000-8000-00000000d001', true);
select public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"cue-mon-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"cue","summary":"Ad break start, event 7",
   "cue":{"received_at":"2999-01-01T00:00:00Z","command":"splice_insert","command_type":5,"crc_ok":true,"raw_hex":"fc"}}
]'::jsonb);

create function pg_temp.login(uid text) returns void language sql as $$
  select set_config('request.jwt.claims', json_build_object('sub', uid, 'role', 'authenticated')::text, true);
$$;
create function pg_temp.topic(t text) returns void language sql as $$
  select set_config('realtime.topic', t, true);
$$;
grant execute on function pg_temp.login(text), pg_temp.topic(text) to authenticated, anon;

-- A brand-new user: no org yet, creates one -------------------------------------
set local role authenticated;
select pg_temp.login('00000000-0000-4000-8000-0000000000e1');

select is((select count(*) from public.members), 0::bigint, 'new user has no membership');
select is((select count(*) from public.feed_overview()), 0::bigint, 'new user sees no feeds');
select throws_ok($$select public.create_organization('   ')$$, '22023', null, 'blank organization name refused');
select lives_ok($$select public.create_organization('Newcomer Inc')$$, 'new user creates an organization');
select is((select role::text from public.members), 'admin', 'creator becomes admin');
select is((select name from public.organizations), 'Newcomer Inc', 'and can see it');
select is((select count(*) from public.feed_overview()), 0::bigint, 'still no feeds in the new org');

-- Cannot receive another org's live stats.
select pg_temp.topic('feed:00000000-0000-4000-8000-00000000d001');
select is((select count(*) from realtime.messages where extension = 'broadcast'), 0::bigint,
  'non-member cannot read the demo feed stats channel');

-- Demo admin: overview and live stats --------------------------------------------
select pg_temp.login('00000000-0000-4000-8000-00000000b001');
select is((select count(*) from public.feed_overview() where feed_id = '00000000-0000-4000-8000-00000000d001'), 1::bigint,
  'member sees the demo feed in the overview');
select is((select last_cue_summary from public.feed_overview() where feed_id = '00000000-0000-4000-8000-00000000d001'),
  'Ad break start, event 7', 'overview shows the latest cue');
select is((select agent_name from public.feed_overview() where feed_id = '00000000-0000-4000-8000-00000000d001'),
  'Dev laptop', 'overview shows the agent');
select ok((select count(*) from realtime.messages where extension = 'broadcast') >= 1,
  'member can read the demo feed stats channel');
select pg_temp.topic('feed:not-a-uuid');
select is((select count(*) from realtime.messages where extension = 'broadcast'), 0::bigint,
  'malformed topics are refused');

select * from finish();
rollback;
