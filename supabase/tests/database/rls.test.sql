-- RLS: users only see and change their own organization's data, by role.
-- Run with: supabase test db
begin;
select plan(38);

-- Fixtures (as postgres) ----------------------------------------------------
-- Org A = seed "Demo Org" (admin: demo user b001). Add a viewer and an
-- operator to A, and a separate org B with its own admin.
insert into auth.users (id, email, aud, role) values
  ('00000000-0000-4000-8000-0000000000a2', 'viewer-a@example.com', 'authenticated', 'authenticated'),
  ('00000000-0000-4000-8000-0000000000a3', 'operator-a@example.com', 'authenticated', 'authenticated'),
  ('00000000-0000-4000-8000-0000000000b2', 'admin-b@example.com', 'authenticated', 'authenticated');
insert into public.members (org_id, user_id, role) values
  ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-0000000000a2', 'viewer'),
  ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-0000000000a3', 'operator');
insert into public.organizations (id, name) values ('00000000-0000-4000-8000-0000000000bb', 'Org B');
insert into public.members (org_id, user_id, role) values
  ('00000000-0000-4000-8000-0000000000bb', '00000000-0000-4000-8000-0000000000b2', 'admin');

-- Some reported data for org A's feed.
select public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[
  {"uid":"cue-rls-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"cue","summary":"Ad break start",
   "cue":{"received_at":"2026-01-01T00:00:00Z","command":"splice_insert","command_type":5,"crc_ok":true,"raw_hex":"fc"}},
  {"uid":"brk-rls-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"break_started",
   "break":{"uid":"brk-rls-0001","kind":"splice_insert","event_id":1,"start":"2026-01-01T00:00:04Z"}},
  {"uid":"st-rls-0001","feed_id":"00000000-0000-4000-8000-00000000d001","type":"feed_stats",
   "stats":{"minute":"2026-01-01T00:00:00Z","input_connected":true}}
]'::jsonb);
insert into public.alerts (org_id, type, message) values ('00000000-0000-4000-8000-00000000a001', 'test', 'test alert');

create function pg_temp.login(uid text) returns void language sql as $$
  select set_config('request.jwt.claims', json_build_object('sub', uid, 'role', 'authenticated')::text, true);
$$;
create function pg_temp.affected(q text) returns bigint language plpgsql as $$
declare n bigint;
begin
  execute q;
  get diagnostics n = row_count;
  return n;
end $$;
grant execute on function pg_temp.login(text), pg_temp.affected(text) to authenticated, anon;

-- Org B admin: sees nothing of org A ----------------------------------------
set local role authenticated;
select pg_temp.login('00000000-0000-4000-8000-0000000000b2');

select is((select count(*) from public.organizations), 1::bigint, 'B sees only its own organization');
select is((select count(*) from public.members where org_id = '00000000-0000-4000-8000-00000000a001'), 0::bigint, 'B cannot read A members');
select is((select count(*) from public.agents), 0::bigint, 'B cannot read A agents');
select is((select count(*) from public.feeds), 0::bigint, 'B cannot read A feeds');
select is((select count(*) from public.outputs), 0::bigint, 'B cannot read A outputs');
select is((select count(*) from public.rule_sets), 0::bigint, 'B cannot read A rule sets');
select is((select count(*) from public.cue_events), 0::bigint, 'B cannot read A cue events');
select is((select count(*) from public.breaks), 0::bigint, 'B cannot read A breaks');
select is((select count(*) from public.feed_stats_minutely), 0::bigint, 'B cannot read A stats');
select is((select count(*) from public.alerts), 0::bigint, 'B cannot read A alerts');
select is((select count(*) from public.audit_log where org_id = '00000000-0000-4000-8000-00000000a001'), 0::bigint, 'B cannot read A audit log');
select is(pg_temp.affected($$update public.feeds set name = 'hacked' where org_id = '00000000-0000-4000-8000-00000000a001'$$),
  0::bigint, 'B cannot update A feeds');
select is(pg_temp.affected($$delete from public.agents where org_id = '00000000-0000-4000-8000-00000000a001'$$),
  0::bigint, 'B cannot delete A agents');
select is(pg_temp.affected($$update public.organizations set name = 'hacked' where id = '00000000-0000-4000-8000-00000000a001'$$),
  0::bigint, 'B cannot rename org A');
