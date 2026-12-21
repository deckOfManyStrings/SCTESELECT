#!/bin/sh
# Creates a token for an agent that talks to the CLOUD project, without the
# token ever leaving your Mac:
#
#   dev/new-agent-token.sh you@example.com [agent name]
#
# 1. Generates a random agent token and writes it, with the cloud functions
#    URL, to agent/.env.cloud.local (git-ignored, mode 600).
# 2. Prints a SQL snippet containing only the token's SHA-256 hash. Paste it
#    into the Supabase dashboard > SQL Editor. It creates the agent in the
#    workspace that you@example.com administers, plus a "Test stream" feed
#    (srt://127.0.0.1:9000 -> :9100) assigned to it.
#
# Sign up on the deployed site and create your workspace first.
set -eu
cd "$(dirname "$0")/.."

EMAIL=${1:?usage: dev/new-agent-token.sh you@example.com [agent name]}
NAME=${2:-"$(hostname -s)"}
REF=$(cat supabase/.temp/project-ref 2>/dev/null || true)
[ -n "$REF" ] || { echo "new-agent-token: link the project first: supabase link --project-ref <ref>" >&2; exit 1; }

case "$EMAIL" in *"'"*) echo "new-agent-token: odd email" >&2; exit 1;; esac
case "$NAME" in *"'"*) echo "new-agent-token: agent name must not contain quotes" >&2; exit 1;; esac

OUT=agent/.env.cloud.local
if [ -e "$OUT" ]; then
  echo "new-agent-token: $OUT already exists; move it away to make a new token" >&2
  exit 1
fi

TOKEN="sa_$(openssl rand -hex 32)"
HASH=$(printf '%s' "$TOKEN" | openssl dgst -sha256 -r | cut -d' ' -f1)
PREFIX=$(printf '%s' "$TOKEN" | cut -c1-10)

umask 077
cat > "$OUT" <<EOF
# Agent settings for the cloud project $REF. Git-ignored; keep it private.
# Run: cd agent && set -a && . ./.env.cloud.local && set +a && go run ./cmd/agent
AGENT_TOKEN=$TOKEN
SCTE_API_URL=https://$REF.supabase.co/functions/v1
SCTE_STATE_DIR=state-cloud
SCTE_LOG_LEVEL=info
EOF

cat <<EOF
Token written to $OUT (not shown here).

Paste this into the Supabase dashboard > SQL Editor for project $REF and run it:

-------------------------------------------------------------------------------
with org as (
  select m.org_id from public.members m
  join auth.users u on u.id = m.user_id
  where u.email = '$EMAIL' and m.role = 'admin'
  order by m.created_at limit 1
), agent as (
  insert into public.agents (org_id, name, token_hash, token_prefix)
  select org_id, '$NAME', '$HASH', '$PREFIX' from org
  returning id, org_id
), feed as (
  insert into public.feeds (org_id, agent_id, name, input_mode, input_address, input_latency_ms)
  select org_id, id, 'Test stream', 'caller', '127.0.0.1:9000', 500 from agent
  returning id, org_id
)
insert into public.outputs (org_id, feed_id, name, address, latency_ms)
select org_id, id, 'Local monitor', '0.0.0.0:9100', 500 from feed
returning feed_id;
-------------------------------------------------------------------------------
It should return one row. No rows means $EMAIL is not an admin of a workspace
yet: sign up on the site and create your workspace, then run it again.
EOF
