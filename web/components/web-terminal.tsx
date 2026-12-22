"use client";

import "@xterm/xterm/css/xterm.css";
import { useEffect, useRef, useState } from "react";

import { terminalSocket } from "@/lib/api";

type State = "connecting" | "open" | "closed";

/** An xterm.js terminal attached to a run's attacker box over the orchestrator's WebSocket. */
export function WebTerminal({ runId }: { runId: string }) {
  const host = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<State>("connecting");
  const [reason, setReason] = useState<string>();

  useEffect(() => {
    let disposed = false;
    let cleanup = () => {};
    (async () => {
      const [{ Terminal }, { FitAddon }] = await Promise.all([import("@xterm/xterm"), import("@xterm/addon-fit")]);
      if (disposed || !host.current) return;
      const term = new Terminal({ cursorBlink: true, fontSize: 14, convertEol: false });
      const fit = new FitAddon();
      term.loadAddon(fit);
      term.open(host.current);
      fit.fit();

      const { url, protocols } = terminalSocket(runId);
      const ws = new WebSocket(url, protocols);
      ws.binaryType = "arraybuffer";
      const encoder = new TextEncoder();
      const sendSize = () => {
        if (ws.readyState === WebSocket.OPEN) {
          ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
        }
      };
      ws.onopen = () => {
        setState("open");
        sendSize();
        term.focus();
      };
      ws.onmessage = (ev) => {
        term.write(typeof ev.data === "string" ? ev.data : new Uint8Array(ev.data as ArrayBuffer));
      };
      ws.onclose = (ev) => {
        setState("closed");
        setReason(ev.reason || (ev.code === 1006 ? "connection refused or lost" : `code ${ev.code}`));
      };
      const input = term.onData((d) => ws.readyState === WebSocket.OPEN && ws.send(encoder.encode(d)));
      const onResize = () => {
        fit.fit();
        sendSize();
      };
      window.addEventListener("resize", onResize);
      cleanup = () => {
        window.removeEventListener("resize", onResize);
        input.dispose();
        ws.close();
        term.dispose();
      };
    })();
    return () => {
      disposed = true;
      cleanup();
    };
  }, [runId]);

  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-foreground" data-testid="terminal-state">
        {state === "connecting" && "Connecting to your attacker box…"}
        {state === "open" && "Connected. Everything you type is recorded for your instructor."}
        {state === "closed" && `Session ended (${reason}). Reload the page to start a new one.`}
      </p>
      <div ref={host} className="h-[70vh] w-full overflow-hidden rounded-md border bg-black p-2" />
    </div>
  );
}
