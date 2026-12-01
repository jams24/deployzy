"use client";

import { useEffect, useState } from "react";

// The dashboard and auth pages are canonical on app.deployzy.com. If one of them
// was opened on the root domain (an old bookmark, an OAuth/email landing, or a
// hardcoded deployzy.com/<route> link), move it to app. so the per-origin auth
// token lives on a single host. Returns true while a redirect is in flight.
// No-op in dev (NEXT_PUBLIC_APP_URL unset) and when already on the app host.
export function useCanonicalAppHost(): boolean {
  const [redirecting, setRedirecting] = useState(false);
  useEffect(() => {
    const app = process.env.NEXT_PUBLIC_APP_URL;
    if (!app || typeof window === "undefined") return;
    try {
      const appOrigin = new URL(app).origin;
      if (window.location.origin !== appOrigin) {
        setRedirecting(true);
        window.location.replace(appOrigin + window.location.pathname + window.location.search + window.location.hash);
      }
    } catch {}
  }, []);
  return redirecting;
}
