import Link from "next/link";
import { Shield } from "lucide-react";

export function SiteHeader() {
  return (
    <header className="border-b">
      <div className="container flex h-14 items-center justify-between">
        <Link href="/" className="flex items-center gap-2 font-semibold">
          <Shield className="h-5 w-5" aria-hidden />
          Ibn al-Haytham Cyber Range
        </Link>
        <nav className="flex gap-6 text-sm text-muted-foreground">
          <Link href="/" className="hover:text-foreground">
            Instructor
          </Link>
          <Link href="/trainee/" className="hover:text-foreground">
            Trainee
          </Link>
        </nav>
      </div>
    </header>
  );
}
