"use client";

import { useCanonicalAppHost } from "@/lib/canonical-host";

// Keep authentication on the canonical app host: a sign-in/sign-up opened on the
// root domain would store its token on the wrong origin and bounce back to the
// dashboard's host guard. Redirect to app. first so the whole flow stays on one host.
export default function AuthLayout({ children }: { children: React.ReactNode }) {
  const redirecting = useCanonicalAppHost();
  if (redirecting) {
    return <div className="flex min-h-[100dvh] items-center justify-center bg-background text-[13.5px] text-muted-foreground">Redirecting…</div>;
  }
  return <>{children}</>;
}
