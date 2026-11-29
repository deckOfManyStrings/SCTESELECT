-- Core tenancy and configuration: organizations, members, agents, feeds,
-- outputs, rule sets. Every table has RLS; users only see their own
-- organization. Agents never use these grants: they go through Edge
-- Functions, which use the service role (CLAUDE.md rule 6).

-- Types -------------------------------------------------------------------

create type public.member_role as enum ('viewer', 'operator', 'admin');
create type public.input_mode as enum ('caller', 'listener');
create type public.safe_mode as enum ('pass', 'strip');

-- Helpers -----------------------------------------------------------------

create function public.role_rank(r public.member_role)
returns int
language sql
immutable
set search_path = ''
as $$
  select case r when 'viewer' then 1 when 'operator' then 2 when 'admin' then 3 end
$$;

-- updated_at maintenance.
create function public.set_updated_at()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  new.updated_at := now();
  return new;
end
$$;

-- Organizations and members ------------------------------------------------

create table public.organizations (
  id         uuid primary key default gen_random_uuid(),
  name       text not null check (length(btrim(name)) between 1 and 200),
  created_at timestamptz not null default now()
);

create table public.members (
  org_id     uuid not null references public.organizations (id) on delete cascade,
  user_id    uuid not null references auth.users (id) on delete cascade,
  role       public.member_role not null default 'viewer',
  created_at timestamptz not null default now(),
  primary key (org_id, user_id)
);
create index members_user_id_idx on public.members (user_id);

-- has_org_role: is the current user a member of p_org with at least p_min?
-- security definer so policies on members itself don't recurse.
create function public.has_org_role(p_org uuid, p_min public.member_role default 'viewer')
returns boolean
language sql
stable
security definer
set search_path = ''
as $$
  select exists (
    select 1
    from public.members m
    where m.org_id = p_org
      and m.user_id = (select auth.uid())
      and public.role_rank(m.role) >= public.role_rank(p_min)
  )
$$;
revoke execute on function public.has_org_role(uuid, public.member_role) from public, anon;
grant execute on function public.has_org_role(uuid, public.member_role) to authenticated, service_role;

-- Agents ------------------------------------------------------------------

create table public.agents (
  id             uuid primary key default gen_random_uuid(),
  org_id         uuid not null references public.organizations (id) on delete cascade,
  name           text not null check (length(btrim(name)) between 1 and 200),
  -- SHA-256 (hex) of the agent token. The token itself is never stored.
  token_hash     text not null unique check (token_hash ~ '^[0-9a-f]{64}$'),
  -- First characters of the token, so people can tell tokens apart.
  token_prefix   text not null default '',
  version        text,
  hostname       text,
  last_heartbeat timestamptz,
  -- Latest status reported by the agent (per-feed input state etc.).
  status         jsonb not null default '{}'::jsonb,
  created_at     timestamptz not null default now(),
  revoked_at     timestamptz,
  unique (id, org_id)
);
create index agents_org_id_idx on public.agents (org_id);

-- Rule sets (schema arrives in Phase 4) -------------------------------------

create table public.rule_sets (
  id         uuid primary key default gen_random_uuid(),
  org_id     uuid not null references public.organizations (id) on delete cascade,
  name       text not null check (length(btrim(name)) between 1 and 200),
  version    int not null default 1,
  rules      jsonb not null default '[]'::jsonb,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (id, org_id)
);
create index rule_sets_org_id_idx on public.rule_sets (org_id);

create function public.bump_rule_set_version()
returns trigger
language plpgsql
set search_path = ''
as $$
begin
  if new.rules is distinct from old.rules then
    new.version := old.version + 1;
  end if;
  return new;
end
$$;
create trigger rule_sets_bump_version before update on public.rule_sets
  for each row execute function public.bump_rule_set_version();
create trigger rule_sets_updated_at before update on public.rule_sets
  for each row execute function public.set_updated_at();

-- Feeds -------------------------------------------------------------------

