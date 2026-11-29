#!/bin/sh
# LOCAL ONLY. Adds an account you signed up with locally to the seeded
# "Demo Org", so it can see the demo feed:
#
#   dev/join-demo.sh you@example.com [viewer|operator|admin]
set -eu
EMAIL=${1:?usage: dev/join-demo.sh you@example.com [role]}
ROLE=${2:-admin}
case "$ROLE" in viewer|operator|admin) ;; *) echo "join-demo: role must be viewer, operator or admin" >&2; exit 1;; esac
case "$EMAIL" in *"'"*) echo "join-demo: odd email" >&2; exit 1;; esac

DB=supabase_db_SCTESELECT
docker inspect "$DB" >/dev/null 2>&1 || { echo "join-demo: local Supabase is not running (supabase start)" >&2; exit 1; }

N=$(docker exec -i "$DB" psql -U postgres -tAq <<SQL
insert into public.members (org_id, user_id, role)
select '00000000-0000-4000-8000-00000000a001', id, '$ROLE' from auth.users where email = '$EMAIL'
on conflict (org_id, user_id) do update set role = excluded.role
returning 1;
SQL
)
if [ -z "$N" ]; then
  echo "join-demo: no local account for $EMAIL; sign up at http://localhost:3000/login first" >&2
  exit 1
fi
echo "join-demo: $EMAIL is now $ROLE of Demo Org (reload the page)"
