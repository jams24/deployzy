"use client";

import { useSyncExternalStore } from "react";
import { API, headers } from "@/components/project/project-shared";
import { writeAuthFlagCookie } from "@/lib/api";

// One shared fetch of the signed-in user and admin flag for the whole dashboard
// shell. The sidebar, topbar and command menu all read it, so it must not be
// fetched once per component.

export interface Me {
  id: string;
  name: string;
  email: string;
  plan: string;
}

interface Session {
  me: Me | null;
  isAdmin: boolean;
}

let session: Session = { me: null, isAdmin: false };
let started = false;
const listeners = new Set<() => void>();

function set(patch: Partial<Session>) {
  session = { ...session, ...patch };
  listeners.forEach((l) => l());
}

let lastMe = 0;
function fetchMe() {
  lastMe = Date.now();
  fetch(`${API}/api/v1/users/me`, { headers: headers() })
    .then((r) => (r.ok ? r.json() : null))
    .then((u) => u && set({ me: { id: u.id, name: u.name ?? "", email: u.email ?? "", plan: u.plan ?? "free" } }))
    .catch(() => {});
}

/** Re-read the signed-in user now (e.g. right after a plan change), so the
 *  sidebar badge, topbar Upgrade button and account menu update in place. */
export function refreshSession() {
  if (typeof window === "undefined" || !localStorage.getItem("sm_token")) return;
  fetchMe();
}

function load() {
  if (started || typeof window === "undefined" || !localStorage.getItem("sm_token")) return;
  started = true;
  // Backfill the cross-subdomain session flag for sessions that predate it, so
  // the marketing/docs navbar reflects the signed-in state.
  writeAuthFlagCookie(true);
  fetchMe();
  // A plan can change while the tab sits open (a crypto payment confirming in
  // another tab). Re-check when the user comes back, at most once a minute.
  const onBack = () => {
    if (document.visibilityState === "visible" && Date.now() - lastMe > 60_000) refreshSession();
  };
  window.addEventListener("focus", onBack);
  document.addEventListener("visibilitychange", onBack);
  fetch(`${API}/api/v1/admin/stats`, { headers: headers() })
    .then((r) => r.ok && set({ isAdmin: true }))
    .catch(() => {});
}

function subscribe(cb: () => void) {
  listeners.add(cb);
  load();
  return () => listeners.delete(cb);
}

const SERVER: Session = { me: null, isAdmin: false };

export function useSession(): Session {
  return useSyncExternalStore(subscribe, () => session, () => SERVER);
}

export function initials(text: string): string {
  return (
    text
      .split(/[\s@._-]+/)
      .filter(Boolean)
      .map((p) => p[0])
      .join("")
      .slice(0, 2)
      .toUpperCase() || "U"
  );
}

const subscribeNoop = () => () => {};
/** ⌘ on Apple platforms, Ctrl elsewhere. */
export function useModKey(): string {
  return useSyncExternalStore(
    subscribeNoop,
    () => (/Mac|iPhone|iPad/.test(navigator.platform) ? "⌘" : "Ctrl "),
    () => "⌘",
  );
}
