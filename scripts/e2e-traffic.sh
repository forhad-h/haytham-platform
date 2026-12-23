#!/usr/bin/env bash
# Plan 12 acceptance: the dvwa-busy scenario's background users show up in DVWA's access log at about the
# configured rate (60 requests per minute, 2% simulated loss), and the generator pod has resource limits
# and counts against the range's quota. Needs the orchestrator started with --traffic-image.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-600}
RATE=60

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

log "Launching dvwa-busy"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-traffic-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
wait_status "$RUN" running "$READY_TIMEOUT"
NS=$(api "$API/v1/runs/$RUN" | jq -r .cluster_namespace)
kubectl -n "$NS" rollout status deploy/traffic-office --timeout=180s

log "The generator is a quota-bound range pod"
LIMITS=$(kubectl -n "$NS" get deploy traffic-office -o jsonpath='{.spec.template.spec.containers[0].resources.limits}')
jq -e '.cpu and .memory' <<<"$LIMITS" >/dev/null || fail "traffic generator has no limits: $LIMITS"
USED=$(kubectl -n "$NS" get resourcequota range-quota -o jsonpath='{.status.used.pods}')
[[ $USED -ge 4 ]] || fail "quota counts $USED pods; want dvwa, dvwa-db, attacker and traffic-office"
echo "   ok: limits $LIMITS, quota counts $USED pods"

log "Measuring the background traffic in DVWA's access log"
sleep 90
COUNT=$(kubectl -n "$NS" logs deploy/dvwa --since=60s | grep -c 'haytham-traffic/1' || true)
echo "   $COUNT agent requests in the last 60s (configured $RATE/min, 2% loss)"
((COUNT >= RATE * 6 / 10 && COUNT <= RATE * 13 / 10)) || fail "rate $COUNT/min is not close to $RATE/min"
kubectl -n "$NS" logs deploy/dvwa --since=60s | grep 'haytham-traffic/1' | awk '{print $6, $7}' | sort | uniq -c | sort -rn | head -12 || true
# Read the log once: grep -q in a pipeline would end it early and trip pipefail.
AGENT_LOG=$(kubectl -n "$NS" logs deploy/dvwa --since=120s | grep 'haytham-traffic/1' || true)
for want in 'GET /vulnerabilities/sqli/' 'POST /login.php'; do
  grep -qF "$want" <<<"$AGENT_LOG" || fail "no '$want' requests seen"
done
kubectl -n "$NS" logs deploy/traffic-office --tail=3

log "Pausing the range pauses the generator"
api -X POST "$API/v1/runs/$RUN/pause" >/dev/null
wait_status "$RUN" paused 300
[[ $(kubectl -n "$NS" get deploy traffic-office -o jsonpath='{.spec.replicas}') == 0 ]] || fail "traffic generator still scaled up"
echo "   ok: generator scaled to zero"

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
wait_status "$RUN" completed 300

log "PASS"
