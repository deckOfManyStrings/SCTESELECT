#!/bin/sh
# Runs the agent <-> control plane integration tests against local
# Supabase. Needs: supabase start (and a fresh supabase db reset is best).
#
#   dev/integration.sh            run them
#   dev/integration.sh -v         verbose
set -eu
cd "$(dirname "$0")/.."

ENV=$(supabase status -o env 2>/dev/null) || { echo "integration: local Supabase is not running (supabase start)" >&2; exit 1; }
API_URL=$(printf '%s\n' "$ENV" | sed -n 's/^API_URL="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p')
KEY=$(printf '%s\n' "$ENV" | sed -n 's/^PUBLISHABLE_KEY="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p')
[ -n "$KEY" ] || KEY=$(printf '%s\n' "$ENV" | sed -n 's/^ANON_KEY="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p')

export SCTE_INTEGRATION=1 SCTE_SUPABASE_URL="$API_URL" SCTE_SUPABASE_PUBLISHABLE_KEY="$KEY"
cd agent
exec go test -count=1 -run Integration ./internal/cloud/ "$@"
