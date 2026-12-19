#!/usr/bin/env bash
# Start or stop the orchestrator binary in the background for e2e jobs.
#   ORCH_ARGS="--addr 127.0.0.1:8080 ..." scripts/orchestrator.sh start
#   scripts/orchestrator.sh kill      # SIGKILL, as a crash would
set -euo pipefail

BIN=${ORCH_BIN:-./bin/haytham-orchestrator}
LOG=${ORCH_LOG:-orchestrator.log}
PIDFILE=${ORCH_PIDFILE:-orchestrator.pid}
HEALTH=${ORCH_HEALTH:-http://127.0.0.1:8080/healthz}

case ${1:-} in
start)
  # shellcheck disable=SC2086 # ORCH_ARGS is a list of flags
  nohup "$BIN" serve ${ORCH_ARGS:-} >>"$LOG" 2>&1 &
  echo $! >"$PIDFILE"
  for _ in $(seq 1 60); do
    curl -sf "$HEALTH" >/dev/null && { echo "orchestrator up (pid $(cat "$PIDFILE"))"; exit 0; }
    sleep 1
  done
  tail -50 "$LOG"
  exit 1
  ;;
kill)
  kill -9 "$(cat "$PIDFILE")"
  while kill -0 "$(cat "$PIDFILE")" 2>/dev/null; do sleep 0.2; done
  echo "orchestrator killed"
  ;;
*)
  echo "usage: $0 start|kill" >&2
  exit 2
  ;;
esac
