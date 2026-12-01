"use client";

// Site-wide announcement banner. Reads the current announcement from the public
// API and shows a full-width strip under the topbar until the viewer dismisses
// it. Styled by severity (info / success / warning / danger) with a matching
// icon, like a status bar. Dismissal is remembered per-announcement id in
// localStorage, so a new announcement (new id) re-appears on its own.

import { useEffect, useState } from "react";
import {
  ArrowUpRightIcon, CheckCircleIcon, InfoIcon, WarningIcon, WarningOctagonIcon, XIcon,
  type Icon as PhosphorIcon,
} from "@phosphor-icons/react";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";

type BannerType = "info" | "success" | "warning" | "danger";

interface Announcement {
  id: string;
  type?: BannerType;
  message: string;
  linkUrl?: string;
  linkLabel?: string;
  enabled: boolean;
}

// Tinted backgrounds + a leading icon per severity. Colours are muted in light
// mode and set against a translucent fill in dark mode so the strip reads as a
// calm status bar, not a billboard.
const STYLES: Record<BannerType, { wrap: string; icon: string; Icon: PhosphorIcon }> = {
  info:    { wrap: "border-blue-200/70 bg-blue-50 text-blue-950 dark:border-blue-400/15 dark:bg-blue-400/[0.08] dark:text-blue-100",             icon: "text-blue-500 dark:text-blue-400",       Icon: InfoIcon },
  success: { wrap: "border-emerald-200/70 bg-emerald-50 text-emerald-950 dark:border-emerald-400/15 dark:bg-emerald-400/[0.08] dark:text-emerald-100", icon: "text-emerald-500 dark:text-emerald-400", Icon: CheckCircleIcon },
  warning: { wrap: "border-amber-200/70 bg-amber-50 text-amber-950 dark:border-amber-400/15 dark:bg-amber-400/[0.08] dark:text-amber-100",       icon: "text-amber-500 dark:text-amber-400",     Icon: WarningIcon },
  danger:  { wrap: "border-red-200/70 bg-red-50 text-red-950 dark:border-red-400/15 dark:bg-red-400/[0.08] dark:text-red-100",                   icon: "text-red-500 dark:text-red-400",         Icon: WarningOctagonIcon },
};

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
  const s = STYLES[a.type ?? "info"] ?? STYLES.info;
  const Icon = s.Icon;

  return (
    <div className={`flex items-center gap-2.5 border-b px-4 py-2.5 text-[13px] font-medium sm:px-6 ${s.wrap}`}>
      <Icon weight="fill" className={`h-[18px] w-[18px] shrink-0 ${s.icon}`} />
      <span className="min-w-0 flex-1 truncate">{a.message}</span>
      {a.linkUrl && (
        <a
          href={a.linkUrl}
          target={external ? "_blank" : undefined}
          rel={external ? "noopener noreferrer" : undefined}
          className="inline-flex shrink-0 items-center gap-1 font-semibold underline underline-offset-2 transition-opacity hover:opacity-80"
        >
          {a.linkLabel || "Open"}
          <ArrowUpRightIcon className="h-3.5 w-3.5" />
        </a>
      )}
      <button
        type="button"
        onClick={dismiss}
        aria-label="Dismiss announcement"
        className="shrink-0 rounded p-1 opacity-60 transition-opacity hover:opacity-100"
      >
        <XIcon className="h-4 w-4" />
      </button>
    </div>
  );
}
