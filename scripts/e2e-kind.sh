#!/usr/bin/env bash
# End-to-end check of the Plan 01 range slice against a running orchestrator and a kind cluster.
#
#   1. Launch DVWA for team A and team B through the API and wait until both runs are running.
#   2. DVWA answers from inside team A's namespace.
#   3. DVWA cannot be reached from team B's namespace or from an unrelated namespace.
#   4. Team A's range cannot reach the internet.
#   5. Each run is reachable through the access gateway at its own host name, and only there (Plan 03).
#   6. Tearing the runs down removes their namespaces and their gateway routes.
#
# Requires: curl, jq, kubectl pointed at the cluster, and the orchestrator listening on $HAYTHAM_API.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
GATEWAY_ADDR=${GATEWAY_ADDR:-127.0.0.1:80}
CURL_IMAGE=${CURL_IMAGE:-curlimages/curl:8.11.1}
READY_TIMEOUT=${READY_TIMEOUT:-600}
OUTSIDER_NS=e2e-outsider

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
uuid() { cat /proc/sys/kernel/random/uuid; }

api() { curl -sS --fail-with-body "$@"; }

# create_team NAME -> prints team id
create_team() {
  api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"$1\"}" | jq -r .id
}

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
SUFFIX=$(uuid | cut -c1-8)
RUN_A=$(launch dvwa "$(create_team "e2e-a-$SUFFIX")")
RUN_B=$(launch dvwa "$(create_team "e2e-b-$SUFFIX")")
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

# gateway HOSTNAME PATH -> prints the HTTP status the gateway returns for that host name
gateway() {
  local host=$1 path=$2
  curl -s -o /dev/null -w '%{http_code}' --max-time 10 --resolve "$host:${GATEWAY_ADDR##*:}:${GATEWAY_ADDR%:*}" \
    "http://$host:${GATEWAY_ADDR##*:}$path" || true
}

# wait_gateway HOSTNAME PATH WANT -> waits up to 60s for the gateway to answer WANT
wait_gateway() {
  local code=""
  for ((i = 0; i < 60; i += 2)); do
    code=$(gateway "$1" "$2")
    [[ $code == "$3" ]] && { echo "   ok: http://$1$2 -> $code"; return 0; }
    sleep 2
  done
  fail "http://$1$2 through the gateway: expected $3, got $code"
}

log "Each range is reachable through the access gateway"
URL_A=$(api "$API/v1/runs/$RUN_A" | jq -r '.access[0].url')
URL_B=$(api "$API/v1/runs/$RUN_B" | jq -r '.access[0].url')
[[ $URL_A == http://*.range.localhost/ && $URL_B == http://*.range.localhost/ && $URL_A != "$URL_B" ]] ||
  fail "unexpected access URLs: $URL_A $URL_B"
HOST_A=${URL_A#http://}; HOST_A=${HOST_A%/}
HOST_B=${URL_B#http://}; HOST_B=${HOST_B%/}
echo "   team A: $URL_A"
echo "   team B: $URL_B"
wait_gateway "$HOST_A" /login.php 200
wait_gateway "$HOST_B" /login.php 200
[[ $(gateway "unknown.range.localhost" /login.php) == 404 ]] || fail "unknown host name was routed"
echo "   ok: unknown host names get 404"
kubectl -n "$NS_A" get ingress gateway -o jsonpath='{.spec.rules[*].host}' | grep -q "$HOST_A" || fail "run A's route is missing"
[[ -z $(kubectl -n "$NS_A" get ingress gateway -o jsonpath='{.spec.rules[*].http.paths[*].backend.service.name}' | tr ' ' '\n' | grep -vx dvwa) ]] ||
  fail "run A's route points at something other than its dvwa service"
echo "   ok: run A's route only targets its own dvwa service"

log "The gateway reaches only exposed ports, and ranges cannot use the gateway"
# A pod carrying the gateway's labels may reach DVWA on port 80 but not the database, which the scenario
# does not expose. (haytham-access enforces Pod Security "restricted", hence the security context.)
gateway_probe() {
  local name=$1 url=$2 phase="" code
  kubectl -n haytham-access run "$name" --image="$CURL_IMAGE" --restart=Never --quiet \
    --labels=app.kubernetes.io/name=haytham-gateway \
    --overrides='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":65532,"seccompProfile":{"type":"RuntimeDefault"}},"containers":[{"name":"'"$name"'","image":"'"$CURL_IMAGE"'","command":["curl","-sS","-o","/dev/null","--connect-timeout","5","--max-time","10","'"$url"'"],"securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}' \
    >/dev/null
  for ((i = 0; i < 180; i += 2)); do
    phase=$(kubectl -n haytham-access get pod "$name" -o jsonpath='{.status.phase}' 2>/dev/null || true)
    [[ $phase == Succeeded || $phase == Failed ]] && break
    sleep 2
  done
  code=$(kubectl -n haytham-access get pod "$name" -o jsonpath='{.status.containerStatuses[0].state.terminated.exitCode}' 2>/dev/null || true)
  echo "   [haytham-access/$name] $url -> phase=$phase exit=${code:-?} $(kubectl -n haytham-access logs "$name" 2>&1 | tr '\n' ' ')" >&2
  kubectl -n haytham-access delete pod "$name" --wait=false >/dev/null 2>&1 || true
  echo "${code:-unknown}"
}
expect_reached "$(gateway_probe gw-probe-web "http://dvwa.$NS_A.svc.cluster.local/login.php")" "gateway -> team A's DVWA"
DB_CODE=$(gateway_probe gw-probe-db "http://dvwa-db.$NS_A.svc.cluster.local:3306/")
expect_blocked "$DB_CODE" "gateway -> team A's database"
expect_blocked "$(probe "$NS_B" probe-via-gateway "http://haytham-gateway.haytham-access.svc.cluster.local/login.php")" "team B range -> access gateway"

log "Browser terminal: the attacker box reaches its own DVWA and nothing else (Plan 07)"
go run ./test/e2e/termcheck -api "$API" -run "$RUN_A" \
  -cmd 'curl -s -o /dev/null -w "CODE:%{http_code}\n" http://dvwa/login.php' -want CODE:200
go run ./test/e2e/termcheck -api "$API" -run "$RUN_A" \
  -cmd "curl -s -o /dev/null --max-time 5 -w 'XTEAM:%{http_code}\n' http://dvwa.$NS_B.svc.cluster.local/login.php" -want XTEAM:000
SESSIONS=$(api "$API/v1/runs/$RUN_A/sessions")
[[ $(jq '.sessions | length' <<<"$SESSIONS") -ge 2 ]] || fail "terminal sessions not recorded: $SESSIONS"
SID=$(jq -r '.sessions[-1].id' <<<"$SESSIONS")
api "$API/v1/runs/$RUN_A/sessions/$SID" | jq -e '[.events[] | select(.type == "input") | .data] | join("") | contains("curl")' >/dev/null ||
  fail "audit log of session $SID does not contain the typed command"
echo "   ok: sessions are in the audit log with what was typed"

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
wait_gateway "$HOST_A" /login.php 404
echo "   ok: run A's route is gone"
kubectl delete namespace "$OUTSIDER_NS" --wait=false >/dev/null

log "PASS"
