"use client";

import { useEffect, useRef, useState } from "react";
import Image from "next/image";
import { ArrowUpIcon, BookOpenTextIcon, BugIcon, CaretDownIcon, CheckIcon, CircleNotchIcon, DatabaseIcon, KeyIcon, PlusIcon, RocketLaunchIcon, SparkleIcon, WrenchIcon, type Icon as PhosphorIcon } from "@phosphor-icons/react";
import { type IconTone } from "@/components/dashboard/kit";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";

type LiveStep = { tool: string; done: boolean };
type BuildLog = { line: string; level: string };
type Msg = {
  role: "user" | "assistant";
  text: string;
  steps?: LiveStep[];
  buildLogs?: BuildLog[];
  buildStatus?: { ok: boolean; url?: string; error?: string } | null;
  streaming?: boolean;
};

const toneText: Record<string, string> = {
  brand: "text-emerald-500",
  rose: "text-rose-500",
  sky: "text-sky-500",
  violet: "text-violet-500",
  amber: "text-amber-500",
};

const suggestions: { icon: PhosphorIcon; tone: IconTone; title: string; text: string }[] = [
  { icon: RocketLaunchIcon, tone: "brand", title: "Build & deploy an app", text: "Build me a TypeScript API with a /health and a /joke endpoint, then deploy it" },
  { icon: BugIcon, tone: "rose", title: "Diagnose a failure", text: "Which of my projects are failing, and why?" },
  { icon: DatabaseIcon, tone: "sky", title: "Manage infrastructure", text: "List my databases and which projects use them" },
  { icon: BookOpenTextIcon, tone: "violet", title: "Ask the docs", text: "How do I expose my localhost to the internet with Deployzy?" },
];

// Turn a tool name into a friendly label.
const toolLabel: Record<string, string> = {
  list_projects: "Listed your projects",
  get_deploy_logs: "Read deploy logs",
  account_status: "Checked account status",
  redeploy_project: "Redeployed a project",
  build_project: "Built & deployed a project",
  edit_project: "Edited a project",
  get_env: "Checked environment variables",
  set_env: "Set an environment variable",
  attach_database: "Attached a database",
  stop_project: "Stopped a project",
  list_databases: "Listed your databases",
  search_docs: "Searched the docs",
  deploy_github: "Deployed from GitHub",
  list_templates: "Browsed templates",
  deploy_template: "Deployed a template",
};

