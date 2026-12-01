"use client";

// Admin editor for the site-wide announcement banner. Reads the current banner,
// lets an admin edit the severity / message / link / enabled flag, and saves it.
// Saving mints a new id server-side so the banner re-appears for everyone (even
// people who dismissed the previous one).

import { useEffect, useState } from "react";
import {
  Megaphone, Loader2, Check, ArrowUpRight, X,
  Info, CheckCircle2, AlertTriangle, AlertOctagon, type LucideIcon,
} from "lucide-react";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";
const authHeaders = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

type BannerType = "info" | "success" | "warning" | "danger";

interface Announcement {
  id?: string;
  type: BannerType;
  message: string;
  linkUrl?: string;
  linkLabel?: string;
  enabled: boolean;
}

// Mirror of the live banner's severity styling (announcement-banner.tsx), so the
// preview looks exactly like what users will see.
const STYLES: Record<BannerType, { label: string; wrap: string; icon: string; Icon: LucideIcon; chip: string }> = {
  info:    { label: "Info",    wrap: "border-blue-200/70 bg-blue-50 text-blue-950 dark:border-blue-400/15 dark:bg-blue-400/[0.08] dark:text-blue-100",             icon: "text-blue-500 dark:text-blue-400",       Icon: Info,          chip: "data-[on=true]:border-blue-400 data-[on=true]:bg-blue-50 data-[on=true]:text-blue-700 dark:data-[on=true]:bg-blue-400/10 dark:data-[on=true]:text-blue-300" },
  success: { label: "Success", wrap: "border-emerald-200/70 bg-emerald-50 text-emerald-950 dark:border-emerald-400/15 dark:bg-emerald-400/[0.08] dark:text-emerald-100", icon: "text-emerald-500 dark:text-emerald-400", Icon: CheckCircle2,  chip: "data-[on=true]:border-emerald-400 data-[on=true]:bg-emerald-50 data-[on=true]:text-emerald-700 dark:data-[on=true]:bg-emerald-400/10 dark:data-[on=true]:text-emerald-300" },
  warning: { label: "Warning", wrap: "border-amber-200/70 bg-amber-50 text-amber-950 dark:border-amber-400/15 dark:bg-amber-400/[0.08] dark:text-amber-100",       icon: "text-amber-500 dark:text-amber-400",     Icon: AlertTriangle, chip: "data-[on=true]:border-amber-400 data-[on=true]:bg-amber-50 data-[on=true]:text-amber-700 dark:data-[on=true]:bg-amber-400/10 dark:data-[on=true]:text-amber-300" },
  danger:  { label: "Danger",  wrap: "border-red-200/70 bg-red-50 text-red-950 dark:border-red-400/15 dark:bg-red-400/[0.08] dark:text-red-100",                   icon: "text-red-500 dark:text-red-400",         Icon: AlertOctagon,  chip: "data-[on=true]:border-red-400 data-[on=true]:bg-red-50 data-[on=true]:text-red-700 dark:data-[on=true]:bg-red-400/10 dark:data-[on=true]:text-red-300" },
};
const TYPES: BannerType[] = ["info", "success", "warning", "danger"];

const inputCls =
  "w-full rounded-lg border border-border bg-background px-3 py-2 text-sm outline-none transition-colors focus:border-foreground/30";

