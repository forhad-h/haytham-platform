import type { Metadata } from "next";
import type { ReactNode } from "react";

import "./globals.css";
import { SiteHeader } from "@/components/site-header";
import { AuthGate, AuthProvider } from "@/lib/auth";

export const metadata: Metadata = {
  title: "Ibn al-Haytham Cyber Range",
  description: "Cloud-native cyber range and adversarial simulation",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en">
      <body className="min-h-screen">
        <AuthProvider>
          <SiteHeader />
          <main className="container py-8">
            <AuthGate>{children}</AuthGate>
          </main>
        </AuthProvider>
      </body>
    </html>
  );
}
