#!/usr/bin/env bash
# Plan 15 acceptance: a dvwa-busy range gets its own Caldera server; the orchestrator installs a Sandcat
# agent into dvwa, the agent checks in, an operation with the stockpile "Discovery" adversary runs
# through the API and executes abilities on dvwa; the attacker box cannot reach Caldera. Needs the
# orchestrator started with --caldera-image.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-900}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

wait_status() {
  local run=$1 want=$2 timeout=$3 status
  for ((i = 0; i < timeout; i += 5)); do
    status=$(api "$API/v1/runs/$run" | jq -r .status)
    [[ $status == "$want" ]] && return 0
    [[ $status == failed && $want != failed ]] && { api "$API/v1/runs/$run" | jq .; fail "run $run failed"; }
    sleep 5
  done
  fail "run $run did not reach $want within ${timeout}s (last: $status)"
}

log "Launching dvwa-busy with adversary emulation"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-caldera-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
wait_status "$RUN" running "$READY_TIMEOUT"
NS=$(api "$API/v1/runs/$RUN" | jq -r .cluster_namespace)
kubectl -n "$NS" get deploy caldera

log "Installing the Sandcat agent into dvwa"
api -X POST "$API/v1/runs/$RUN/emulation/agents" | tee /tmp/installs.json | jq .
jq -e '.installs | all(.ok)' /tmp/installs.json >/dev/null || fail "agent install failed"
for ((i = 0; i < 120; i += 5)); do
  N=$(api "$API/v1/runs/$RUN/emulation/agents" | jq '[.agents[] | select(.group == "red")] | length')
  [[ $N -ge 1 ]] && break
  sleep 5
done
[[ ${N:-0} -ge 1 ]] || { kubectl -n "$NS" exec deploy/dvwa -- cat /tmp/sandcat.log || true; fail "no agent checked in"; }
api "$API/v1/runs/$RUN/emulation/agents" | jq '.agents'

log "Running the Discovery adversary"
api "$API/v1/runs/$RUN/emulation/adversaries" | jq -e '.adversaries[] | select(.name == "Discovery")' >/dev/null || fail "Discovery adversary not listed"
OP=$(api -X POST "$API/v1/runs/$RUN/emulation/operations" -H 'Content-Type: application/json' -d '{"adversary":"Discovery","name":"e2e discovery"}' | jq -r .id)
echo "   operation $OP"
for ((i = 0; i < 300; i += 10)); do
  OPS=$(api "$API/v1/runs/$RUN/emulation/operations")
  SUCCEEDED=$(jq --arg id "$OP" '.operations[] | select(.id == $id) | .succeeded' <<<"$OPS")
  STATE=$(jq -r --arg id "$OP" '.operations[] | select(.id == $id) | .state' <<<"$OPS")
  echo "   state=$STATE succeeded=$SUCCEEDED"
  [[ ${SUCCEEDED:-0} -ge 3 ]] && break
  sleep 10
done
jq --arg id "$OP" '.operations[] | select(.id == $id)' <<<"$OPS"
[[ ${SUCCEEDED:-0} -ge 3 ]] || fail "the operation did not execute abilities on dvwa"
echo "   ok: $SUCCEEDED abilities ran on dvwa"

log "Trainees cannot reach Caldera"
go run ./test/e2e/termcheck -api "$API" -run "$RUN" \
  -cmd 'nc -z -w 5 caldera 8888; echo "CALDERA:$?"' -want CALDERA:1

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
wait_status "$RUN" completed 300

log "PASS"
