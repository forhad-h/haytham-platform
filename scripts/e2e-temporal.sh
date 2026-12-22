#!/usr/bin/env bash
# Plan 05 e2e: the run lifecycle survives an orchestrator crash, pauses and resumes, and expires on time.
# Runs after scripts/e2e-kind.sh in the same job, against an orchestrator started with
# scripts/orchestrator.sh and --temporal-address.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
GATEWAY_ADDR=${GATEWAY_ADDR:-127.0.0.1:80}
HERE=$(dirname "$0")

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }
field() { api "$API/v1/runs/$1" | jq -r ".$2"; }

wait_status() {
  local run=$1 want=$2 timeout=$3 status=""
  for ((i = 0; i < timeout; i += 3)); do
    status=$(field "$run" status 2>/dev/null || echo unreachable)
    [[ $status == "$want" ]] && { echo "   ok: run is $want"; return 0; }
    [[ $status == failed && $want != failed ]] && { api "$API/v1/runs/$run" | jq .; fail "run $run failed"; }
    sleep 3
  done
  api "$API/v1/runs/$run" | jq . || true
  fail "run $run did not reach $want within ${timeout}s (last: $status)"
}

gateway_code() {
  local host=${1#http://}; host=${host%/}
  curl -s -o /dev/null -w '%{http_code}' --max-time 10 --resolve "$host:${GATEWAY_ADDR##*:}:${GATEWAY_ADDR%:*}" \
    "http://$host:${GATEWAY_ADDR##*:}/login.php" || true
}

TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"temporal-$(date +%s)\"}" | jq -r .id)

log "A run launched just before the orchestrator crashes still comes up after a restart"
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa\",\"team_id\":\"$TEAM\"}" | jq -r .id)
[[ $(field "$RUN" status) == pending ]] || fail "run should still be pending before the crash"
"$HERE/orchestrator.sh" kill
sleep 5
"$HERE/orchestrator.sh" start
wait_status "$RUN" running 600
NS=$(field "$RUN" cluster_namespace)
URL=$(field "$RUN" 'access[0].url')
[[ $(field "$RUN" expires_at) != null ]] || fail "running run has no expires_at"

log "Pause scales the range to zero and resume brings it back"
api -X POST "$API/v1/runs/$RUN/pause" >/dev/null
wait_status "$RUN" paused 120
for _ in $(seq 1 30); do
  [[ $(kubectl -n "$NS" get deploy -o jsonpath='{.items[*].spec.replicas}' | tr ' ' '\n' | sort -u) == 0 ]] && break
  sleep 2
done
[[ $(kubectl -n "$NS" get deploy -o jsonpath='{.items[*].spec.replicas}' | tr ' ' '\n' | sort -u) == 0 ]] ||
  fail "paused range still has replicas"
echo "   ok: every host scaled to 0"
[[ $(curl -s -o /dev/null -w '%{http_code}' -X POST "$API/v1/runs/$RUN/pause") == 409 ]] || fail "pausing twice should be refused"
api -X POST "$API/v1/runs/$RUN/resume" >/dev/null
wait_status "$RUN" running 600
for _ in $(seq 1 30); do [[ $(gateway_code "$URL") == 200 ]] && break; sleep 2; done
[[ $(gateway_code "$URL") == 200 ]] || fail "DVWA not reachable through the gateway after resume"
echo "   ok: DVWA answers again through the gateway"

log "A run expires and is torn down on its own"
SHORT=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' \
  -d "{\"scenario\":\"dvwa\",\"team_id\":\"$TEAM\",\"duration_minutes\":1}" | jq -r .id)
wait_status "$SHORT" running 600
SHORT_NS=$(field "$SHORT" cluster_namespace)
wait_status "$SHORT" completed 300
[[ $(field "$SHORT" status_reason) == expired* ]] || fail "expired run's reason is $(field "$SHORT" status_reason)"
kubectl get namespace "$SHORT_NS" >/dev/null 2>&1 && fail "expired run's namespace still exists"
echo "   ok: namespace $SHORT_NS removed"

log "Teardown"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
wait_status "$RUN" completed 300

log "PASS"
