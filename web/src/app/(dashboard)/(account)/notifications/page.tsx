"use client";

// Notifications — where Deployzy reaches you. Email (per-category switches;
// security and billing mail is always sent) and Telegram (linked through the
// bot, with per-alert switches). While a link code is open the page checks the
// connection itself.

import { useCallback, useState, type ReactNode } from "react";
import { ArrowsClockwiseIcon, ArrowUpRightIcon, BellSimpleIcon, CheckIcon, CircleNotchIcon, CopyIcon, EnvelopeIcon, LinkBreakIcon, PaperPlaneTiltIcon } from "@phosphor-icons/react";
import { cn } from "@/lib/utils";
import { useSession } from "@/lib/use-me";
import { useApi } from "@/lib/swr";
import { PageHeader } from "@/components/dashboard/kit";
import { SettingRow, SettingsSection, Switch } from "@/components/dashboard/settings-kit";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";
const TG = "#229ED9";

interface TelegramStatus {
  connected: boolean;
  username?: string;
  first_name?: string;
  notify_tunnel_connect?: boolean;
  notify_tunnel_disconnect?: boolean;
  notify_error_spike?: boolean;
  notify_traffic_summary?: boolean;
  notify_new_signup?: boolean;
}
type PrefKey = Exclude<keyof TelegramStatus, "connected" | "username" | "first_name">;

interface LinkData { code: string; bot_url: string; bot_name: string }

type EmailPrefs = Record<"deploy_failed" | "repo_alerts" | "product_updates", boolean>;
const EMAIL_PREFS: { key: keyof EmailPrefs; label: string; desc: string }[] = [
  { key: "deploy_failed", label: "Failed deploys and crashes", desc: "When a new version doesn’t go live, or a running app stops." },
  { key: "repo_alerts", label: "New GitHub repositories", desc: "A one-click deploy link when you create a repo. At most one a day." },
  { key: "product_updates", label: "Product updates", desc: "Occasional news about new features. No more than a few a month." },
];

const headers = () => ({
  Authorization: `Bearer ${typeof window !== "undefined" ? localStorage.getItem("sm_token") : ""}`,
  "Content-Type": "application/json",
});

const PREFS: { key: PrefKey; label: string; desc: string; adminOnly?: boolean }[] = [
  { key: "notify_tunnel_connect", label: "Tunnel connected", desc: "A tunnel comes online." },
  { key: "notify_tunnel_disconnect", label: "Tunnel disconnected", desc: "A tunnel goes offline." },
  { key: "notify_error_spike", label: "Error spikes", desc: "The error rate jumps above normal." },
  { key: "notify_traffic_summary", label: "Traffic summary", desc: "An hourly digest of requests." },
  { key: "notify_new_signup", label: "New signups", desc: "Someone creates an account.", adminOnly: true },
];

const COMMANDS = [
  { cmd: "/tunnels", desc: "List your active tunnels" },
  { cmd: "/stats", desc: "Quick traffic numbers" },
  { cmd: "/help", desc: "Every command" },
];

function ChannelIcon({ children, color }: { children: ReactNode; color?: string }) {
  return (
    <span
      className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border"
      style={color ? { color, borderColor: `${color}33`, background: `${color}14` } : undefined}
    >
      {children}
    </span>
  );
}

