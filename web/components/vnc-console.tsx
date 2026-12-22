"use client";

import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { consoleSocket } from "@/lib/api";

type RFBType = import("@novnc/novnc/lib/rfb").default;

/** A noVNC view of a VM host's console, through the orchestrator's VNC proxy. */
export function VNCConsole({ runId, host }: { runId: string; host: string }) {
  const screen = useRef<HTMLDivElement>(null);
  const rfb = useRef<RFBType>();
  const [state, setState] = useState<"connecting" | "connected" | "disconnected">("connecting");

  useEffect(() => {
    let disposed = false;
    (async () => {
      const { default: RFB } = await import("@novnc/novnc/lib/rfb");
      if (disposed || !screen.current) return;
      const { url, protocols } = consoleSocket(runId, host);
      const r = new RFB(screen.current, url, { wsProtocols: protocols, shared: true });
      r.scaleViewport = true;
      r.addEventListener("connect", () => setState("connected"));
      r.addEventListener("disconnect", () => setState("disconnected"));
      rfb.current = r;
    })();
    return () => {
      disposed = true;
      rfb.current?.disconnect();
    };
  }, [runId, host]);

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between">
        <p className="text-sm text-muted-foreground" data-testid="console-state">
          {state === "connecting" && "Connecting to the VM console… (a VM can take a few minutes to boot)"}
          {state === "connected" && "Connected."}
          {state === "disconnected" && "Console closed. Reload the page to reconnect."}
        </p>
        <Button variant="outline" size="sm" disabled={state !== "connected"} onClick={() => rfb.current?.sendCtrlAltDel()}>
          Send Ctrl+Alt+Del
        </Button>
      </div>
      <div ref={screen} className="h-[70vh] w-full overflow-hidden rounded-md border bg-black" />
    </div>
  );
}
