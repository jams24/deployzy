"use client";

import { useEffect, useRef, useState } from "react";
import { Markdown } from "@/components/agent/markdown";
import Image from "next/image";
import { ArrowSquareOutIcon, ArrowUpIcon, BookOpenTextIcon, BugIcon, CaretDownIcon, CaretRightIcon, CheckIcon, CircleNotchIcon, DatabaseIcon, KeyIcon, PlusIcon, RocketLaunchIcon, SparkleIcon, WarningCircleIcon, XIcon, type Icon as PhosphorIcon } from "@phosphor-icons/react";
import { type IconTone } from "@/components/dashboard/kit";

const API = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8081";

type LiveStep = { tool: string; label: string; done: boolean; ok?: boolean };
type BuildLog = { line: string; level: string };
type BuildStatus = { ok: boolean; url?: string; error?: string };
// An assistant reply is an ordered list of parts, so things appear in the
// order they happened: tool steps → answer → build logs → diagnosis → …
type Part =
  | { kind: "text"; text: string }
  | { kind: "steps"; steps: LiveStep[] }
  | { kind: "build"; logs: BuildLog[]; status: BuildStatus | null };
type Msg = {
  role: "user" | "assistant";
  text: string; // plain text of the reply (sent back as history)
  parts?: Part[];
  streaming?: boolean;
};

// What the agent did in a reply, appended to its history entry so follow-ups
// ("is it live yet?", "fix it") keep the context of the earlier actions.
function historyText(m: Msg): string {
  if (m.role === "user" || !m.parts) return m.text;
  const notes: string[] = [];
  for (const p of m.parts) {
    if (p.kind === "steps") notes.push(...p.steps.map((s) => s.label));
    if (p.kind === "build" && p.status) notes.push(p.status.ok ? `deploy succeeded: ${p.status.url ?? ""}` : `deploy failed: ${p.status.error ?? "see logs"}`);
  }
  return notes.length ? `${m.text}\n\n[actions this turn: ${notes.join("; ")}]` : m.text;
}

function addPart(parts: Part[], kind: Part["kind"]): Part[] {
  return [...parts, kind === "text" ? { kind, text: "" } : kind === "steps" ? { kind, steps: [] } : { kind, logs: [], status: null }];
}

// Apply one SSE event to the streaming assistant message.
function applyEvent(m: Msg, type: string, data: { tool?: string; label?: string; ok?: string | boolean; text?: string; line?: string; level?: string; url?: string; error?: string }): Msg {
  let parts = m.parts ?? [];
  const last = parts[parts.length - 1];
  switch (type) {
    case "step": {
      if (last?.kind !== "steps") parts = addPart(parts, "steps");
      const p = parts[parts.length - 1] as Extract<Part, { kind: "steps" }>;
      const step = { tool: data.tool || "", label: data.label || toolLabel[data.tool || ""] || data.tool || "Working", done: false };
      return { ...m, parts: [...parts.slice(0, -1), { ...p, steps: [...p.steps, step] }] };
    }
    case "step_done": {
      let marked = false;
      const next = parts.map((p) => {
        if (p.kind !== "steps") return p;
        return { ...p, steps: p.steps.map((s) => {
          if (marked || s.done || s.tool !== data.tool) return s;
          marked = true;
          return { ...s, done: true, ok: data.ok !== "false" && data.ok !== false };
        }) };
      });
      return { ...m, parts: next };
    }
    case "token":
    case "note": {
      const t = data.text || "";
      if (!t) return m;
      if (last?.kind !== "text") parts = addPart(parts, "text");
      const p = parts[parts.length - 1] as Extract<Part, { kind: "text" }>;
      return { ...m, text: m.text + t, parts: [...parts.slice(0, -1), { ...p, text: p.text + t }] };
    }
    case "build_log": {
      if (last?.kind !== "build" || last.status) parts = addPart(parts, "build");
      const p = parts[parts.length - 1] as Extract<Part, { kind: "build" }>;
      return { ...m, parts: [...parts.slice(0, -1), { ...p, logs: [...p.logs, { line: data.line || "", level: data.level || "info" }] }] };
    }
    case "build_status": {
      const idx = parts.map((p) => p.kind).lastIndexOf("build");
      if (idx < 0) return m;
      const p = parts[idx] as Extract<Part, { kind: "build" }>;
      const next = [...parts];
      next[idx] = { ...p, status: { ok: !!data.ok, url: data.url, error: data.error } };
      return { ...m, parts: next };
    }
  }
  return m;
}