create table public.feeds (
  id                   uuid primary key default gen_random_uuid(),
  org_id               uuid not null references public.organizations (id) on delete cascade,
  agent_id             uuid,
  name                 text not null check (length(btrim(name)) between 1 and 200),
  enabled              boolean not null default true,
  input_mode           public.input_mode not null default 'caller',
  -- host:port; host may be empty for listeners.
  input_address        text not null check (input_address ~ '^[0-9A-Za-z.:\[\]-]*:[0-9]{1,5}$'),
  input_latency_ms     int not null default 0 check (input_latency_ms = 0 or input_latency_ms between 20 and 10000),
  input_stream_id      text not null default '',
  -- Secret: writable by operators, never readable by users (see grants).
  input_passphrase     text check (input_passphrase is null or length(input_passphrase) between 10 and 79),
  input_passphrase_set boolean generated always as (coalesce(input_passphrase, '') <> '') stored,
  read_timeout_ms      int not null default 5000 check (read_timeout_ms between 1000 and 60000),
  created_at           timestamptz not null default now(),
  updated_at           timestamptz not null default now(),
  unique (id, org_id),
  -- The agent must belong to the same organization.
  foreign key (agent_id, org_id) references public.agents (id, org_id) on delete set null (agent_id)
);
create index feeds_org_id_idx on public.feeds (org_id);
create index feeds_agent_id_idx on public.feeds (agent_id);
create trigger feeds_updated_at before update on public.feeds
  for each row execute function public.set_updated_at();

-- Outputs -----------------------------------------------------------------

create table public.outputs (
  id             uuid primary key default gen_random_uuid(),
  org_id         uuid not null references public.organizations (id) on delete cascade,
  feed_id        uuid not null,
  name           text not null check (length(btrim(name)) between 1 and 200),
  enabled        boolean not null default true,
  -- SRT listener address (host:port, host may be empty).
  address        text not null check (address ~ '^[0-9A-Za-z.:\[\]-]*:[0-9]{1,5}$'),
  latency_ms     int not null default 0 check (latency_ms = 0 or latency_ms between 20 and 10000),
  passphrase     text check (passphrase is null or length(passphrase) between 10 and 79),
  passphrase_set boolean generated always as (coalesce(passphrase, '') <> '') stored,
  max_receivers  int not null default 4 check (max_receivers between 1 and 64),
  rule_set_id    uuid,
  safe_mode      public.safe_mode not null default 'pass',
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  foreign key (feed_id, org_id) references public.feeds (id, org_id) on delete cascade,
  foreign key (rule_set_id, org_id) references public.rule_sets (id, org_id) on delete set null (rule_set_id)
);
create index outputs_feed_id_idx on public.outputs (feed_id);
create index outputs_org_id_idx on public.outputs (org_id);
create trigger outputs_updated_at before update on public.outputs
  for each row execute function public.set_updated_at();

-- Grants ------------------------------------------------------------------
-- Supabase grants everything on new public tables to anon and
-- authenticated by default. Start from nothing and grant what is needed.

revoke all on public.organizations, public.members, public.agents, public.rule_sets,
  public.feeds, public.outputs from anon, authenticated;

grant select, update (name) on public.organizations to authenticated;
grant select, insert, update (role), delete on public.members to authenticated;

-- agents: token_hash is never readable by users.
grant select (id, org_id, name, token_prefix, version, hostname, last_heartbeat, status, created_at, revoked_at)
  on public.agents to authenticated;
grant insert (org_id, name, token_hash, token_prefix) on public.agents to authenticated;
grant update (name, revoked_at) on public.agents to authenticated;
grant delete on public.agents to authenticated;

grant select, insert, update, delete on public.rule_sets to authenticated;

-- feeds/outputs: passphrases are write-only for users.
grant select (id, org_id, agent_id, name, enabled, input_mode, input_address, input_latency_ms,
  input_stream_id, input_passphrase_set, read_timeout_ms, created_at, updated_at)
  on public.feeds to authenticated;
grant insert (org_id, agent_id, name, enabled, input_mode, input_address, input_latency_ms,
  input_stream_id, input_passphrase, read_timeout_ms) on public.feeds to authenticated;
