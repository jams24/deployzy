"use client";

import { useEffect, useState } from "react";

// The dashboard and auth pages are canonical on app.deployzy.com. If one of them
// was opened on the root domain (an old bookmark, an OAuth/email landing, or a
// hardcoded deployzy.com/<route> link), move it to app. so the per-origin auth
// token lives on a single host. Returns true while a redirect is in flight.
// No-op in dev (NEXT_PUBLIC_APP_URL unset) and when already on the app host.
/** True when this page is open on a host other than the canonical app host
 *  (and the redirect above is about to move it). Synchronous, so a guard can
 *  check it in its own effect, which runs before the layout's. */
export function onWrongAppHost(): boolean {
  const app = process.env.NEXT_PUBLIC_APP_URL;
  if (!app || typeof window === "undefined") return false;
  try { return window.location.origin !== new URL(app).origin; } catch { return false; }
}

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
