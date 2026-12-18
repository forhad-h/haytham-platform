#!/usr/bin/env bash
# End-to-end check of the Plan 01 range slice against a running orchestrator and a kind cluster.
#
#   1. Launch DVWA for team A and team B through the API and wait until both runs are running.
#   2. DVWA answers from inside team A's namespace.
#   3. DVWA cannot be reached from team B's namespace or from an unrelated namespace.
#   4. Team A's range cannot reach the internet.
#   5. Tearing the runs down removes their namespaces.
#
# Requires: curl, jq, kubectl pointed at the cluster, and the orchestrator listening on $HAYTHAM_API.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
CURL_IMAGE=${CURL_IMAGE:-curlimages/curl:8.11.1}
READY_TIMEOUT=${READY_TIMEOUT:-600}
OUTSIDER_NS=e2e-outsider

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
uuid() { cat /proc/sys/kernel/random/uuid; }

api() { curl -sS --fail-with-body "$@"; }

# launch SCENARIO TEAM -> prints run id
launch() {
  api -X POST "$API/v1/runs" -H 'Content-Type: application/json' \
    -d "{\"scenario\":\"$1\",\"team_id\":\"$2\"}" | jq -r .id
}

# wait_status RUN STATUS TIMEOUT
wait_status() {
  local run=$1 want=$2 timeout=$3 status ns
  for ((i = 0; i < timeout; i += 5)); do
    status=$(api "$API/v1/runs/$run" | jq -r .status)
    [[ $status == "$want" ]] && return 0
    if [[ $status == failed && $want != failed ]]; then
      api "$API/v1/runs/$run" | jq .
      ns=$(api "$API/v1/runs/$run" | jq -r .cluster_namespace)
      kubectl -n "$ns" get all,events 2>/dev/null || true
      fail "run $run failed"
    fi
    sleep 5
  done
  api "$API/v1/runs/$run" | jq .
  fail "run $run did not reach $want within ${timeout}s (last: $status)"
}

# probe NAMESPACE NAME URL -> prints curl's exit code (0 = reached, 28 = timed out, 7 = refused)
probe() {
  local ns=$1 name=$2 url=$3 phase="" code
  kubectl -n "$ns" run "$name" --image="$CURL_IMAGE" --restart=Never --quiet --command -- \
    curl -k -sS -o /dev/null -w 'http %{http_code}\n' --max-time 10 "$url" >/dev/null
  for ((i = 0; i < 180; i += 2)); do
    phase=$(kubectl -n "$ns" get pod "$name" -o jsonpath='{.status.phase}' 2>/dev/null || true)
    [[ $phase == Succeeded || $phase == Failed ]] && break
    sleep 2
  done
  code=$(kubectl -n "$ns" get pod "$name" -o jsonpath='{.status.containerStatuses[0].state.terminated.exitCode}' 2>/dev/null || true)
  echo "   [$ns/$name] $url -> phase=$phase exit=${code:-?} $(kubectl -n "$ns" logs "$name" 2>&1 | tr '\n' ' ')" >&2
  kubectl -n "$ns" delete pod "$name" --wait=false >/dev/null 2>&1 || true
  echo "${code:-unknown}"
}

expect_reached() {
  [[ $1 == 0 ]] || fail "$2: expected success, curl exit $1"
  echo "   ok: $2"
}

expect_blocked() {
  [[ $1 == 28 || $1 == 7 ]] || fail "$2: expected the connection to be blocked (curl exit 28 or 7), got $1"
  echo "   ok: $2 is blocked"
}

log "Orchestrator health"
api "$API/healthz" | jq .
api "$API/v1/scenarios" | jq -e '.scenarios[] | select(.slug == "dvwa")' >/dev/null || fail "dvwa scenario not listed"

log "Launching DVWA for team A and team B"
RUN_A=$(launch dvwa "$(uuid)")
RUN_B=$(launch dvwa "$(uuid)")
echo "   run A: $RUN_A"
echo "   run B: $RUN_B"
wait_status "$RUN_A" running "$READY_TIMEOUT"
wait_status "$RUN_B" running "$READY_TIMEOUT"
NS_A=$(api "$API/v1/runs/$RUN_A" | jq -r .cluster_namespace)
NS_B=$(api "$API/v1/runs/$RUN_B" | jq -r .cluster_namespace)
echo "   namespaces: $NS_A $NS_B"
kubectl -n "$NS_A" get deploy,svc,networkpolicy,resourcequota

log "DVWA is reachable inside its own range"
expect_reached "$(probe "$NS_A" probe-self http://dvwa/login.php)" "team A -> its own DVWA"

log "DVWA is isolated from other teams and namespaces"
kubectl create namespace "$OUTSIDER_NS" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
TARGET="http://dvwa.$NS_A.svc.cluster.local/login.php"
expect_blocked "$(probe "$NS_B" probe-cross-team "$TARGET")" "team B -> team A's DVWA"
expect_blocked "$(probe "$OUTSIDER_NS" probe-outsider "$TARGET")" "unrelated namespace -> team A's DVWA"
# Control: the outsider namespace has no policies, so it can reach the API server's service.
expect_reached "$(probe "$OUTSIDER_NS" probe-control https://kubernetes.default.svc/livez)" "unrelated namespace -> kubernetes API (control)"

log "The range cannot reach the internet"
expect_blocked "$(probe "$NS_A" probe-egress https://example.com)" "team A -> internet"

log "Tearing the runs down"
api -X DELETE "$API/v1/runs/$RUN_A" >/dev/null
api -X DELETE "$API/v1/runs/$RUN_B" >/dev/null
wait_status "$RUN_A" completed 300
wait_status "$RUN_B" completed 300
for ns in "$NS_A" "$NS_B"; do
  if kubectl get namespace "$ns" >/dev/null 2>&1; then
    fail "namespace $ns still exists after teardown"
  fi
done
echo "   ok: namespaces removed"
kubectl delete namespace "$OUTSIDER_NS" --wait=false >/dev/null

log "PASS"
