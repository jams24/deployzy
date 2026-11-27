"use client";

// Site-wide announcement banner (Black-Friday-style). Reads the current
// announcement from the public API and shows a full-width strip under the
// topbar until the viewer dismisses it. Dismissal is remembered per-announcement
// in localStorage, so a new announcement (new id) re-appears on its own.

import { useEffect, useState } from "react";
import { ArrowUpRightIcon, XIcon } from "@phosphor-icons/react";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";

interface Announcement {
  id: string;
  message: string;
  linkUrl?: string;
  linkLabel?: string;
  enabled: boolean;
}

export function AnnouncementBanner() {
  const [a, setA] = useState<Announcement | null>(null);

  useEffect(() => {
    let alive = true;
    fetch(`${API}/api/v1/announcement`)
      .then((r) => (r.ok ? r.json() : null))
      .then((data: Announcement | null) => {
        if (!alive || !data || !data.enabled || !data.message) return;
        try {
          if (localStorage.getItem(`dz-announce:${data.id}`)) return;
        } catch {}
        setA(data);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  if (!a) return null;

  const dismiss = () => {
    try {
      localStorage.setItem(`dz-announce:${a.id}`, "1");
    } catch {}
    setA(null);
  };

  const external = !!a.linkUrl && /^https?:\/\//.test(a.linkUrl);

  return (
    <div className="flex items-center gap-3 border-b border-black/10 bg-neutral-900 px-4 py-2 text-[13px] text-neutral-100 sm:px-6 dark:border-white/10 dark:bg-neutral-950">
      <span className="min-w-0 flex-1 truncate">{a.message}</span>
      {a.linkUrl && (
        <a
          href={a.linkUrl}
          target={external ? "_blank" : undefined}
          rel={external ? "noopener noreferrer" : undefined}
          className="inline-flex shrink-0 items-center gap-1 font-medium underline underline-offset-2 transition-colors hover:text-white"
        >
          {a.linkLabel || "Open"}
          <ArrowUpRightIcon className="h-3.5 w-3.5" />
        </a>
      )}
      <button
        type="button"
        onClick={dismiss}
        aria-label="Dismiss announcement"
        className="shrink-0 rounded p-1 text-neutral-400 transition-colors hover:text-white"
      >
        <XIcon className="h-4 w-4" />
      </button>
    </div>
  );
}
