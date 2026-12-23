#!/usr/bin/env bash
# Plan 16 acceptance: the atomics catalogue is served; an ATT&CK technique test runs inside a range host
# and reports success; a test the scenario suggests (T1082, which dvwa-busy declares) is marked; a test
# whose command must fail in an isolated range (T1105 egress) is reported as having run.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-600}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

log "The atomics catalogue is served"
api "$API/v1/atomics" | jq -e '.atomics | length >= 5' >/dev/null || fail "catalogue not served"

log "Launching dvwa-busy"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-atomics-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
for ((i = 0; i < READY_TIMEOUT; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] && break
  sleep 5
done
[[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] || fail "run did not reach running"

log "The scenario's technique (T1059.004) is suggested, and dvwa is an eligible host"
LIST=$(api "$API/v1/runs/$RUN/atomics")
jq -e '.hosts | index("dvwa")' <<<"$LIST" >/dev/null || fail "dvwa not listed as a host"
jq -e '.scenario_techniques | index("T1059.004")' <<<"$LIST" >/dev/null || fail "scenario techniques not reported"
jq -e '.atomics[] | select(.id == "t1059004-shell-marker") | .suggested == true' <<<"$LIST" >/dev/null || fail "T1059.004 test not suggested"

log "Run a discovery test on dvwa"
RES=$(api -X POST "$API/v1/runs/$RUN/atomics" -H 'Content-Type: application/json' -d '{"host":"dvwa","atomic":"t1082-system-info"}')
jq . <<<"$RES"
jq -e '.succeeded == true and .exit_code == 0' <<<"$RES" >/dev/null || fail "T1082 did not run cleanly"
jq -e '.output | test("Linux")' <<<"$RES" >/dev/null || fail "T1082 output has no uname result"

log "A file-deletion test leaves no indicator behind"
RES=$(api -X POST "$API/v1/runs/$RUN/atomics" -H 'Content-Type: application/json' -d '{"host":"dvwa","atomic":"t1070004-file-deletion"}')
jq -e '.succeeded == true and (.output | test("DELETED"))' <<<"$RES" >/dev/null || fail "file-deletion test did not report DELETED"

log "The egress test confirms the range cannot reach the internet"
RES=$(api -X POST "$API/v1/runs/$RUN/atomics" -H 'Content-Type: application/json' -d '{"host":"attacker","atomic":"t1105-egress-check"}')
jq . <<<"$RES"
jq -e '.succeeded == true and .exit_code != 0' <<<"$RES" >/dev/null || fail "egress test should have failed to download"

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
for ((i = 0; i < 300; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == completed ]] && break
  sleep 5
done

log "PASS"