select throws_ok($$insert into public.feeds (org_id, name, input_address) values ('00000000-0000-4000-8000-00000000a001', 'x', '1.2.3.4:9000')$$,
  '42501', null, 'B cannot add a feed to org A');
select throws_ok($$insert into public.members (org_id, user_id, role) values ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-0000000000b2', 'admin')$$,
  '42501', null, 'B cannot join org A');
-- B can manage its own org.
select lives_ok($$insert into public.rule_sets (org_id, name) values ('00000000-0000-4000-8000-0000000000bb', 'B rules')$$,
  'B can add rule sets to its own org');

-- Org A viewer: reads everything, changes nothing ---------------------------
select pg_temp.login('00000000-0000-4000-8000-0000000000a2');
select is((select count(*) from public.feeds where id = '00000000-0000-4000-8000-00000000d001'), 1::bigint, 'viewer reads A feeds');
select is((select count(*) from public.cue_events where event_uid = 'cue-rls-0001'), 1::bigint, 'viewer reads A cue events');
select is((select count(*) from public.breaks where break_uid = 'brk-rls-0001'), 1::bigint, 'viewer reads A breaks');
select is((select count(*) from public.rule_sets where org_id = '00000000-0000-4000-8000-0000000000bb'), 0::bigint, 'viewer does not see org B rule sets');
select is(pg_temp.affected($$update public.feeds set name = 'x'$$), 0::bigint, 'viewer cannot update feeds');
select throws_ok($$insert into public.feeds (org_id, name, input_address) values ('00000000-0000-4000-8000-00000000a001', 'x', '1.2.3.4:9000')$$,
  '42501', null, 'viewer cannot add feeds');
select is((select count(*) from public.audit_log), 0::bigint, 'viewer cannot read the audit log');

-- Secrets are never readable, whatever the role ---------------------------
select throws_ok($$select token_hash from public.agents$$, '42501', null, 'token_hash is not readable');
select throws_ok($$select input_passphrase from public.feeds$$, '42501', null, 'input passphrase is not readable');
select throws_ok($$select passphrase from public.outputs$$, '42501', null, 'output passphrase is not readable');
select ok((select input_passphrase_set = false from public.feeds limit 1), 'viewer sees whether a passphrase is set');

-- Only agents (via Edge Functions) write reported data ----------------------
select throws_ok($$insert into public.cue_events (org_id, feed_id, event_uid, received_at, command, command_type, crc_ok, decoded, raw_hex)
  values ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-00000000d001', 'forged-0001', now(), 'x', 0, true, '{}', '')$$,
  '42501', null, 'users cannot write cue events');
select throws_ok($$select public.agent_ingest_events('00000000-0000-4000-8000-00000000c001', '[]')$$,
  '42501', null, 'users cannot call the ingest function');

-- Org A operator: manages feeds, not agents or members -----------------------
select pg_temp.login('00000000-0000-4000-8000-0000000000a3');
select is(pg_temp.affected($$update public.feeds set name = 'Test stream (renamed)'$$), 1::bigint, 'operator can update feeds');
select lives_ok($$update public.feeds set input_passphrase = 'a-long-enough-secret'$$, 'operator can set a passphrase (write-only)');
select throws_ok($$insert into public.agents (org_id, name, token_hash) values ('00000000-0000-4000-8000-00000000a001', 'x', repeat('a', 64))$$,
  '42501', null, 'operator cannot add agents');
select is(pg_temp.affected($$update public.members set role = 'admin'$$), 0::bigint, 'operator cannot promote members');

-- Org A admin: sees the audit trail, with secrets redacted -------------------
select pg_temp.login('00000000-0000-4000-8000-00000000b001');
select ok((select count(*) from public.audit_log
  where table_name = 'feeds' and actor_id = '00000000-0000-4000-8000-0000000000a3') >= 2,
  'admin sees the operator''s feed changes in the audit log');
select is((select new_row ->> 'input_passphrase' from public.audit_log
  where table_name = 'feeds' and new_row ? 'input_passphrase' order by id desc limit 1),
  '[redacted]', 'audit log redacts passphrases');
select ok((select bool_and(not (coalesce(new_row, old_row) ? 'token_hash')) from public.audit_log where table_name = 'agents'),
  'audit log never stores token hashes');

-- Anonymous: nothing ---------------------------------------------------------
reset role;
set local role anon;
select throws_ok($$select * from public.feeds$$, '42501', null, 'anon cannot read feeds');

select * from finish();
rollback;
