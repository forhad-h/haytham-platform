"use client";

import { useCallback, useEffect, useRef, useState } from "react";

/**
 * Calls `load` now and then every `intervalMs` while the page is visible, keeping the latest result.
 * `reload` triggers an immediate refresh (after a launch or teardown).
 */
export function usePoll<T>(load: () => Promise<T>, intervalMs: number, deps: unknown[] = []) {
  const [data, setData] = useState<T | undefined>(undefined);
  const [error, setError] = useState<string | undefined>(undefined);
  const loadRef = useRef(load);
  loadRef.current = load;

  const reload = useCallback(async () => {
    try {
      setData(await loadRef.current());
      setError(undefined);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => {
    void reload();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void reload();
    }, intervalMs);
    return () => clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- callers list what should restart polling
  }, [reload, intervalMs, ...deps]);

  return { data, error, reload };
}
