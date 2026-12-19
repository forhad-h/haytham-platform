"use client";

import { useEffect, useState } from "react";

import { makeManager } from "@/lib/auth";
import { api } from "@/lib/api";

// Keycloak redirects here with the authorization code; finish the PKCE exchange and go back.
export default function AuthCallback() {
  const [error, setError] = useState<string>();
  useEffect(() => {
    (async () => {
      try {
        const manager = makeManager(await api.config());
        const user = await manager.signinRedirectCallback();
        const back = typeof user.state === "string" && user.state.startsWith("/") ? user.state : "/";
        window.location.replace(back);
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      }
    })();
  }, []);
  return error ? <p className="text-destructive">Sign-in failed: {error}</p> : <p>Signing you in…</p>;
}
