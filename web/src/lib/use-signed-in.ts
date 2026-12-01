import { useSyncExternalStore } from "react";

function subscribe(onChange: () => void) {
  // localStorage changes fire `storage` (other tabs). The shared .deployzy.com
  // auth cookie has no change event, so also re-check when the tab regains
  // focus — covers signing in on app. then returning to the marketing/docs tab.
  window.addEventListener("storage", onChange);
  window.addEventListener("focus", onChange);
  document.addEventListener("visibilitychange", onChange);
  return () => {
    window.removeEventListener("storage", onChange);
    window.removeEventListener("focus", onChange);
    document.removeEventListener("visibilitychange", onChange);
  };
}

function read() {
  // Same-origin token (dashboard/app host).
  try {
    if (localStorage.getItem("sm_token")) return true;
  } catch {
    // storage blocked: fall through to the shared cookie
  }
  // Cross-subdomain session flag — lets deployzy.com / docs.deployzy.com reflect
  // a session held on app.deployzy.com (where the token actually lives).
  try {
    return document.cookie.split("; ").some((c) => c === "dz_auth=1");
  } catch {
    return false;
  }
}

/** Whether a dashboard session exists (this origin's token or the shared flag). Always false during SSR. */
export function useSignedIn() {
  return useSyncExternalStore(subscribe, read, () => false);
}
