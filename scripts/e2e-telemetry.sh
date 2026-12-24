#!/usr/bin/env bash
# Plan 18 acceptance: the range telemetry pipeline stores events and tags attacker activity.
#  - a host snapshot collects processes and listening sockets from a range container into the event store;
#  - an atomic technique test run from the attacker box lands as an event tagged is_attacker=true;
#  - the events API filters by attacker, host and type.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
READY_TIMEOUT=${READY_TIMEOUT:-600}

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }
api() { curl -sS --fail-with-body "$@"; }

log "Launching dvwa-busy"
TEAM=$(api -X POST "$API/v1/teams" -H 'Content-Type: application/json' -d "{\"name\":\"e2e-telemetry-$(cut -c1-8 /proc/sys/kernel/random/uuid)\"}" | jq -r .id)
RUN=$(api -X POST "$API/v1/runs" -H 'Content-Type: application/json' -d "{\"scenario\":\"dvwa-busy\",\"team_id\":\"$TEAM\"}" | jq -r .id)
for ((i = 0; i < READY_TIMEOUT; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] && break
  sleep 5
done
[[ $(api "$API/v1/runs/$RUN" | jq -r .status) == running ]] || fail "run did not reach running"

log "The events feed starts empty"
api "$API/v1/runs/$RUN/events" | jq -e '.events | length == 0' >/dev/null || fail "events were not empty at start"

log "Collect a host snapshot from dvwa and the attacker box"
COLLECTED=$(api -X POST "$API/v1/runs/$RUN/collect" -H 'Content-Type: application/json' -d '{"hosts":["dvwa","attacker"]}')
jq . <<<"$COLLECTED"
jq -e '.collected.dvwa > 0 and .collected.attacker > 0' <<<"$COLLECTED" >/dev/null || fail "snapshot collected no events"

log "Process-exec events were stored for the web host"
api "$API/v1/runs/$RUN/events?type=process_exec&host=dvwa" | jq -e '.events | length > 0' >/dev/null || fail "no process events for dvwa"

log "Attacker-box events are tagged is_attacker, the web host's are not"
api "$API/v1/runs/$RUN/events?attacker=true" | jq -e '.events | length > 0 and all(.[]; .is_attacker == true and .source_id == "attacker")' >/dev/null || fail "attacker filter wrong"
api "$API/v1/runs/$RUN/events?attacker=false" | jq -e 'all(.events[]; .is_attacker == false)' >/dev/null || fail "non-attacker filter wrong"

log "An atomic test from the attacker box lands as an is_attacker event with its technique"
api -X POST "$API/v1/runs/$RUN/atomics" -H 'Content-Type: application/json' -d '{"host":"attacker","atomic":"t1082-system-info"}' >/dev/null
ATOMIC=$(api "$API/v1/runs/$RUN/events?type=atomic_run")
jq . <<<"$ATOMIC"
jq -e '.events | length == 1 and .[0].is_attacker == true and .[0].mitre_technique == "T1082"' <<<"$ATOMIC" >/dev/null || fail "atomic run event not recorded/tagged"

log "Session recording endpoints answer (Plan 25): list is an array, unknown session annotates 404"
api "$API/v1/runs/$RUN/sessions" | jq -e '.sessions | type == "array"' >/dev/null || fail "sessions list not an array"
MISSING=$(uuidgen 2>/dev/null || cat /proc/sys/kernel/random/uuid)
CODE=$(curl -sS -o /dev/null -w '%{http_code}' -X POST \
  "$API/v1/runs/$RUN/sessions/$MISSING/annotations" \
  -H 'Content-Type: application/json' -d '{"at_ms":0,"text":"nope"}')
[[ "$CODE" == 404 ]] || fail "annotating an unknown session returned $CODE, want 404"

log "Tearing down"
api -X DELETE "$API/v1/runs/$RUN" >/dev/null
for ((i = 0; i < 300; i += 5)); do
  [[ $(api "$API/v1/runs/$RUN" | jq -r .status) == completed ]] && break
  sleep 5
done

log "PASS"
