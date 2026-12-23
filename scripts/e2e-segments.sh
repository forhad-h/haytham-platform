#!/usr/bin/env bash
# Plan 10 acceptance: a segmented range (juice-shop-segments: internet -> DMZ -> app -> data) lets traffic through on
# its declared links and blocks every other path between segments.
#
# Probe pods carry a segment's label, so they stand in for a host on that segment; the attacker box is
# checked through the browser terminal. Requires curl, jq, kubectl and a running orchestrator on
# $HAYTHAM_API (CI starts it with --policy-engine cilium).
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
PROBE_IMAGE=${PROBE_IMAGE:-docker.io/nicolaka/netshoot:v0.13}
READY_TIMEOUT=${READY_TIMEOUT:-600}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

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
  fail "run $run did not reach $want within ${timeout}s (last: $status)"
}

# probe SEGMENT HOST PORT -> prints nc's exit code (0 = connected) from a pod on SEGMENT ("none" for no
# segment label)
N=0
probe() {
  local seg=$1 host=$2 port=$3 name phase="" code labels
  N=$((N + 1))
  name="probe-$seg-$N"
  labels="app.kubernetes.io/name=segment-probe"
  [[ $seg != none ]] && labels="$labels,segment.haytham.io/$seg=true"
  kubectl -n "$NS" run "$name" --image="$PROBE_IMAGE" --restart=Never --quiet --labels="$labels" --command -- \
    nc -z -w 5 "$host" "$port" >/dev/null
  for ((i = 0; i < 180; i += 2)); do
    phase=$(kubectl -n "$NS" get pod "$name" -o jsonpath='{.status.phase}' 2>/dev/null || true)
    [[ $phase == Succeeded || $phase == Failed ]] && break
    sleep 2
  done
  code=$(kubectl -n "$NS" get pod "$name" -o jsonpath='{.status.containerStatuses[0].state.terminated.exitCode}' 2>/dev/null || true)
  echo "   [$seg] $host:$port -> phase=$phase exit=${code:-?}" >&2
  kubectl -n "$NS" delete pod "$name" --wait=false >/dev/null 2>&1 || true
  echo "${code:-unknown}"
}

allowed() { [[ $(probe "$1" "$2" "$3") == 0 ]] || fail "$1 -> $2:$3 should connect"; echo "   ok: $1 -> $2:$3 connects"; }
blocked() {
  local c
  c=$(probe "$1" "$2" "$3")
  [[ $c != 0 && $c != unknown ]] || fail "$1 -> $2:$3 should be blocked (nc exit $c)"
  echo "   ok: $1 -> $2:$3 is blocked"
}

log "Launching the segmented scenario"
api "$API/v1/scenarios" | jq -e '.scenarios[] | select(.slug == "juice-shop-segments") | .networks == ["internet","dmz","app","data"]' >/dev/null ||
  fail "juice-shop-segments is not listed with its four networks"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-seg-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"juice-shop-segments\",\"team_id\":\"$TEAM\"}" | jq -r .id)
wait_status "$RUN" running "$READY_TIMEOUT"
NS=$(api "$API/v1/runs/$RUN" | jq -r .cluster_namespace)
echo "   run $RUN in $NS"
kubectl -n "$NS" get pods -L segment.haytham.io/internet,segment.haytham.io/dmz,segment.haytham.io/app,segment.haytham.io/data
kubectl -n "$NS" get ciliumnetworkpolicies,networkpolicies 2>/dev/null || true

log "Inside a segment everything connects; links allow only their ports, one way"
allowed internet shop 3000
blocked internet api 5000
blocked internet db 5432
allowed dmz shop 3000
allowed dmz api 5000
blocked dmz db 5432
allowed app api 5000
allowed app db 5432
blocked app shop 3000
allowed data db 5432
blocked data api 5000
blocked data shop 3000

log "A pod on no segment reaches nothing"
blocked none shop 3000
blocked none api 5000

# The typed command is echoed back, so the wanted text ("API:1") only appears in nc's result.
log "The attacker box sits outside the DMZ and reaches only the shop"
go run ./test/e2e/termcheck -api "$API" -run "$RUN" \
  -cmd 'nc -z -w 5 shop 3000; echo "SHOP:$?"' -want SHOP:0
go run ./test/e2e/termcheck -api "$API" -run "$RUN" \
  -cmd 'nc -z -w 5 api 5000; echo "API:$?"' -want API:1
go run ./test/e2e/termcheck -api "$API" -run "$RUN" \
  -cmd 'nc -z -w 5 db 5432; echo "DB:$?"' -want DB:1

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
wait_status "$RUN" completed 300
kubectl get namespace "$NS" >/dev/null 2>&1 && fail "namespace $NS still exists"

log "PASS"
