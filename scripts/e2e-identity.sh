#!/usr/bin/env bash
# Plan 04 identity e2e against a dev Keycloak (deploy/keycloak) and an orchestrator started with
# --auth=oidc. Tokens come from the dev realm's password grant; the browser login flow is covered by
# web/e2e-identity (Playwright).
#
# Requires: curl, jq; Keycloak on $KEYCLOAK (realm haytham) and the orchestrator on $HAYTHAM_API.
set -euo pipefail

API=${HAYTHAM_API:-http://127.0.0.1:8080}
KEYCLOAK=${KEYCLOAK:-http://localhost:8180}
TOKEN_URL="$KEYCLOAK/realms/haytham/protocol/openid-connect/token"

log() { printf '\n==> %s\n' "$*"; }
fail() { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }

token() {
  curl -sS --fail-with-body "$TOKEN_URL" -d grant_type=password -d client_id=haytham-web \
    -d "username=$1" -d "password=$1" -d scope=openid | jq -r .access_token
}

# call TOKEN METHOD PATH [JSON] -> prints "STATUS BODY"
call() {
  local tok=$1 method=$2 path=$3 body=${4:-}
  local args=(-sS -o /tmp/e2e-body -w '%{http_code}' -X "$method" "$API$path")
  [[ -n $tok ]] && args+=(-H "Authorization: Bearer $tok")
  [[ -n $body ]] && args+=(-H 'Content-Type: application/json' -d "$body")
  local code
  code=$(curl "${args[@]}")
  echo "$code $(cat /tmp/e2e-body)"
}

# expect WANT_STATUS DESCRIPTION -- call args...
expect() {
  local want=$1 what=$2
  shift 3
  local out code
  out=$(call "$@")
  code=${out%% *}
  [[ $code == "$want" ]] || fail "$what: expected $want, got $out"
  echo "   ok: $what ($code)" >&2
  echo "${out#* }"
}

log "Config is public and announces OIDC"
curl -sS "$API/v1/config" | jq -e '.auth == "oidc" and .client_id == "haytham-web"' >/dev/null || fail "bad /v1/config"

log "Tokens from Keycloak"
INSTRUCTOR=$(token instructor1)
TRAINEE1=$(token trainee1)
TRAINEE2=$(token trainee2)
[[ $INSTRUCTOR != null && $TRAINEE1 != null && $TRAINEE2 != null ]] || fail "could not get tokens"

log "Authentication is enforced"
expect 401 "no token -> runs" -- "" GET /v1/runs >/dev/null
expect 401 "garbage token -> runs" -- "not-a-jwt" GET /v1/runs >/dev/null
expect 200 "instructor -> me" -- "$INSTRUCTOR" GET /v1/me | jq -e '.role == "instructor" and .user.username == "instructor1"' >/dev/null
expect 200 "trainee1 -> me" -- "$TRAINEE1" GET /v1/me | jq -e '.role == "trainee"' >/dev/null

log "Only instructors manage teams"
SUFFIX=$(date +%s)
expect 403 "trainee creates a team" -- "$TRAINEE1" POST /v1/teams "{\"name\":\"t-$SUFFIX\"}" >/dev/null
RED=$(expect 201 "instructor creates red" -- "$INSTRUCTOR" POST /v1/teams "{\"name\":\"red-$SUFFIX\"}" | jq -r .id)
BLUE=$(expect 201 "instructor creates blue" -- "$INSTRUCTOR" POST /v1/teams "{\"name\":\"blue-$SUFFIX\"}" | jq -r .id)
expect 200 "instructor adds trainee1 to red" -- "$INSTRUCTOR" POST "/v1/teams/$RED/members" '{"username":"trainee1"}' >/dev/null
expect 200 "instructor adds trainee2 to blue" -- "$INSTRUCTOR" POST "/v1/teams/$BLUE/members" '{"username":"trainee2"}' >/dev/null
expect 403 "trainee1 adds a member" -- "$TRAINEE1" POST "/v1/teams/$RED/members" '{"username":"trainee2"}' >/dev/null

log "Trainees see only their own team"
expect 200 "trainee1 lists teams" -- "$TRAINEE1" GET /v1/teams | jq -e --arg red "$RED" '[.teams[].id] == [$red]' >/dev/null ||
  fail "trainee1 should see only red"
expect 404 "trainee2 reads red" -- "$TRAINEE2" GET "/v1/teams/$RED" >/dev/null

log "Only instructors launch; trainees see only their team's runs"
expect 403 "trainee1 launches" -- "$TRAINEE1" POST /v1/runs "{\"scenario\":\"dvwa\",\"team_id\":\"$RED\"}" >/dev/null
RUN=$(expect 202 "instructor launches for red" -- "$INSTRUCTOR" POST /v1/runs "{\"scenario\":\"dvwa\",\"team_id\":\"$RED\"}" | jq -r .id)
expect 200 "trainee1 lists runs" -- "$TRAINEE1" GET /v1/runs | jq -e --arg run "$RUN" '[.runs[].id] | index($run) != null' >/dev/null ||
  fail "trainee1 should see red's run"
expect 200 "trainee2 lists runs" -- "$TRAINEE2" GET /v1/runs | jq -e --arg run "$RUN" '[.runs[].id] | index($run) == null' >/dev/null ||
  fail "trainee2 must not see red's run"
expect 200 "trainee1 reads red's run" -- "$TRAINEE1" GET "/v1/runs/$RUN" >/dev/null
expect 404 "trainee2 reads red's run" -- "$TRAINEE2" GET "/v1/runs/$RUN" >/dev/null
expect 403 "trainee1 tears down" -- "$TRAINEE1" DELETE "/v1/runs/$RUN" >/dev/null
expect 202 "instructor tears down" -- "$INSTRUCTOR" DELETE "/v1/runs/$RUN" >/dev/null

log "PASS"
