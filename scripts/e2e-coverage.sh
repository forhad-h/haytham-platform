#!/usr/bin/env bash
# Plan 22 acceptance (coverage): a run reports ATT&CK coverage and exports a Navigator layer.
#  - the scenario's techniques read as planned, none executed yet;
#  - after an atomic technique test runs, that technique reads as executed;
#  - the Navigator layer export is a valid enterprise-attack layer with techniques.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-600}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

log "Launching dvwa-busy"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-coverage-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
for ((i = 0; i < READY_TIMEOUT; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] && break
  sleep 5
done
[[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] || fail "run did not reach running"

log "The scenario's techniques read as planned, none executed yet"
COV=$(api "$API/v1/runs/$RUN/coverage")
jq . <<<"$COV"
jq -e '.planned > 0 and .executed == 0' <<<"$COV" >/dev/null || fail "unexpected initial coverage"

log "Run a discovery technique (T1082) on dvwa"
api -X POST "$API/v1/runs/$RUN/atomics" -H 'Content-Type: application/json' -d '{"host":"dvwa","atomic":"t1082-system-info"}' >/dev/null

log "Coverage now marks T1082 executed"
COV=$(api "$API/v1/runs/$RUN/coverage")
jq -e '.executed >= 1' <<<"$COV" >/dev/null || fail "no executed techniques after an atomic run"
jq -e '.techniques[] | select(.id == "T1082") | .executed == true' <<<"$COV" >/dev/null || fail "T1082 not marked executed"

log "The Navigator layer export is a valid enterprise-attack layer"
LAYER=$(api "$API/v1/runs/$RUN/coverage/navigator")
jq -e '.domain == "enterprise-attack" and .versions.layer == "4.5" and (.techniques | length > 0)' <<<"$LAYER" >/dev/null || fail "navigator layer invalid"
jq -e '.techniques[] | select(.techniqueID == "T1082") | .score == 2' <<<"$LAYER" >/dev/null || fail "T1082 not scored executed in layer"

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
for ((i = 0; i < 300; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == completed ]] && break
  sleep 5
done

log "PASS"
