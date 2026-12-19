#!/usr/bin/env bash
# Plan 06 isolation suite. Launches one range for each of N teams, then probes:
#   - every range reaches its own DVWA;
#   - no range reaches any other range (every ordered pair);
#   - no range reaches platform services (the Kubernetes API, the access gateway);
#   - platform namespaces (kube-system, an unrelated namespace) cannot reach a range;
#   - Hubble recorded the dropped cross-team flows.
# Requires: curl, jq, kubectl on a cluster with Cilium (Hubble on), and the orchestrator on $HAYTHAM_API.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
CURL_IMAGE=${CURL_IMAGE:-curlimages/curl:8.11.1}
TEAMS=${TEAMS:-3}
OUTSIDER_NS=isolation-outsider

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

wait_running() {
  local run=$1 status=""
  for ((i = 0; i < 600; i += 5)); do
    status=$(api "$API/v1/runs/$run" | jq -r .status)
    [[ $status == running ]] && return 0
    [[ $status == failed ]] && { api "$API/v1/runs/$run" | jq .; fail "run $run failed"; }
    sleep 5
  done
  fail "run $run did not start (last: $status)"
}

# probe NAMESPACE NAME URL -> curl's exit code (0 reached, 28 timed out, 7 refused)
probe() {
  local ns=$1 name=$2 url=$3 phase="" code
  kubectl -n "$ns" run "$name" --image="$CURL_IMAGE" --restart=Never --quiet --command -- \
    curl -k -sS -o /dev/null --connect-timeout 5 --max-time 10 "$url" >/dev/null
  for ((i = 0; i < 180; i += 2)); do
    phase=$(kubectl -n "$ns" get pod "$name" -o jsonpath='{.status.phase}' 2>/dev/null || true)
    [[ $phase == Succeeded || $phase == Failed ]] && break
    sleep 2
  done
  code=$(kubectl -n "$ns" get pod "$name" -o jsonpath='{.status.containerStatuses[0].state.terminated.exitCode}' 2>/dev/null || true)
  kubectl -n "$ns" delete pod "$name" --wait=false >/dev/null 2>&1 || true
  echo "${code:-unknown}"
}

reached() { local c; c=$(probe "$@"); [[ $c == 0 ]] || fail "$1 -> $3: expected success, curl exit $c"; echo "   ok: $1 -> $3"; }
blocked() { local c; c=$(probe "$@"); [[ $c == 28 || $c == 7 ]] || fail "$1 -> $3: expected blocked, curl exit $c"; echo "   ok: $1 -> $3 blocked"; }

log "Launching $TEAMS ranges"
SUFFIX=$(date +%s)
RUNS=() NSS=()
for i in $(seq 1 "$TEAMS"); do
  team=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"iso-$i-$SUFFIX\"}" | jq -r .id)
  RUNS+=("$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa\",\"team_id\":\"$team\"}" | jq -r .id)")
done
for run in "${RUNS[@]}"; do
  wait_running "$run"
  NSS+=("$(api "$API/v1/runs/$run" | jq -r .cluster_namespace)")
done
echo "   namespaces: ${NSS[*]}"
kubectl -n "${NSS[0]}" get ciliumnetworkpolicies.cilium.io 2>/dev/null || kubectl -n "${NSS[0]}" get networkpolicy

log "Each range reaches itself"
for ns in "${NSS[@]}"; do reached "$ns" self "http://dvwa/login.php"; done

log "No range reaches another (every ordered pair)"
for from in "${NSS[@]}"; do
  for to in "${NSS[@]}"; do
    [[ $from == "$to" ]] && continue
    blocked "$from" "x-${to#range-}" "http://dvwa.$to.svc.cluster.local/login.php"
  done
done

log "Ranges cannot reach platform services"
for ns in "${NSS[@]}"; do
  blocked "$ns" api-server "https://kubernetes.default.svc/livez"
  blocked "$ns" gateway "http://haytham-gateway.haytham-access.svc.cluster.local/"
done

log "Platform and unrelated namespaces cannot reach a range"
kubectl create namespace "$OUTSIDER_NS" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
blocked "$OUTSIDER_NS" outsider "http://dvwa.${NSS[0]}.svc.cluster.local/login.php"
blocked kube-system iso-probe "http://dvwa.${NSS[0]}.svc.cluster.local/login.php"
reached "$OUTSIDER_NS" control "https://kubernetes.default.svc/livez"

log "Hubble recorded the dropped cross-team flows"
FROM=${NSS[1]} TO=${NSS[0]} found=0
for pod in $(kubectl -n kube-system get pod -l k8s-app=cilium -o jsonpath='{.items[*].metadata.name}'); do
  n=$(kubectl -n kube-system exec "$pod" -c cilium-agent -- \
    hubble observe --verdict DROPPED --from-namespace "$FROM" --to-namespace "$TO" --since 30m -o jsonpb 2>/dev/null | wc -l)
  echo "   $pod: $n dropped flows $FROM -> $TO"
  found=$((found + n))
done
((found > 0)) || fail "Hubble shows no dropped flows from $FROM to $TO"
kubectl -n kube-system exec "$(kubectl -n kube-system get pod -l k8s-app=cilium -o jsonpath='{.items[0].metadata.name}')" \
  -c cilium-agent -- sh -c 'test -s /var/run/cilium/hubble/events.log' || fail "Hubble flow export file is empty"
echo "   ok: Hubble flow export is being written"

log "Tearing down"
for run in "${RUNS[@]}"; do api -X DELETE "$API/v1/runs/$run" >/dev/null; done
kubectl delete namespace "$OUTSIDER_NS" --wait=false >/dev/null
log "PASS"
