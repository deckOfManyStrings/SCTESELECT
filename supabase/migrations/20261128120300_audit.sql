-- audit_log: who changed which configuration, and how. Filled by triggers,
-- so every path (UI, SQL, Edge Functions) is covered. Secrets are redacted.

create table public.audit_log (
  id         bigint generated always as identity primary key,
  org_id     uuid not null references public.organizations (id) on delete cascade,
  at         timestamptz not null default now(),
  -- auth.uid() of the user; null for service-role / system changes.
  actor_id   uuid,
  action     text not null check (action in ('insert', 'update', 'delete')),
  table_name text not null,
  row_id     text,
  old_row    jsonb,
  new_row    jsonb
);
create index audit_log_org_at_idx on public.audit_log (org_id, at desc);

create function public.audit_redact(r jsonb)
returns jsonb
language sql
immutable
set search_path = ''
as $$
  select case when r is null then null
    else r
      - 'token_hash'
      || case when r ? 'input_passphrase' and r ->> 'input_passphrase' is not null
              then '{"input_passphrase": "[redacted]"}'::jsonb else '{}'::jsonb end
      || case when r ? 'passphrase' and r ->> 'passphrase' is not null
              then '{"passphrase": "[redacted]"}'::jsonb else '{}'::jsonb end
  end
$$;

create function public.audit_trigger()
returns trigger
language plpgsql
security definer
set search_path = ''
as $$
declare
  o jsonb := case when tg_op in ('UPDATE', 'DELETE') then to_jsonb(old) end;
  n jsonb := case when tg_op in ('INSERT', 'UPDATE') then to_jsonb(new) end;
  r jsonb := coalesce(n, o);
  v_org uuid;
begin
  v_org := coalesce(r ->> 'org_id', case when tg_table_name = 'organizations' then r ->> 'id' end)::uuid;
  -- Skip no-op updates and heartbeat-only agent updates (they would
  -- flood the log every 10 s).
  if tg_op = 'UPDATE' then
    if tg_table_name = 'agents' then
      o := o - 'last_heartbeat' - 'status' - 'version' - 'hostname';
      n := n - 'last_heartbeat' - 'status' - 'version' - 'hostname';
    end if;
    if o = n then
      return null;
    end if;
  end if;
  -- When an organization is deleted, its rows cascade away; there is no
  -- organization left to log into.
  if not exists (select 1 from public.organizations where id = v_org) then
    return null;
  end if;
  insert into public.audit_log (org_id, actor_id, action, table_name, row_id, old_row, new_row)
  values (v_org, auth.uid(), lower(tg_op), tg_table_name,
          coalesce(r ->> 'id', r ->> 'user_id'),
          public.audit_redact(o), public.audit_redact(n));
  return null;
end
$$;

create trigger audit_organizations after insert or update or delete on public.organizations
  for each row execute function public.audit_trigger();
create trigger audit_members after insert or update or delete on public.members
  for each row execute function public.audit_trigger();
create trigger audit_agents after insert or update or delete on public.agents
  for each row execute function public.audit_trigger();
create trigger audit_feeds after insert or update or delete on public.feeds
  for each row execute function public.audit_trigger();
create trigger audit_outputs after insert or update or delete on public.outputs
  for each row execute function public.audit_trigger();
create trigger audit_rule_sets after insert or update or delete on public.rule_sets
  for each row execute function public.audit_trigger();

revoke all on public.audit_log from anon, authenticated;
grant select on public.audit_log to authenticated;
alter table public.audit_log enable row level security;
create policy "admins read the audit log" on public.audit_log
  for select to authenticated using (public.has_org_role(org_id, 'admin'));

revoke execute on function public.audit_trigger() from public, anon, authenticated;