// Minimal, safe markdown → HTML (bold, code, links, line breaks).
function renderMd(text: string): string {
  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  let h = esc(text);
  h = h.replace(/`([^`]+)`/g, '<code class="px-1 py-0.5 rounded bg-muted text-[0.85em] font-mono">$1</code>');
  h = h.replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
  h = h.replace(/(https?:\/\/[^\s<]+)/g, '<a href="$1" target="_blank" rel="noopener" class="text-emerald-500 hover:underline">$1</a>');
  h = h.replace(/^### (.*)$/gm, '<div class="font-semibold mt-2">$1</div>');
  h = h.replace(/^## (.*)$/gm, '<div class="font-semibold text-base mt-2">$1</div>');
  h = h.replace(/\n/g, "<br/>");
  return h;
}

export default function AgentPage() {
  const [chat, setChat] = useState<Msg[]>([]);
  const [input, setInput] = useState("");
  const [busy, setBusy] = useState(false);
  const [name, setName] = useState("");
  const [byok, setByok] = useState<{ provider: string; label: string } | null>(null);
  // Engine picker: platform default + any saved BYOK keys.
  const [engines, setEngines] = useState<{ id: string; label: string; byok: boolean }[]>([{ id: "deployzy", label: "Deployzy (included)", byok: false }]);
  const [engine, setEngine] = useState("deployzy");
  const [engineOpen, setEngineOpen] = useState(false);
  // Model picker: selectable models per provider + current choice. The included
  // Deployzy engine runs a single platform model (shown, not switchable).
  const [providerModels, setProviderModels] = useState<Record<string, { id: string; label: string }[]>>({});
  const [providerDefault, setProviderDefault] = useState<Record<string, string>>({});
  const [model, setModel] = useState("");
  const [modelOpen, setModelOpen] = useState(false);
  const scrollRef = useRef<HTMLDivElement>(null);

  // Pick the saved model for a provider if still valid, else the provider default.
  const modelFor = (prov: string, pm: Record<string, { id: string }[]>, pd: Record<string, string>) => {
    let saved = "";
    try { saved = localStorage.getItem("sm_agent_model_" + prov) || ""; } catch {}
    return (pm[prov] || []).some((m) => m.id === saved) ? saved : (pd[prov] || "");
  };
  function selectEngine(id: string) {
    setEngine(id); setEngineOpen(false); setModelOpen(false);
    setModel(id === "deployzy" ? "" : modelFor(id, providerModels, providerDefault));
  }
  function selectModel(id: string) {
    setModel(id); setModelOpen(false);
    try { localStorage.setItem("sm_agent_model_" + engine, id); } catch {}
  }
  // Friendly label for any model id, looked up across every provider's catalog.
  const prettyModel = (id: string) => {
    if (!id) return "Default model";
    for (const list of Object.values(providerModels)) {
      const hit = list.find((m) => m.id === id);
      if (hit) return hit.label;
    }
    return id;
  };
  // The included engine is white-labeled as "Deployzy AI" — never expose the
  // underlying provider/model. BYOK engines show the user's chosen model.
  const activeModelLabel = engine === "deployzy" ? "Deployzy AI" : prettyModel(model);
  const hour = new Date().getHours();
  const greeting = hour < 5 ? "Working late" : hour < 12 ? "Good morning" : hour < 18 ? "Good afternoon" : "Good evening";
  const firstName = name ? name.split(" ")[0] : "";

  const headers = () => ({
    Authorization: `Bearer ${localStorage.getItem("sm_token")}`,
    "Content-Type": "application/json",
  });

  useEffect(() => {
    fetch(`${API}/api/v1/users/me`, { headers: headers() })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => { if (d?.email) setName((d.name || d.email.split("@")[0])); })
      .catch(() => {});
    // BYOK: load saved keys → build the engine picker (Deployzy + each key).
    fetch(`${API}/api/v1/ai/keys`, { headers: headers() })
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        const provs: { id: string; label: string; models?: { id: string; label: string }[]; default_model?: string }[] = d?.providers || [];
        const keys: { provider: string }[] = d?.keys || [];
        const labelOf = (id: string) => provs.find((p) => p.id === id)?.label || id;
        const pm: Record<string, { id: string; label: string }[]> = {};
        const pd: Record<string, string> = {};
        for (const p of provs) { pm[p.id] = p.models || []; pd[p.id] = p.default_model || ""; }
        setProviderModels(pm); setProviderDefault(pd);
        const list = [{ id: "deployzy", label: "Deployzy (included)", byok: false }];
        for (const k of keys) list.push({ id: k.provider, label: labelOf(k.provider), byok: true });
        setEngines(list);
        if (keys.length) {
          const first = keys[0].provider;
          setByok({ provider: first, label: labelOf(first) });
          setEngine(first); // default to their key when they have one
          setModel(modelFor(first, pm, pd));
        }
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    const el = scrollRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [chat, busy]);

  // Mutate the last (assistant) message in place as SSE events arrive.
  const patchLast = (fn: (m: Msg) => Msg) =>
    setChat((c) => {
      const copy = [...c];
      copy[copy.length - 1] = fn(copy[copy.length - 1]);
      return copy;
    });

  async function send(text: string) {
    const q = text.trim();
    if (!q || busy) return;
    const history = [...chat, { role: "user" as const, text: q }];
    // append the user msg + an empty streaming assistant msg
    setChat([...history, { role: "assistant", text: "", steps: [], buildLogs: [], streaming: true }]);
    setInput("");
    setBusy(true);
    try {
      const res = await fetch(`${API}/api/v1/ai/agent/stream`, {
        method: "POST", headers: headers(),
        body: JSON.stringify({ messages: history.map((m) => ({ role: m.role, content: m.text })), engine, model: engine === "deployzy" ? "" : model }),
      });
      if (!res.ok || !res.body) {
        patchLast((m) => ({ ...m, text: "⚠️ The agent is unavailable right now. Please try again.", streaming: false }));
        setBusy(false); return;
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buf = "";
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buf += decoder.decode(value, { stream: true });
        const events = buf.split("\n\n");
        buf = events.pop() || "";
        for (const ev of events) {
          const evLine = ev.split("\n").find((l) => l.startsWith("event:"));
          const dataLine = ev.split("\n").find((l) => l.startsWith("data:"));
          if (!evLine || !dataLine) continue;
          const type = evLine.slice(6).trim();
          let data: any = {};
          try { data = JSON.parse(dataLine.slice(5).trim()); } catch {}
          if (type === "step") {
            patchLast((m) => ({ ...m, steps: [...(m.steps || []), { tool: data.tool, done: false }] }));
          } else if (type === "step_done") {
            patchLast((m) => ({ ...m, steps: (m.steps || []).map((s) => s.tool === data.tool && !s.done ? { ...s, done: true } : s) }));
          } else if (type === "token" || type === "note") {
            // token = streamed reply; note = agent narrating its build/fix in its own voice
            patchLast((m) => ({ ...m, text: m.text + (data.text || "") }));
          } else if (type === "build_log") {
            patchLast((m) => ({ ...m, buildLogs: [...(m.buildLogs || []), { line: data.line, level: data.level }] }));
          } else if (type === "build_status") {
            patchLast((m) => ({ ...m, buildStatus: { ok: !!data.ok, url: data.url, error: data.error } }));
          } else if (type === "done") {
            patchLast((m) => ({ ...m, streaming: false }));
          }
        }
      }
      patchLast((m) => ({ ...m, streaming: false }));
    } catch {
      patchLast((m) => ({ ...m, text: (chat.length ? "" : "") + "⚠️ Connection interrupted — please try again.", streaming: false }));
    }
    setBusy(false);
  }

  const empty = chat.length === 0;

  const composer = (
    <div className="w-full">
      {/* Composer: a tall, roomy card — prompt sits at the top, a control row
          runs along the bottom (Claude-style layout, Deployzy identity). */}
      <div className="rounded-[22px] border border-[var(--dz-hairline)] bg-card px-2.5 pb-2.5 pt-3 shadow-[0_12px_40px_-24px_rgb(0_0_0/0.35)] transition-[border-color,box-shadow] focus-within:border-brand/50 focus-within:ring-4 focus-within:ring-brand/10">
        <textarea
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); send(input); } }}
          rows={2}
          disabled={busy}
          placeholder="How can I help you build or ship today?"
          className="w-full bg-transparent px-2.5 pt-1 pb-2 text-[14.5px] leading-relaxed resize-none focus:outline-none max-h-56 min-h-[2.5rem] placeholder:text-muted-foreground/60"
        />
        <div className="flex items-center justify-between px-1">
          <div className="flex min-w-0 items-center gap-2">
            <span className="hidden items-center gap-1.5 whitespace-nowrap rounded-full border border-[var(--dz-hairline)] py-1 pl-1.5 pr-2.5 text-[12.5px] font-medium text-muted-foreground sm:inline-flex">
              <Image src="/logo-mark.png" alt="" width={15} height={15} className="rounded-sm" /> Deployzy Agent
            </span>

            {/* Engine picker: Deployzy default + any saved BYOK keys, and a link to add one */}
            <div className="relative">
              <button type="button" onClick={() => setEngineOpen((v) => !v)}
                className="inline-flex items-center gap-1 whitespace-nowrap rounded-full border border-[var(--dz-hairline)] py-1 pl-2.5 pr-2 text-[12.5px] font-medium transition-colors hover:border-foreground/25">
                {engine === "deployzy"
                  ? <span className="text-muted-foreground"><span className="hidden sm:inline">Engine: </span>Deployzy</span>
                  : <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400"><KeyIcon className="h-3 w-3" /> Your {engines.find(e => e.id === engine)?.label || "key"}</span>}
                <CaretDownIcon className="h-3 w-3 opacity-60" />
              </button>
              {engineOpen && (
                <>
                  <div className="fixed inset-0 z-10" onClick={() => setEngineOpen(false)} />
                  <div className="absolute bottom-full left-0 z-20 mb-1.5 w-60 rounded-[13px] border border-[var(--dz-hairline)] bg-card p-1 shadow-[0_18px_44px_-18px_rgb(0_0_0/0.4)]">
                    {engines.map((e) => (
                      <button key={e.id} onClick={() => selectEngine(e.id)}
                        className={`flex w-full items-center justify-between rounded-[9px] px-2.5 py-[7px] text-[13px] hover:bg-foreground/[0.06] ${engine === e.id ? "font-medium" : ""}`}>
                        <span className="flex items-center gap-1.5">
                          {e.byok ? <KeyIcon className="h-3 w-3 text-emerald-500" /> : <Image src="/logo-mark.png" alt="" width={13} height={13} className="rounded-sm" />}
                          {e.label}
                        </span>
                        {engine === e.id && <CheckIcon className="h-3.5 w-3.5" />}
                      </button>
                    ))}
                    <div className="mx-1.5 my-1 h-px bg-[var(--dz-hairline)]" />
                    <a href="/api-keys"
                      className="flex w-full items-center gap-1.5 rounded-[9px] px-2.5 py-[7px] text-[13px] text-[var(--dz-green-strong)] hover:bg-foreground/[0.06] dark:text-brand">
                      <PlusIcon className="h-3.5 w-3.5" /> Add your own API key
                    </a>
                  </div>
                </>
              )}
            </div>

            {/* Model picker — always visible. On a BYOK engine it switches models;
                on the included Deployzy engine it shows the platform model and a
                link to bring your own key to unlock Claude / GPT / Gemini etc. */}
            <div className="relative">
              <button type="button" onClick={() => setModelOpen((v) => !v)}
                className="inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border border-[var(--dz-hairline)] py-1 pl-2 pr-2 text-[12.5px] font-medium transition-colors hover:border-foreground/25">
                <SparkleIcon className="h-3.5 w-3.5 text-brand" weight="fill" />
                <span className="max-w-[9rem] truncate">{activeModelLabel}</span>
                <CaretDownIcon className="h-3 w-3 opacity-60" />
              </button>
              {modelOpen && (
                <>
                  <div className="fixed inset-0 z-10" onClick={() => setModelOpen(false)} />
                  <div className="absolute bottom-full left-0 z-20 mb-1.5 w-64 rounded-[13px] border border-[var(--dz-hairline)] bg-card p-1 shadow-[0_18px_44px_-18px_rgb(0_0_0/0.4)]">
                    {engine === "deployzy" ? (
                      <>
                        <div className="px-2.5 pb-1 pt-1.5 text-[11px] font-medium text-muted-foreground">Included with Deployzy</div>
                        <div className="flex w-full items-center justify-between rounded-[9px] px-2.5 py-[7px] text-[13px] font-medium">
                          <span className="flex items-center gap-1.5"><SparkleIcon className="h-3 w-3 text-brand" weight="fill" /> Deployzy AI</span>
                          <CheckIcon className="h-3.5 w-3.5" />
                        </div>
                        <div className="mx-1.5 my-1 h-px bg-[var(--dz-hairline)]" />
                        <a href="/api-keys"
                          className="flex w-full items-center gap-1.5 rounded-[9px] px-2.5 py-[7px] text-[13px] text-[var(--dz-green-strong)] hover:bg-foreground/[0.06] dark:text-brand">
                          <KeyIcon className="h-3.5 w-3.5" /> Add a key to pick Claude, GPT…
                        </a>
                      </>
                    ) : (
                      (providerModels[engine] || []).map((m) => (
                        <button key={m.id} onClick={() => selectModel(m.id)}
                          className={`flex w-full items-center justify-between rounded-[9px] px-2.5 py-[7px] text-[13px] hover:bg-foreground/[0.06] ${model === m.id ? "font-medium" : ""}`}>
                          <span className="flex items-center gap-1.5"><SparkleIcon className="h-3 w-3 text-brand" weight="fill" /> {m.label}</span>
                          {model === m.id && <CheckIcon className="h-3.5 w-3.5" />}
                        </button>
                      ))
                    )}
                  </div>
                </>
              )}
            </div>
          </div>
          <button onClick={() => send(input)} disabled={!input.trim() || busy}
            aria-label="Send"
            className="grid h-9 w-9 shrink-0 place-items-center rounded-full bg-foreground text-background transition-opacity disabled:opacity-20">
            {busy ? <CircleNotchIcon className="h-4 w-4 animate-spin" /> : <ArrowUpIcon weight="bold" className="h-4 w-4" />}
          </button>
        </div>
      </div>
      <p className="mt-2.5 text-center text-[11.5px] text-muted-foreground/70">
        The agent can read your projects and logs, and build, fix and deploy apps. Check important actions.
      </p>
    </div>
  );

  return (
    <div className="flex flex-col h-[calc(100vh-64px)] max-w-3xl mx-auto w-full">
      {empty ? (
        <div className="relative flex flex-1 flex-col justify-center px-5 pb-10 sm:px-8">
          {/* soft brand glow behind the hero for depth */}
          <div aria-hidden className="pointer-events-none absolute -top-8 left-2 h-52 w-52 rounded-full bg-brand/15 blur-[90px]" />
          <div className="relative">
            <div className="flex items-center gap-2.5">
              <Image src="/logo-mark.png" alt="" width={40} height={40} className="rounded-[12px] shadow-[0_8px_24px_-12px_rgb(0_0_0/0.5)]" priority />
              <span className="rounded-full bg-brand/15 px-2 py-0.5 text-[11px] font-semibold text-[var(--dz-green-strong)] dark:text-brand">Agent · Beta</span>
            </div>
            <h1 className="mt-6 text-[32px] font-semibold leading-[1.08] tracking-[-0.03em] sm:text-[40px]">
              {greeting}{firstName ? `, ${firstName}` : ""},<br />
              <span className="text-muted-foreground">what would you like to build?</span>
            </h1>

            {/* quick-start pills */}
            <div className="mt-6 flex flex-wrap gap-2">
              {suggestions.map((s) => (
                <button key={s.title} type="button" onClick={() => send(s.text)}
                  className="inline-flex items-center gap-2 rounded-full border border-[var(--dz-hairline)] bg-card py-2 pl-2.5 pr-3.5 text-[13px] font-medium transition-colors hover:border-foreground/20 hover:bg-foreground/[0.04]">
                  <s.icon className={`h-4 w-4 ${toneText[s.tone] || "text-muted-foreground"}`} weight="duotone" />
                  {s.title}
                </button>
              ))}
            </div>

            {/* composer */}
            <div className="mt-6 max-w-2xl">{composer}</div>
          </div>
        </div>
      ) : (
        <div ref={scrollRef} className="flex-1 overflow-y-auto px-4 py-6 space-y-5">
          {chat.map((m, i) => (
            <div key={i} className={m.role === "user" ? "flex justify-end" : ""}>
              {m.role === "user" ? (
                <div className="max-w-[85%] rounded-[18px] rounded-br-md bg-foreground/[0.06] px-4 py-2.5 text-sm">{m.text}</div>
              ) : (
                <div className="space-y-2">
                  {/* live tool steps */}
                  {m.steps && m.steps.length > 0 && (
                    <div className="space-y-1">
                      {m.steps.map((s, j) => (
                        <div key={j} className="flex items-center gap-2 text-xs text-muted-foreground">
                          {s.done
                            ? <CheckIcon className="h-3.5 w-3.5 text-emerald-500" />
                            : <CircleNotchIcon className="h-3.5 w-3.5 animate-spin" />}
                          <WrenchIcon className="h-3 w-3" /> {toolLabel[s.tool] || s.tool}{!s.done && "…"}
                        </div>
                      ))}
                    </div>
                  )}

                  {/* streamed reply text */}
                  {m.text && (
                    <div className="text-sm leading-relaxed" dangerouslySetInnerHTML={{ __html: renderMd(m.text) }} />
                  )}

                  {/* live build / self-repair logs, piped into the chat */}
                  {m.buildLogs && m.buildLogs.length > 0 && (
                    <div className="rounded-lg border border-white/[0.08] bg-[#0d1117] overflow-hidden mt-1">
                      <div className="flex items-center gap-2 px-3 py-1.5 border-b border-white/[0.08] bg-[#161b22] text-[10px] font-mono text-muted-foreground">
                        {m.buildStatus
                          ? (m.buildStatus.ok ? <><CheckIcon className="h-3 w-3 text-emerald-500" /> deployed</> : <span className="text-red-400">build failed</span>)
                          : <><span className="h-1.5 w-1.5 rounded-full bg-amber-400 animate-pulse" /> building & deploying…</>}
                      </div>
                      <div className="p-2 font-mono text-[11px] max-h-52 overflow-y-auto space-y-0.5">
                        {m.buildLogs.map((l, j) => (
                          <div key={j} className={l.level === "error" ? "text-[#f85149]" : l.level === "deploy" ? "text-[#3fb950]" : "text-[#d29922]"}>
                            {l.line}
                          </div>
                        ))}
                      </div>
                    </div>
                  )}

                  {/* terminal build result */}
                  {m.buildStatus && (
                    m.buildStatus.ok ? (
                      <div className="flex items-center gap-2 text-sm text-emerald-500">
                        <CheckIcon className="h-4 w-4" /> Live at{" "}
                        <a href={m.buildStatus.url} target="_blank" rel="noopener" className="text-emerald-500 hover:underline">{m.buildStatus.url}</a>
                      </div>
                    ) : (
                      <div className="text-sm text-red-400">⚠️ It failed to deploy. {m.buildStatus.error ? <span className="font-mono text-xs">{m.buildStatus.error}</span> : ""} — tell me a fix and I&apos;ll retry.</div>
                    )
                  )}

                  {m.streaming && !m.text && (!m.steps || m.steps.length === 0) && (
                    <div className="flex items-center gap-2 text-sm text-muted-foreground">
                      <CircleNotchIcon className="h-4 w-4 animate-spin" /> Thinking…
                    </div>
                  )}
                </div>
              )}
            </div>
          ))}
        </div>
      )}

      {!empty && <div className="px-4 pb-5 pt-2 max-w-3xl mx-auto w-full">{composer}</div>}
    </div>
  );
}
