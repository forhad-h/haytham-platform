#!/usr/bin/env bash
# Plan 17 acceptance: the playbook catalogue is served; the Linux reconnaissance sweep runs end to end
# against a dvwa-busy range (discovery atomics across hosts, then the blocked-egress probe), completes,
# and every required step is marked run; an unknown playbook is rejected.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-600}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

log "The playbook catalogue is served"
api "$API/v1/playbooks" | jq -e '.playbooks | length >= 2' >/dev/null || fail "catalogue not served"

log "Launching dvwa-busy"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-playbook-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
for ((i = 0; i < READY_TIMEOUT; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] && break
  sleep 5
done
[[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] || fail "run did not reach running"

log "Running the Linux reconnaissance sweep"
RES=$(api -X POST "$API/v1/runs/$RUN/playbooks" -H 'Content-Type: application/json' -d '{"playbook":"linux-recon-sweep"}')
jq '.steps[] | {name, tactic, succeeded, skipped, summary}' <<<"$RES"
jq -e '.completed == true' <<<"$RES" >/dev/null || fail "playbook did not complete"
jq -e '[.steps[] | select(.skipped == true)] | length == 0' <<<"$RES" >/dev/null || fail "a step was skipped"
# The first two steps (whoami on attacker, system info on dvwa) have no continueOnFailure, so they must succeed.
jq -e '.steps[0].succeeded == true and .steps[1].succeeded == true' <<<"$RES" >/dev/null || fail "a required discovery step failed"
jq -e '[.steps[] | select(.tactic == "discovery")] | length >= 3' <<<"$RES" >/dev/null || fail "expected several discovery steps"

log "Running the execute-and-cover-tracks playbook"
RES=$(api -X POST "$API/v1/runs/$RUN/playbooks" -H 'Content-Type: application/json' -d '{"playbook":"execution-and-cleanup"}')
jq -e '.completed == true and (.steps | length == 2)' <<<"$RES" >/dev/null || fail "execution playbook did not complete both steps"

# The Caldera playbook step (type "caldera") is covered by the unit tests and by scripts/e2e-caldera.sh;
# it is left out here to keep this check fast and free of agent-timing.

log "An unknown playbook is rejected"
code=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$API/v1/runs/$RUN/playbooks" -H 'Content-Type: application/json' -d '{"playbook":"nope"}')
[[ $code == 400 ]] || fail "unknown playbook returned $code"

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null

log "PASS"