export function AnnouncementAdmin() {
  const [a, setA] = useState<Announcement>({ type: "info", message: "", linkUrl: "", linkLabel: "", enabled: false });
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    fetch(`${API}/api/v1/admin/announcement`, { headers: authHeaders() })
      .then((r) => (r.ok ? r.json() : null))
      .then((d: Announcement | null) => {
        if (d) setA({
          type: (TYPES.includes(d.type) ? d.type : "info") as BannerType,
          message: d.message || "", linkUrl: d.linkUrl || "", linkLabel: d.linkLabel || "", enabled: !!d.enabled,
        });
      })
      .catch(() => {})
      .finally(() => setLoading(false));
  }, []);

  const save = async () => {
    setSaving(true);
    setSaved(false);
    try {
      const r = await fetch(`${API}/api/v1/admin/announcement`, {
        method: "PUT",
        headers: authHeaders(),
        body: JSON.stringify(a),
      });
      if (r.ok) {
        setSaved(true);
        setTimeout(() => setSaved(false), 2500);
      }
    } finally {
      setSaving(false);
    }
  };

  if (loading) {
    return (
      <div className="flex items-center gap-2 text-sm text-muted-foreground">
        <Loader2 className="h-4 w-4 animate-spin" /> Loading…
      </div>
    );
  }

  const s = STYLES[a.type];
  const PreviewIcon = s.Icon;

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h3 className="mb-1 flex items-center gap-2 text-sm font-semibold">
          <Megaphone className="h-4 w-4" /> Announcement Banner
        </h3>
        <p className="text-xs text-muted-foreground">
          A full-width bar shown across the dashboard. Saving re-shows it to everyone — even people who dismissed the previous one.
        </p>
      </div>

      {a.message.trim() && (
        <div>
          <div className="mb-1.5 text-[11px] uppercase tracking-wide text-muted-foreground">
            Preview {a.enabled ? "" : "— disabled, not shown to users"}
          </div>
          <div className={`flex items-center gap-2.5 rounded-lg border px-4 py-2.5 text-[13px] font-medium ${s.wrap}`}>
            <PreviewIcon className={`h-[18px] w-[18px] shrink-0 ${s.icon}`} />
            <span className="min-w-0 flex-1 truncate">{a.message}</span>
            {a.linkUrl && (
              <span className="inline-flex shrink-0 items-center gap-1 font-semibold underline underline-offset-2">
                {a.linkLabel || "Open"}
                <ArrowUpRight className="h-3.5 w-3.5" />
              </span>
            )}
            <X className="h-4 w-4 shrink-0 opacity-60" />
          </div>
        </div>
      )}

      <div className="space-y-1.5">
        <label className="text-xs font-medium text-muted-foreground">Severity</label>
        <div className="flex flex-wrap gap-2">
          {TYPES.map((t) => {
            const st = STYLES[t];
            const TIcon = st.Icon;
            return (
              <button
                key={t}
                type="button"
                data-on={a.type === t}
                onClick={() => setA({ ...a, type: t })}
                className={`inline-flex items-center gap-1.5 rounded-lg border border-border bg-background px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground transition-colors hover:text-foreground ${st.chip}`}
              >
                <TIcon className="h-4 w-4" />
                {st.label}
              </button>
            );
          })}
        </div>
      </div>

      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={a.enabled}
          onChange={(e) => setA({ ...a, enabled: e.target.checked })}
          className="h-4 w-4 rounded border-border"
        />
        Show this banner to users
      </label>

      <div className="space-y-1">
        <label className="text-xs font-medium text-muted-foreground">Message</label>
        <textarea
          value={a.message}
          onChange={(e) => setA({ ...a, message: e.target.value })}
          rows={2}
          placeholder="Black Friday: 15% off your first year. Use code DEPLOY15 at checkout. Ends 1 December."
          className={inputCls}
        />
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-[1fr_180px]">
        <div className="space-y-1">
          <label className="text-xs font-medium text-muted-foreground">Link URL (optional)</label>
          <input
            value={a.linkUrl}
            onChange={(e) => setA({ ...a, linkUrl: e.target.value })}
            placeholder="/settings/billing or https://…"
            className={inputCls}
          />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium text-muted-foreground">Link label</label>
          <input
            value={a.linkLabel}
            onChange={(e) => setA({ ...a, linkLabel: e.target.value })}
            placeholder="Open"
            className={inputCls}
          />
        </div>
      </div>

      <button
        type="button"
        onClick={save}
        disabled={saving}
        className="inline-flex items-center gap-2 rounded-lg bg-foreground px-4 py-2 text-sm font-medium text-background transition-opacity disabled:opacity-60"
      >
        {saving ? <Loader2 className="h-4 w-4 animate-spin" /> : saved ? <Check className="h-4 w-4" /> : null}
        {saved ? "Saved" : "Save announcement"}
      </button>
    </div>
  );
}
