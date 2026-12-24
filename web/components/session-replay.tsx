"use client";

import "@xterm/xterm/css/xterm.css";
import { useCallback, useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { api, type SessionAnnotation, type SessionEvent } from "@/lib/api";

interface Frame {
  offsetMs: number;
  data: string;
}

const SPEEDS = [1, 2, 4, 8];

// SessionReplay plays back a recorded terminal session (Plan 25): it writes the recorded output to an
// xterm terminal on a timeline, shows instructor annotations as markers, and lets an instructor add one
// at the current playhead.
export function SessionReplay({ runId, sessionId }: { runId: string; sessionId: string }) {
  const host = useRef<HTMLDivElement>(null);
  const termRef = useRef<{ write: (d: string) => void; reset: () => void; dispose: () => void } | null>(null);
  const frames = useRef<Frame[]>([]);
  const writtenTo = useRef(0); // index of next frame to write
  const raf = useRef<number | null>(null);
  const lastTick = useRef<number>(0);

  const [duration, setDuration] = useState(0);
  const [playhead, setPlayhead] = useState(0); // ms
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState(2);
  const [annotations, setAnnotations] = useState<SessionAnnotation[]>([]);
  const [note, setNote] = useState("");
  const [error, setError] = useState<string>();

  const reloadNotes = useCallback(async () => {
    try {
      const rec = await api.session(runId, sessionId);
      setAnnotations(rec.annotations);
    } catch {
      /* non-fatal */
    }
  }, [runId, sessionId]);

  // Load the recording and set up the terminal.
  useEffect(() => {
    let disposed = false;
    (async () => {
      try {
        const [{ Terminal }, rec] = await Promise.all([import("@xterm/xterm"), api.session(runId, sessionId)]);
        if (disposed || !host.current) return;
        const term = new Terminal({ fontSize: 13, convertEol: false, disableStdin: true, rows: 24 });
        term.open(host.current);
        termRef.current = term;

        const events = rec.events.filter((e: SessionEvent) => e.type === "output" && e.data);
        const t0 = rec.events.length ? new Date(rec.events[0].at).getTime() : 0;
        const end = rec.events.length ? new Date(rec.events[rec.events.length - 1].at).getTime() : 0;
        frames.current = events.map((e) => ({ offsetMs: new Date(e.at).getTime() - t0, data: e.data as string }));
        setDuration(Math.max(0, end - t0));
        setAnnotations(rec.annotations);
      } catch (e) {
        if (!disposed) setError(e instanceof Error ? e.message : String(e));
      }
    })();
    return () => {
      disposed = true;
      if (raf.current) cancelAnimationFrame(raf.current);
      termRef.current?.dispose();
      termRef.current = null;
    };
  }, [runId, sessionId]);

  // Write every frame up to ms (resetting first if seeking backwards).
  const renderTo = useCallback((ms: number) => {
    const term = termRef.current;
    if (!term) return;
    if (ms < (frames.current[writtenTo.current - 1]?.offsetMs ?? 0)) {
      term.reset();
      writtenTo.current = 0;
    }
    while (writtenTo.current < frames.current.length && frames.current[writtenTo.current].offsetMs <= ms) {
      term.write(frames.current[writtenTo.current].data);
      writtenTo.current++;
    }
  }, []);

  // Animation loop.
  useEffect(() => {
    if (!playing) return;
    lastTick.current = performance.now();
    const step = (now: number) => {
      const dt = (now - lastTick.current) * speed;
      lastTick.current = now;
      setPlayhead((p) => {
        const next = Math.min(duration, p + dt);
        renderTo(next);
        if (next >= duration) setPlaying(false);
        return next;
      });
      raf.current = requestAnimationFrame(step);
    };
    raf.current = requestAnimationFrame(step);
    return () => {
      if (raf.current) cancelAnimationFrame(raf.current);
    };
  }, [playing, speed, duration, renderTo]);

  function seek(ms: number) {
    setPlayhead(ms);
    renderTo(ms);
  }

  async function addNote() {
    if (!note.trim()) return;
    try {
      await api.annotateSession(runId, sessionId, Math.round(playhead), note.trim());
      setNote("");
      await reloadNotes();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  const pct = duration > 0 ? (playhead / duration) * 100 : 0;

  return (
    <div className="space-y-3">
      {error && <p className="text-sm text-destructive">{error}</p>}
      <div ref={host} className="overflow-hidden rounded-md border bg-black p-1" />

      <div className="relative h-6 rounded bg-muted">
        <div className="absolute inset-y-0 left-0 rounded bg-primary/30" style={{ width: `${pct}%` }} />
        {annotations.map((a) => (
          <span
            key={a.id}
            title={`${a.text}${a.author ? ` — ${a.author}` : ""}`}
            className="absolute top-0 h-6 w-0.5 cursor-pointer bg-[var(--text-warning,#d97706)]"
            style={{ left: `${duration > 0 ? (a.at_ms / duration) * 100 : 0}%` }}
            onClick={() => seek(a.at_ms)}
          />
        ))}
        <input
          type="range"
          aria-label="Timeline"
          min={0}
          max={Math.max(1, duration)}
          value={playhead}
          onChange={(e) => {
            setPlaying(false);
            seek(Number(e.target.value));
          }}
          className="absolute inset-0 h-6 w-full cursor-pointer opacity-0"
        />
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" onClick={() => setPlaying((p) => !p)} disabled={duration === 0}>
          {playing ? "Pause" : "Play"}
        </Button>
        <select
          aria-label="Speed"
          className="rounded-md border border-input bg-background px-2 py-1 text-sm"
          value={speed}
          onChange={(e) => setSpeed(Number(e.target.value))}
        >
          {SPEEDS.map((s) => (
            <option key={s} value={s}>
              {s}×
            </option>
          ))}
        </select>
        <span className="font-mono text-xs text-muted-foreground">
          {(playhead / 1000).toFixed(1)}s / {(duration / 1000).toFixed(1)}s
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="max-w-xs"
          placeholder="Annotate at playhead"
          value={note}
          onChange={(e) => setNote(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && addNote()}
        />
        <Button size="sm" variant="ghost" onClick={addNote} disabled={!note.trim()}>
          Add annotation
        </Button>
      </div>

      {annotations.length > 0 && (
        <ul className="space-y-1 text-sm">
          {annotations.map((a) => (
            <li key={a.id}>
              <button type="button" className="font-mono text-muted-foreground hover:text-foreground" onClick={() => seek(a.at_ms)}>
                {(a.at_ms / 1000).toFixed(1)}s
              </button>{" "}
              — {a.text}
              {a.author ? <span className="text-muted-foreground"> ({a.author})</span> : null}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
