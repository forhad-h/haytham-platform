"use client";

import { usePathname } from "next/navigation";
import { UserManager, WebStorageStateStore } from "oidc-client-ts";
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { LogIn } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { api, setAccessToken, type AuthConfig, type Me } from "@/lib/api";

export const CALLBACK_PATH = "/auth/callback/";

type State =
  | { status: "loading" }
  | { status: "signed-out"; config: AuthConfig }
  | { status: "signed-in"; config: AuthConfig; me: Me }
  | { status: "error"; message: string };

interface AuthContextValue {
  state: State;
  signIn: () => Promise<void>;
  signOut: () => Promise<void>;
  manager?: UserManager;
}

const AuthContext = createContext<AuthContextValue | undefined>(undefined);

export function makeManager(config: AuthConfig): UserManager {
  const origin = window.location.origin;
  return new UserManager({
    authority: config.issuer!,
    client_id: config.client_id!,
    redirect_uri: origin + CALLBACK_PATH,
    post_logout_redirect_uri: origin + "/",
    scope: "openid profile email",
    automaticSilentRenew: true,
    userStore: new WebStorageStateStore({ store: window.sessionStorage }),
  });
}

/**
 * Loads /v1/config. With auth off every caller is a development instructor; with OIDC the user signs in
 * through Keycloak (authorization code + PKCE) and API calls carry their access token.
 */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<State>({ status: "loading" });
  const managerRef = useRef<UserManager>();
  const userToken = useRef<string>();
  const subscribed = useRef(false);

  const load = useCallback(async () => {
    try {
      const config = await api.config();
      if (config.auth === "oidc") {
        const manager = (managerRef.current ??= makeManager(config));
        const user = await manager.getUser();
        if (!user || user.expired) {
          setAccessToken(undefined);
          setState({ status: "signed-out", config });
          return;
        }
        userToken.current = user.access_token;
        setAccessToken(() => userToken.current);
        if (!subscribed.current) {
          subscribed.current = true;
          manager.events.addUserLoaded((u) => {
            userToken.current = u.access_token;
          });
          manager.events.addAccessTokenExpired(() => setState({ status: "signed-out", config }));
        }
      }
      setState({ status: "signed-in", config, me: await api.me() });
    } catch (e) {
      setState({ status: "error", message: e instanceof Error ? e.message : String(e) });
    }
  }, []);

  const pathname = usePathname();
  useEffect(() => {
    if (pathname?.startsWith(CALLBACK_PATH)) return; // the callback page finishes the login, then reloads
    void load();
  }, [load, pathname]);

  const value = useMemo<AuthContextValue>(
    () => ({
      state,
      manager: managerRef.current,
      signIn: async () => {
        await managerRef.current?.signinRedirect({ state: window.location.pathname + window.location.search });
      },
      signOut: async () => {
        const m = managerRef.current;
        setAccessToken(undefined);
        if (m) {
          await m.signoutRedirect();
        }
      },
    }),
    [state],
  );
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth outside AuthProvider");
  return ctx;
}

/** The signed-in caller. Only use inside <AuthGate>. */
export function useMe(): Me {
  const { state } = useAuth();
  if (state.status !== "signed-in") throw new Error("useMe outside AuthGate");
  return state.me;
}

/** Renders children once the caller is known; otherwise a loading line or the sign-in card. */
export function AuthGate({ children }: { children: ReactNode }) {
  const { state, signIn } = useAuth();
  const pathname = usePathname();
  if (pathname?.startsWith(CALLBACK_PATH)) return <>{children}</>;

  switch (state.status) {
    case "loading":
      return <p className="text-muted-foreground">Loading…</p>;
    case "error":
      return <p className="text-destructive">Could not reach the orchestrator: {state.message}</p>;
    case "signed-out":
      return (
        <Card className="mx-auto max-w-md">
          <CardHeader>
            <CardTitle>Sign in</CardTitle>
            <CardDescription>Use your range account to see your team&apos;s runs.</CardDescription>
          </CardHeader>
          <CardContent>
            <Button onClick={() => signIn()}>
              <LogIn className="h-4 w-4" aria-hidden />
              Sign in
            </Button>
          </CardContent>
        </Card>
      );
    default:
      return <>{children}</>;
  }
}