export default function NotificationsPage() {
  const { me, isAdmin } = useSession();
  const [linkData, setLinkData] = useState<LinkData | null>(null);
  // Cached read; while a link code is out it re-checks every 4s so the page
  // flips to "connected" on its own after the user taps Start in Telegram.
  // Email categories (cached; optimistic toggle, reverted if the save fails).
  const { data: emailPrefs, mutate: mutateEmailPrefs } = useApi<EmailPrefs>("/api/v1/users/me/email-prefs");
  async function updateEmailPref(key: keyof EmailPrefs, value: boolean) {
    const before = emailPrefs;
    if (before) mutateEmailPrefs({ ...before, [key]: value }, { revalidate: false });
    try {
      const res = await fetch(`${API}/api/v1/users/me/email-prefs`, { method: "PUT", headers: headers(), body: JSON.stringify({ [key]: value }) });
      if (!res.ok) throw new Error();
      mutateEmailPrefs(await res.json(), { revalidate: false });
    } catch {
      if (before) mutateEmailPrefs(before, { revalidate: false });
    }
  }

  const { data: statusData, error: statusErr, mutate: mutateStatus } = useApi<TelegramStatus>("/api/v1/telegram/status", {
    refreshInterval: (latest) => (linkData && !latest?.connected ? 4000 : 0),
  });
  const status = statusData ?? null;
  const loading = statusData === undefined && !statusErr;
  const setStatus = (next: TelegramStatus | null | ((p: TelegramStatus | null) => TelegramStatus | null)) => {
    const v = typeof next === "function" ? next(status) : next;
    if (v) mutateStatus(v, { revalidate: false });
  };
  const [linking, setLinking] = useState(false);
  const [checking, setChecking] = useState(false);
  const [confirmUnlink, setConfirmUnlink] = useState(false);
  const [copied, setCopied] = useState(false);
  const [err, setErr] = useState("");

  const loadStatus = useCallback(async () => { await mutateStatus(); }, [mutateStatus]);

  async function generateLink() {
    setLinking(true); setErr("");
    try {
      const res = await fetch(`${API}/api/v1/telegram/link`, { method: "POST", headers: headers() });
      if (res.ok) setLinkData(await res.json());
      else setErr((await res.json().catch(() => ({}))).error || "Couldn't start linking");
    } catch { setErr("Network error"); }
    setLinking(false);
  }

  async function checkNow() {
    setChecking(true);
    await loadStatus();
    setChecking(false);
  }

  async function updatePref(key: PrefKey, value: boolean) {
    const before = status;
    setStatus((prev) => (prev ? { ...prev, [key]: value } : prev));
    try {
      const res = await fetch(`${API}/api/v1/telegram/preferences`, {
        method: "PUT", headers: headers(),
        body: JSON.stringify({ [key.replace("notify_", "")]: value }),
      });
      if (!res.ok) setStatus(before);
    } catch { setStatus(before); }
  }

  async function disconnect() {
    try {
      await fetch(`${API}/api/v1/telegram`, { method: "DELETE", headers: headers() });
      setStatus({ connected: false });
      setLinkData(null);
      setConfirmUnlink(false);
    } catch {}
  }

  const connected = !!status?.connected;
  const prefs = PREFS.filter((p) => !p.adminOnly || isAdmin);
  const onCount = prefs.filter((p) => status?.[p.key]).length;

  return (
    <div>
      <PageHeader
        level={2}
        title="Notifications"
        description="Where Deployzy tells you about failed deploys, crashes and your tunnels."
      />

      <div className="mt-6 grid gap-4 sm:gap-5 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="min-w-0 space-y-4 sm:space-y-5">
          {/* Channels */}
          <SettingsSection icon={BellSimpleIcon} title="Channels" description="Each channel gets the alerts it supports.">
            <div className="divide-y divide-[var(--dz-hairline)]">
              {/* Email */}
              <div className="flex items-center gap-3 pb-4">
                <ChannelIcon><EnvelopeIcon className="h-4 w-4 text-foreground/70" /></ChannelIcon>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <p className="text-[14px] font-medium">Email</p>
                    <span className="inline-flex h-[22px] shrink-0 items-center gap-1.5 rounded-full border border-emerald-500/30 bg-emerald-500/10 px-2 text-[12px] font-medium text-emerald-700 dark:text-emerald-400">
                      <CheckIcon className="h-3 w-3" /> Connected
                    </span>
                  </div>
                  <p className="mt-0.5 text-[13px] leading-snug text-muted-foreground [overflow-wrap:anywhere]">
                    Emails go to {me?.email ? <span className="text-foreground">{me.email}</span> : "your account email"}. Choose which below.
                  </p>
                </div>
              </div>

              {/* Telegram */}
              <div className="pt-4">
                <div className="flex items-center gap-3">
                  <ChannelIcon color={TG}><PaperPlaneTiltIcon className="h-4 w-4" /></ChannelIcon>
                  <div className="min-w-0 flex-1">
                    <p className="text-[14px] font-medium">Telegram</p>
                    <p className="mt-0.5 text-[13px] leading-snug text-muted-foreground">
                      {loading ? "Checking…" : connected
                        ? <>Linked to <span className="text-foreground">{status?.first_name || "your account"}</span>{status?.username && <> · @{status.username}</>}</>
                        : "Tunnel alerts and quick stats in a chat."}
                    </p>
                  </div>
                  {!loading && (connected ? (
                    !confirmUnlink && (
                      <button type="button" onClick={() => setConfirmUnlink(true)} className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-full px-3 text-[13px] font-medium text-muted-foreground transition-colors hover:bg-red-500/10 hover:text-red-600 dark:hover:text-red-400">
                        <LinkBreakIcon className="h-4 w-4" /><span className="hidden sm:inline">Disconnect</span>
                      </button>
                    )
                  ) : !linkData && (
                    <button type="button" onClick={generateLink} disabled={linking} className="pill pill-sm shrink-0 text-white disabled:opacity-60" style={{ background: TG }}>
                      {linking ? <CircleNotchIcon className="h-4 w-4 animate-spin" /> : <PaperPlaneTiltIcon className="h-4 w-4" />} Connect
                    </button>
                  ))}
                </div>

                {confirmUnlink && connected && (
                  <div className="mt-3 flex flex-col gap-2 rounded-2xl bg-red-500/[0.06] p-3 sm:flex-row sm:items-center">
                    <p className="text-[13px] sm:mr-auto">Stop sending alerts to Telegram? You can link it again any time.</p>
                    <div className="flex gap-2">
                      <button type="button" onClick={() => setConfirmUnlink(false)} className="pill pill-line pill-sm flex-1 sm:flex-none">Cancel</button>
                      <button type="button" onClick={disconnect} className="pill pill-sm flex-1 bg-red-600 text-white hover:bg-red-700 sm:flex-none">Disconnect</button>
                    </div>
                  </div>
                )}

                {err && <p className="mt-3 text-[13px] text-red-600 dark:text-red-400">{err}</p>}

                {/* Linking steps */}
                {linkData && !connected && (
                  <ol className="mt-4 space-y-3 rounded-2xl border p-4" style={{ borderColor: `${TG}33`, background: `${TG}0a` }}>
                    <li className="flex gap-3">
                      <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[12px] font-semibold text-white" style={{ background: TG }}>1</span>
                      <div className="min-w-0 flex-1">
                        <p className="text-[14px] font-medium">Open the bot</p>
                        <a href={linkData.bot_url} target="_blank" rel="noopener" className="pill pill-sm mt-2 text-white" style={{ background: TG }}>
                          <PaperPlaneTiltIcon className="h-4 w-4" /> Open @{linkData.bot_name} <ArrowUpRightIcon className="h-3.5 w-3.5" />
                        </a>
                      </div>
                    </li>
                    <li className="flex gap-3">
                      <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[12px] font-semibold text-white" style={{ background: TG }}>2</span>
                      <div className="min-w-0 flex-1">
                        <p className="text-[14px] font-medium">Tap Start</p>
                        <p className="mt-0.5 text-[13px] text-muted-foreground">Or send this message to the bot yourself:</p>
                        <div className="mt-2 flex items-center gap-2 rounded-xl border border-[var(--dz-hairline)] bg-background py-1.5 pl-3 pr-1.5">
                          <code className="min-w-0 flex-1 truncate font-mono text-[13px]">/start {linkData.code}</code>
                          <button
                            type="button"
                            aria-label="Copy start message"
                            onClick={() => { navigator.clipboard?.writeText(`/start ${linkData.code}`).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1500); }).catch(() => {}); }}
                            className="flex h-7 w-7 items-center justify-center rounded-lg text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
                          >
                            {copied ? <CheckIcon className="h-3.5 w-3.5 text-brand" /> : <CopyIcon className="h-3.5 w-3.5" />}
                          </button>
                        </div>
                      </div>
                    </li>
                    <li className="flex gap-3">
                      <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full border border-[var(--dz-hairline)] bg-background">
                        <CircleNotchIcon className="h-3.5 w-3.5 animate-spin text-muted-foreground" />
                      </span>
                      <div className="min-w-0 flex-1">
                        <p className="text-[14px] font-medium">Waiting for Telegram</p>
                        <p className="mt-0.5 text-[13px] text-muted-foreground">This page updates by itself. The code expires in 10 minutes.</p>
                        <button type="button" onClick={checkNow} disabled={checking} className="mt-2 inline-flex items-center gap-1.5 text-[13px] font-medium text-muted-foreground transition-colors hover:text-foreground disabled:opacity-50">
                          <ArrowsClockwiseIcon className={cn("h-3.5 w-3.5", checking && "animate-spin")} /> Check now
                        </button>
                      </div>
                    </li>
                  </ol>
                )}
              </div>
            </div>
          </SettingsSection>

          {/* Email categories */}
          <SettingsSection
            icon={EnvelopeIcon}
            title="Email"
            description="Security, billing and sign-in emails are always sent."
          >
            <div className="divide-y divide-[var(--dz-hairline)]">
              {EMAIL_PREFS.map((p) => (
                <SettingRow
                  key={p.key}
                  title={p.label}
                  description={p.desc}
                  control={<Switch checked={emailPrefs ? emailPrefs[p.key] !== false : false} disabled={!emailPrefs} onChange={(v) => updateEmailPref(p.key, v)} label={p.label} />}
                />
              ))}
            </div>
          </SettingsSection>

          {/* Telegram alerts */}
          <SettingsSection
            icon={PaperPlaneTiltIcon}
            title="Telegram alerts"
            description={connected ? `${onCount} of ${prefs.length} on.` : "Connect Telegram above to choose alerts."}
          >
            <div className={cn("divide-y divide-[var(--dz-hairline)]", !connected && "opacity-55")}>
              {prefs.map((p) => (
                <SettingRow
                  key={p.key}
                  title={p.label}
                  description={p.desc}
                  control={<Switch checked={!!status?.[p.key]} disabled={!connected} onChange={(v) => updatePref(p.key, v)} label={p.label} />}
                />
              ))}
            </div>
          </SettingsSection>
        </div>

        {/* Bot commands */}
        <aside className="min-w-0 lg:sticky lg:top-6 lg:self-start">
          <section className="surface overflow-hidden rounded-[16px]">
            <div className="flex items-center gap-2.5 border-b border-[var(--dz-hairline)] px-4 py-3">
              <PaperPlaneTiltIcon className="dz-ico h-4 w-4 text-muted-foreground" />
              <p className="text-[13px] font-medium">Bot commands</p>
            </div>
            <ul className="space-y-1 p-2.5">
              {COMMANDS.map((c) => (
                <li key={c.cmd} className="flex items-baseline gap-3 rounded-[10px] px-2.5 py-1.5">
                  <code className="w-[4.5rem] shrink-0 font-mono text-[12px] font-medium text-foreground/85">{c.cmd}</code>
                  <span className="text-[12.5px] text-muted-foreground">{c.desc}</span>
                </li>
              ))}
            </ul>
            <p className="border-t border-[var(--dz-hairline)] px-4 py-3 text-[12px] text-muted-foreground">Send them to the bot once Telegram is linked.</p>
          </section>
        </aside>
      </div>
    </div>
  );
}