grant update (agent_id, name, enabled, input_mode, input_address, input_latency_ms,
  input_stream_id, input_passphrase, read_timeout_ms) on public.feeds to authenticated;
grant delete on public.feeds to authenticated;

grant select (id, org_id, feed_id, name, enabled, address, latency_ms, passphrase_set, max_receivers,
  rule_set_id, safe_mode, created_at, updated_at) on public.outputs to authenticated;
grant insert (org_id, feed_id, name, enabled, address, latency_ms, passphrase, max_receivers,
  rule_set_id, safe_mode) on public.outputs to authenticated;
grant update (feed_id, name, enabled, address, latency_ms, passphrase, max_receivers,
  rule_set_id, safe_mode) on public.outputs to authenticated;
grant delete on public.outputs to authenticated;

-- RLS ---------------------------------------------------------------------

alter table public.organizations enable row level security;
alter table public.members enable row level security;
alter table public.agents enable row level security;
alter table public.rule_sets enable row level security;
alter table public.feeds enable row level security;
alter table public.outputs enable row level security;

-- organizations: members read, admins rename. Creation comes with
-- onboarding in Phase 3.
create policy "members read their organizations" on public.organizations
  for select to authenticated using (public.has_org_role(id));
create policy "admins update their organization" on public.organizations
  for update to authenticated using (public.has_org_role(id, 'admin')) with check (public.has_org_role(id, 'admin'));

-- members: everyone in the org sees the member list; admins manage it.
create policy "members read members" on public.members
  for select to authenticated using (public.has_org_role(org_id));
create policy "admins add members" on public.members
  for insert to authenticated with check (public.has_org_role(org_id, 'admin'));
create policy "admins change members" on public.members
  for update to authenticated using (public.has_org_role(org_id, 'admin')) with check (public.has_org_role(org_id, 'admin'));
create policy "admins remove members" on public.members
  for delete to authenticated using (public.has_org_role(org_id, 'admin'));

-- agents: members read; admins manage.
create policy "members read agents" on public.agents
  for select to authenticated using (public.has_org_role(org_id));
create policy "admins add agents" on public.agents
  for insert to authenticated with check (public.has_org_role(org_id, 'admin'));
create policy "admins change agents" on public.agents
  for update to authenticated using (public.has_org_role(org_id, 'admin')) with check (public.has_org_role(org_id, 'admin'));
create policy "admins remove agents" on public.agents
  for delete to authenticated using (public.has_org_role(org_id, 'admin'));

-- feeds, outputs, rule sets: members read; operators and admins manage.
create policy "members read feeds" on public.feeds
  for select to authenticated using (public.has_org_role(org_id));
create policy "operators add feeds" on public.feeds
  for insert to authenticated with check (public.has_org_role(org_id, 'operator'));
create policy "operators change feeds" on public.feeds
  for update to authenticated using (public.has_org_role(org_id, 'operator')) with check (public.has_org_role(org_id, 'operator'));
create policy "operators remove feeds" on public.feeds
  for delete to authenticated using (public.has_org_role(org_id, 'operator'));

create policy "members read outputs" on public.outputs
  for select to authenticated using (public.has_org_role(org_id));
create policy "operators add outputs" on public.outputs
  for insert to authenticated with check (public.has_org_role(org_id, 'operator'));
create policy "operators change outputs" on public.outputs
  for update to authenticated using (public.has_org_role(org_id, 'operator')) with check (public.has_org_role(org_id, 'operator'));
create policy "operators remove outputs" on public.outputs
  for delete to authenticated using (public.has_org_role(org_id, 'operator'));

create policy "members read rule sets" on public.rule_sets
  for select to authenticated using (public.has_org_role(org_id));
create policy "operators add rule sets" on public.rule_sets
  for insert to authenticated with check (public.has_org_role(org_id, 'operator'));
create policy "operators change rule sets" on public.rule_sets
  for update to authenticated using (public.has_org_role(org_id, 'operator')) with check (public.has_org_role(org_id, 'operator'));
create policy "operators remove rule sets" on public.rule_sets
  for delete to authenticated using (public.has_org_role(org_id, 'operator'));