const toneText: Record<string, string> = {
  brand: "text-brand",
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
  get_project: "Checked a project",
  update_build_settings: "Updated build settings",
  list_github_repos: "Listed your GitHub repos",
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
    const history: Msg[] = [...chat, { role: "user" as const, text: q }];
    // append the user msg + an empty streaming assistant msg
    setChat([...history, { role: "assistant", text: "", parts: [], streaming: true }]);
    setInput("");
    setBusy(true);
    try {
      const res = await fetch(`${API}/api/v1/ai/agent/stream`, {
        method: "POST", headers: headers(),
        body: JSON.stringify({ messages: history.slice(-24).map((m) => ({ role: m.role, content: historyText(m) })), engine, model: engine === "deployzy" ? "" : model }),
      });
      if (!res.ok || !res.body) {
        const msg = res.status === 402 ? "You're out of AI credits. Top up on the Billing page, or add your own API key." : "The agent is unavailable right now. Please try again.";
        patchLast((m) => applyEvent({ ...m, streaming: false }, "token", { text: msg }));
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
          let data: Parameters<typeof applyEvent>[2] = {};
          try { data = JSON.parse(dataLine.slice(5).trim()); } catch {}
          if (type === "done") {
            patchLast((m) => ({ ...m, streaming: false }));
          } else {
            patchLast((m) => applyEvent(m, type, data));
          }
        }
      }
      patchLast((m) => ({ ...m, streaming: false }));
    } catch {
      patchLast((m) => applyEvent({ ...m, streaming: false }, "token", { text: "\n\nThe connection dropped. Anything already deploying keeps going — ask me “is it live?” to check." }));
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
              <Image src="/logo-tile.png" alt="" width={15} height={15} className="rounded-sm" /> Deployzy Agent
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
                          {e.byok ? <KeyIcon className="h-3 w-3 text-emerald-500" /> : <Image src="/logo-tile.png" alt="" width={13} height={13} className="rounded-sm" />}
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
              <Image src="/logo-tile.png" alt="" width={40} height={40} className="rounded-[12px] shadow-[0_8px_24px_-12px_rgb(0_0_0/0.5)]" priority />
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
                <div className="max-w-[85%] whitespace-pre-wrap rounded-[16px] rounded-br-md bg-foreground/[0.06] px-4 py-2.5 text-[14px] leading-relaxed">{m.text}</div>
              ) : (
                <div className="min-w-0 space-y-3">
                  {(m.parts ?? []).map((p, j) =>
                    p.kind === "steps" ? <StepsBlock key={j} steps={p.steps} />
                    : p.kind === "build" ? <BuildBlock key={j} logs={p.logs} status={p.status} />
                    : <Markdown key={j} text={p.text} />,
                  )}
                  {m.streaming && !(m.parts ?? []).length && (
                    <div className="flex items-center gap-2 text-[13px] text-muted-foreground">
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

// Tool activity for one reply. Collapses to a one-line summary once a run of
// several steps has finished, so long replies stay readable.
function StepsBlock({ steps }: { steps: LiveStep[] }) {
  const running = steps.some((s) => !s.done);
  const [open, setOpen] = useState(false);
  const collapsible = !running && steps.length > 3;
  const shown = collapsible && !open ? [] : steps;
  return (
    <div className="text-[12.5px] text-muted-foreground">
      {collapsible && (
        <button type="button" onClick={() => setOpen((v) => !v)} className="inline-flex items-center gap-1.5 rounded-md py-0.5 hover:text-foreground">
          <CaretRightIcon className={`h-3 w-3 transition-transform ${open ? "rotate-90" : ""}`} />
          Ran {steps.length} steps
        </button>
      )}
      {shown.length > 0 && (
        <ul className={`space-y-1 ${collapsible ? "mt-1.5 border-l border-[var(--dz-hairline)] pl-3" : ""}`}>
          {shown.map((s, j) => (
            <li key={j} className="flex items-center gap-2">
              {!s.done ? <CircleNotchIcon className="h-3.5 w-3.5 shrink-0 animate-spin text-brand" />
                : s.ok === false ? <WarningCircleIcon className="h-3.5 w-3.5 shrink-0 text-amber-500" />
                : <CheckIcon weight="bold" className="h-3.5 w-3.5 shrink-0 text-emerald-500" />}
              <span className={s.done ? "" : "text-foreground/80"}>{s.label}{!s.done && "…"}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

// Live build output piped into the chat, with the result in its footer.
function BuildBlock({ logs, status }: { logs: BuildLog[]; status: BuildStatus | null }) {
  const boxRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = boxRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [logs.length]);
  return (
    <div className="overflow-hidden rounded-[12px] border border-[var(--dz-hairline)] bg-[#0d1117]">
      <div className="flex h-8 items-center justify-between gap-2 border-b border-white/[0.08] bg-[#161b22] px-3 font-mono text-[11px] text-[#8b949e]">
        <span className="flex items-center gap-1.5">
          {!status ? <><span className="h-1.5 w-1.5 animate-pulse rounded-full bg-amber-400" /> Building &amp; deploying…</>
            : status.ok ? <><CheckIcon weight="bold" className="h-3 w-3 text-[#3fb950]" /> Deployed</>
            : <><XIcon weight="bold" className="h-3 w-3 text-[#f85149]" /> Build failed</>}
        </span>
        <span>{logs.length} lines</span>
      </div>
      <div ref={boxRef} className="max-h-52 space-y-0.5 overflow-y-auto p-2.5 font-mono text-[11.5px] leading-[1.55]">
        {logs.map((l, j) => (
          <div key={j} className={`whitespace-pre-wrap break-words ${l.level === "error" ? "text-[#f85149]" : l.level === "deploy" ? "text-[#3fb950]" : "text-[#c9d1d9]/80"}`}>{l.line}</div>
        ))}
      </div>
      {status && (
        <div className="flex items-center justify-between gap-3 border-t border-white/[0.08] bg-[#161b22] px-3 py-2 text-[12.5px]">
          {status.ok ? (
            <>
              <span className="truncate text-[#c9d1d9]">Live at <span className="font-mono text-[#3fb950]">{status.url?.replace(/^https?:\/\//, "")}</span></span>
              {status.url && (
                <a href={status.url} target="_blank" rel="noopener noreferrer" className="inline-flex shrink-0 items-center gap-1 rounded-md bg-white/[0.08] px-2 py-1 text-[12px] font-medium text-white hover:bg-white/[0.14]">
                  Open <ArrowSquareOutIcon className="h-3.5 w-3.5" />
                </a>
              )}
            </>
          ) : (
            <span className="min-w-0 truncate font-mono text-[11.5px] text-[#f85149]">{status.error || "The build didn’t finish."}</span>
          )}
        </div>
      )}
    </div>
  );
}
