#!/usr/bin/env bash
# Plan 08 e2e: a KubeVirt VM host boots inside a range, is reachable from the attacker box, and its VNC
# console answers through the orchestrator. Needs KubeVirt (make kubevirt-install) and the orchestrator.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
BOOT_TIMEOUT=${BOOT_TIMEOUT:-1500}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"vm-$(date +%s)\"}" | jq -r .id)
log "Launching the vm-demo scenario"
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"vm-demo\",\"team_id\":\"$TEAM\"}" | jq -r .id)
NS=$(api "$API/v1/runs/$RUN" | jq -r .cluster_namespace)
status=""
for ((i = 0; i < BOOT_TIMEOUT; i += 10)); do
  status=$(api "$API/v1/runs/$RUN" | jq -r .status)
  [[ $status == running ]] && break
  [[ $status == failed ]] && { api "$API/v1/runs/$RUN" | jq .; kubectl -n "$NS" get vm,vmi,pods,events; fail "run failed"; }
  ((i % 60 == 0)) && kubectl -n "$NS" get vmi 2>/dev/null | tail -n +2 || true
  sleep 10
done
[[ $status == running ]] || { kubectl -n "$NS" get vm,vmi,pods,events || true; fail "VM did not boot within ${BOOT_TIMEOUT}s"; }
echo "   ok: VM instance is ready"

log "The VM is reachable from the attacker box"
ok=""
for _ in $(seq 1 30); do
  if go run ./test/e2e/termcheck -api "$API" -run "$RUN" -timeout 60s \
    -cmd 'nc -z -w 5 target 22 && echo SSH-PORT-OPEN' -want SSH-PORT-OPEN; then ok=1; break; fi
  sleep 10 # sshd starts a little after the VM reports ready
done
[[ -n $ok ]] || fail "attacker box could not reach the VM's SSH port"

log "The VM console answers through the orchestrator"
go run ./test/e2e/vnccheck -api "$API" -run "$RUN" -host target

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
log "PASS"
