"use client";

// Admin editor for the site-wide announcement banner. Reads the current banner,
// lets an admin edit the message / link / enabled flag, and saves it. Saving
// mints a new id server-side so the banner re-appears for everyone (even people
// who dismissed the previous one).

import { useEffect, useState } from "react";
import { Megaphone, Loader2, Check, ArrowUpRight, X } from "lucide-react";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";
const authHeaders = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

interface Announcement {
  id?: string;
  message: string;
  linkUrl?: string;
  linkLabel?: string;
  enabled: boolean;
}

const inputCls =
  "w-full rounded-lg border border-border bg-background px-3 py-2 text-sm outline-none transition-colors focus:border-foreground/30";

export function AnnouncementAdmin() {
  const [a, setA] = useState<Announcement>({ message: "", linkUrl: "", linkLabel: "", enabled: false });
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    fetch(`${API}/api/v1/admin/announcement`, { headers: authHeaders() })
      .then((r) => (r.ok ? r.json() : null))
      .then((d: Announcement | null) => {
        if (d) setA({ message: d.message || "", linkUrl: d.linkUrl || "", linkLabel: d.linkLabel || "", enabled: !!d.enabled });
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
          <div className="flex items-center gap-3 rounded-lg bg-neutral-900 px-4 py-2 text-[13px] text-neutral-100">
            <span className="min-w-0 flex-1 truncate">{a.message}</span>
            {a.linkUrl && (
              <span className="inline-flex shrink-0 items-center gap-1 font-medium underline underline-offset-2">
                {a.linkLabel || "Open"}
                <ArrowUpRight className="h-3.5 w-3.5" />
              </span>
            )}
            <X className="h-4 w-4 shrink-0 text-neutral-400" />
          </div>
        </div>
      )}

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
