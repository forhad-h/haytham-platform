#!/usr/bin/env bash
# Plan 20 acceptance: the scoring engine turns a captured flag into points.
#  - a fresh run scores zero with its objectives listed as not completed;
#  - submitting a valid flag captures its objective and raises the score;
#  - the wrong flag captures nothing; the same flag twice is idempotent.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-600}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

log "Launching dvwa-busy"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-scoring-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
for ((i = 0; i < READY_TIMEOUT; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] && break
  sleep 5
done
[[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] || fail "run did not reach running"

log "Provisioning this run was timed into the platform metric (Plan 14, Temporal path)"
curl -sf "$API/metrics" | grep -q 'haytham_provision_duration' \
  || fail "provision-duration metric was not recorded"

log "A fresh run scores zero with objectives not yet completed"
SCORE=$(api "$API/v1/runs/$RUN/score")
jq . <<<"$SCORE"
jq -e '.score == 0' <<<"$SCORE" >/dev/null || fail "fresh score was not zero"
jq -e '.objectives | length >= 4 and all(.[]; .completed == false)' <<<"$SCORE" >/dev/null || fail "objectives wrong at start"
jq -e '.components | map(.type) | index("objective") and index("detection") and index("speed") and index("cleanup")' <<<"$SCORE" >/dev/null || fail "missing scoring components"

log "The wrong flag captures nothing"
RES=$(api -X POST "$API/v1/runs/$RUN/flags" -H 'Content-Type: application/json' -d '{"flag":"not-a-flag"}')
jq -e '.captured == false' <<<"$RES" >/dev/null || fail "wrong flag was accepted"

log "Submitting the SQL-injection flag captures its objective and scores points"
RES=$(api -X POST "$API/v1/runs/$RUN/flags" -H 'Content-Type: application/json' -d '{"flag":"HAYTHAM{dvwa-sqli-users}"}')
jq . <<<"$RES"
jq -e '.captured == true and .objective == "sqli-users" and .score >= 100' <<<"$RES" >/dev/null || fail "valid flag did not score"

log "The objective now reads completed"
api "$API/v1/runs/$RUN/score" | jq -e '.objectives[] | select(.id == "sqli-users") | .completed == true' >/dev/null || fail "objective not marked completed"

log "The same flag again is idempotent"
RES=$(api -X POST "$API/v1/runs/$RUN/flags" -H 'Content-Type: application/json' -d '{"flag":"HAYTHAM{dvwa-sqli-users}"}')
jq -e '.captured == true and .already == true' <<<"$RES" >/dev/null || fail "resubmit was not idempotent"

log "A flag-capture event was recorded in telemetry"
api "$API/v1/runs/$RUN/events?type=flag_capture" | jq -e '.events | length >= 1' >/dev/null || fail "no flag-capture event"

log "The after-action report (Plan 26) aggregates the run, its score and a captured flag"
REPORT=$(api "$API/v1/runs/$RUN/report")
jq -e '.run.scenario == "dvwa-busy" and (.score.score | type == "number") and (.events.total >= 1)' <<<"$REPORT" >/dev/null \
  || fail "after-action report missing run/score/events"
jq -e '.score.objectives[] | select(.id == "sqli-users") | .completed == true' <<<"$REPORT" >/dev/null \
  || fail "report score does not reflect the captured flag"

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
for ((i = 0; i < 300; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == completed ]] && break
  sleep 5
done

log "PASS"
