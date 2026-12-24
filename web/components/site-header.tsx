"use client";

import Link from "next/link";
import { LogOut, Shield } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/auth";

export function SiteHeader() {
  const { state, signOut } = useAuth();
  const me = state.status === "signed-in" ? state.me : undefined;
  return (
    <header className="border-b">
      <div className="container flex h-14 items-center justify-between">
        <Link href="/" className="flex items-center gap-2 font-semibold">
          <Shield className="h-5 w-5" aria-hidden />
          Ibn al-Haytham Cyber Range
        </Link>
        <nav className="flex items-center gap-6 text-sm text-muted-foreground">
          {me?.role === "instructor" && (
            <Link href="/" className="hover:text-foreground">
              Instructor
            </Link>
          )}
          {me?.role === "instructor" && (
            <Link href="/author/" className="hover:text-foreground">
              Author
            </Link>
          )}
          {me && (
            <Link href="/trainee/" className="hover:text-foreground">
              Trainee
            </Link>
          )}
          {me && (
            <span data-testid="current-user" className="text-foreground">
              {me.user.display_name || me.user.username} · {me.role}
              {me.dev ? " (auth off)" : ""}
            </span>
          )}
          {me && !me.dev && (
            <Button variant="ghost" size="sm" onClick={() => signOut()}>
              <LogOut className="h-4 w-4" aria-hidden />
              Sign out
            </Button>
          )}
        </nav>
      </div>
    </header>
  );
}
