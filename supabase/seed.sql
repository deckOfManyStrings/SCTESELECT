-- Local development seed. Loaded by `supabase db reset` / `supabase start`.
-- Nothing here is a real secret; never run this against a cloud project.
--
--   Login:      demo@example.com / demo-password  (admin of "Demo Org")
--   Agent token (agent/.env.example):
--               sa_dev_local_only_0000000000000000000000000000
--   Feed:       "Test stream" -> srt://127.0.0.1:9000 (dev/docker-compose.yml)
--   Output:     SRT listener on 0.0.0.0:9100

-- Fixed IDs so docs and tests can refer to them.
--   org      00000000-0000-4000-8000-00000000a001
--   user     00000000-0000-4000-8000-00000000b001
--   agent    00000000-0000-4000-8000-00000000c001
--   feed     00000000-0000-4000-8000-00000000d001
--   output   00000000-0000-4000-8000-00000000e001
--   rule set 00000000-0000-4000-8000-00000000f001

insert into auth.users (
  instance_id, id, aud, role, email, encrypted_password, email_confirmed_at,
  created_at, updated_at, raw_app_meta_data, raw_user_meta_data,
  confirmation_token, recovery_token, email_change_token_new, email_change)
values (
  '00000000-0000-0000-0000-000000000000', '00000000-0000-4000-8000-00000000b001',
  'authenticated', 'authenticated', 'demo@example.com',
  extensions.crypt('demo-password', extensions.gen_salt('bf')), now(),
  now(), now(), '{"provider":"email","providers":["email"]}', '{"name":"Demo User"}',
  '', '', '', '');

insert into auth.identities (id, user_id, provider_id, identity_data, provider, last_sign_in_at, created_at, updated_at)
values (
  gen_random_uuid(), '00000000-0000-4000-8000-00000000b001', '00000000-0000-4000-8000-00000000b001',
  jsonb_build_object('sub', '00000000-0000-4000-8000-00000000b001', 'email', 'demo@example.com', 'email_verified', true),
  'email', now(), now(), now());

insert into public.organizations (id, name)
values ('00000000-0000-4000-8000-00000000a001', 'Demo Org');

insert into public.members (org_id, user_id, role)
values ('00000000-0000-4000-8000-00000000a001', '00000000-0000-4000-8000-00000000b001', 'admin');

insert into public.agents (id, org_id, name, token_hash, token_prefix)
values (
  '00000000-0000-4000-8000-00000000c001', '00000000-0000-4000-8000-00000000a001', 'Dev laptop',
  encode(sha256(convert_to('sa_dev_local_only_0000000000000000000000000000', 'UTF8')), 'hex'),
  'sa_dev_loc');

insert into public.rule_sets (id, org_id, name, rules)
values ('00000000-0000-4000-8000-00000000f001', '00000000-0000-4000-8000-00000000a001', 'Keep everything', '[]');

insert into public.feeds (id, org_id, agent_id, name, input_mode, input_address, input_latency_ms)
values (
  '00000000-0000-4000-8000-00000000d001', '00000000-0000-4000-8000-00000000a001',
  '00000000-0000-4000-8000-00000000c001', 'Test stream', 'caller', '127.0.0.1:9000', 500);

insert into public.outputs (id, org_id, feed_id, name, address, latency_ms, rule_set_id)
values (
  '00000000-0000-4000-8000-00000000e001', '00000000-0000-4000-8000-00000000a001',
  '00000000-0000-4000-8000-00000000d001', 'Local monitor', '0.0.0.0:9100', 500,
  '00000000-0000-4000-8000-00000000f001');
