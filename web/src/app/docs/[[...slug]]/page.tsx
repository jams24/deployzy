"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { use, useState, useEffect, useMemo, useRef, useCallback } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/utils";
import {
  categories,
  docTabs,
  getTabForCategory,
  firstSlugOfTab,
  getDoc,
  getAdjacentPages,
  searchDocs,
  getDocMarkdown,
  type DocPage,
  type DocTab,
  type DocSearchHit,
} from "@/lib/docs";
import { Navbar } from "@/components/marketing/navbar";
import { useDocsBase } from "@/components/docs/docs-base";
import {
  Terminal,
  ChevronRight,
  ExternalLink,
  Copy,
  Check,
  Rocket,
  Code,
  Package,
  BookOpen,
  ArrowLeft,
  ArrowRight,
  Hash,
  ChevronDown,
  Info,
  Lightbulb,
  AlertTriangle,
  AlertCircle,
  Search,
  X,
  CornerDownLeft,
  FileText,
  Sparkles,
  MessageSquare,
  List,
} from "lucide-react";

const categoryIcons: Record<string, React.ReactNode> = {
  rocket: <Rocket className="h-3.5 w-3.5" />,
  terminal: <Terminal className="h-3.5 w-3.5" />,
  code: <Code className="h-3.5 w-3.5" />,
  package: <Package className="h-3.5 w-3.5" />,
  book: <BookOpen className="h-3.5 w-3.5" />,
};

// GitHub-style admonitions: `> [!TIP]`, `> [!WARNING]`, etc. Each gets its own
// icon + colour so callouts read at a glance. Plain `>` falls back to Note.
const CALLOUTS: Record<
  string,
  { icon: typeof Info; label: string; box: string; accent: string }
> = {
  NOTE: { icon: Info, label: "Note", box: "border-sky-500/25 bg-sky-500/[0.06]", accent: "text-sky-500" },
  TIP: { icon: Lightbulb, label: "Tip", box: "border-brand/30 bg-brand/[0.07]", accent: "text-brand" },
  IMPORTANT: { icon: Sparkles, label: "Important", box: "border-violet-500/25 bg-violet-500/[0.06]", accent: "text-violet-400" },
  WARNING: { icon: AlertTriangle, label: "Warning", box: "border-amber-500/30 bg-amber-500/[0.08]", accent: "text-amber-500" },
  CAUTION: { icon: AlertCircle, label: "Caution", box: "border-red-500/25 bg-red-500/[0.06]", accent: "text-red-500" },
  DANGER: { icon: AlertCircle, label: "Danger", box: "border-red-500/25 bg-red-500/[0.06]", accent: "text-red-500" },
};

export default function DocsPage({
  params,
}: {
  params: Promise<{ slug?: string[] }>;
}) {
  const { slug } = use(params);
  const pathname = usePathname();
  const base = useDocsBase();
  const docSlug = slug?.join("/") || "introduction";
  const doc = getDoc(docSlug);
  const adjacent = getAdjacentPages(docSlug);
  const activeTab = getTabForCategory(doc?.category);

  const [mobileNav, setMobileNav] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const isHome = docSlug === "introduction";

  // ⌘K / Ctrl-K opens docs search from anywhere on the docs site.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchOpen(true);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  return (
    <>
      <Navbar />
      {searchOpen && <DocsSearch onClose={() => setSearchOpen(false)} />}
      <div className="pt-16">
        {/* Mobile: current section bar + search */}
        <div className="frost sticky top-16 z-30 border-b lg:hidden">
          <div className="flex items-center gap-2 px-3 py-2.5">
            <button
              type="button"
              onClick={() => setMobileNav((v) => !v)}
              aria-expanded={mobileNav}
              className="flex min-w-0 flex-1 items-center gap-2 text-left text-[14px]"
            >
              <BookOpen className="h-4 w-4 shrink-0 text-brand" />
              <span className="shrink-0 text-muted-foreground">{doc?.category || "Docs"}</span>
              <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground/60" />
              <span className="truncate font-medium">{doc?.title || "Navigation"}</span>
              <ChevronDown className={cn("ml-auto h-4 w-4 shrink-0 transition-transform duration-200", mobileNav && "rotate-180")} />
            </button>
            <button type="button" onClick={() => setSearchOpen(true)} aria-label="Search docs" className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border text-muted-foreground">
              <Search className="h-4 w-4" />
            </button>
          </div>
          {mobileNav && (
            <div className="max-h-[calc(100dvh-8rem)] overflow-y-auto border-t pb-6 pt-4" onClick={() => setMobileNav(false)}>
              <DocsTabs activeTab={activeTab} className="mb-4 gap-6 border-b px-6" />
              <DocsSidebar pathname={pathname} activeTab={activeTab} />
            </div>
          )}
        </div>

        {/* Desktop: Brimble-style full-width section tabs under the navbar */}
        <div className="frost sticky top-16 z-30 hidden border-b lg:block">
          <DocsTabs activeTab={activeTab} className="mx-auto h-12 max-w-[1400px] gap-8 px-7" />
        </div>

        <div className="mx-auto flex w-full max-w-[1400px] overflow-x-clip">
          {/* Desktop sidebar */}
          <aside className="sticky top-28 hidden h-[calc(100vh-7rem)] w-72 shrink-0 overflow-y-auto border-r pb-6 pt-6 lg:block">
            <div className="mb-5 px-4">
              <button
                type="button"
                onClick={() => setSearchOpen(true)}
                className="flex h-9 w-full items-center gap-2 rounded-xl border bg-muted/40 px-3 text-[13.5px] text-muted-foreground transition-colors hover:border-brand/40 hover:text-foreground"
              >
                <Search className="h-3.5 w-3.5" />
                <span className="flex-1 text-left">Search docs…</span>
                <kbd className="rounded border bg-background px-1.5 py-px font-mono text-[10.5px]">⌘K</kbd>
              </button>
            </div>
            <DocsSidebar pathname={pathname} activeTab={activeTab} />
          </aside>

          {/* Content */}
          <main className="min-w-0 flex-1 px-5 py-8 sm:px-8 lg:px-14 lg:py-12 xl:px-16">
            {doc ? (
              <>
                {/* Category eyebrow (links to the section) + page actions */}
                <div className="mb-3 flex items-start justify-between gap-3">
                  <Link
                    href={`${base}/${categories.find((c) => c.name === doc.category)?.pages[0]?.slug ?? "introduction"}`}
                    className="min-w-0 truncate text-[14px] font-semibold text-brand transition-opacity hover:opacity-80"
                  >
                    {doc.category}
                  </Link>
                  <PageActions slug={docSlug} />
                </div>

                <DocContent doc={doc} showHome={isHome} />

                {/* Prev / next */}
                <div className="mt-14 grid gap-3 border-t pt-8 sm:grid-cols-2">
                  {adjacent.prev ? (
                    <Link
                      href={`${base}/${adjacent.prev.slug}`}
                      className="panel group flex flex-col p-5 transition-colors hover:border-brand/40"
                    >
                      <span className="flex items-center gap-1.5 text-[12.5px] text-muted-foreground">
                        <ArrowLeft className="h-3.5 w-3.5 transition-transform group-hover:-translate-x-0.5" />
                        Previous
                      </span>
                      <span className="mt-1.5 text-[15.5px] font-medium">{adjacent.prev.title}</span>
                    </Link>
                  ) : (
                    <div className="hidden sm:block" />
                  )}
                  {adjacent.next && (
                    <Link
                      href={`${base}/${adjacent.next.slug}`}
                      className="panel group flex flex-col items-end p-5 text-right transition-colors hover:border-brand/40"
                    >
                      <span className="flex items-center gap-1.5 text-[12.5px] text-muted-foreground">
                        Next
                        <ArrowRight className="h-3.5 w-3.5 transition-transform group-hover:translate-x-0.5" />
                      </span>
                      <span className="mt-1.5 text-[15.5px] font-medium">{adjacent.next.title}</span>
                    </Link>
                  )}
                </div>

                <p className="mt-10 text-[13.5px] text-muted-foreground">
                  Stuck? Email{" "}
                  <a href="mailto:support@deployzy.com" className="font-medium text-foreground underline decoration-brand/50 underline-offset-4 hover:decoration-brand">
                    support@deployzy.com
                  </a>{" "}
                  or ask on{" "}
                  <a href="https://t.me/deployzy" target="_blank" rel="noopener noreferrer" className="font-medium text-foreground underline decoration-brand/50 underline-offset-4 hover:decoration-brand">
                    Telegram
                  </a>
                  .
                </p>
              </>
            ) : (
              <div className="py-24 text-center">
                <p className="eyebrow">404</p>
                <h1 className="mt-3 text-[32px] font-semibold tracking-[-0.03em]">Page not found</h1>
                <p className="mt-2 text-muted-foreground">This page doesn&apos;t exist yet.</p>
                <Link href={`${base}/introduction`} className="pill pill-sm pill-ink mt-6">
                  Go to Introduction <ArrowRight className="h-3.5 w-3.5" />
                </Link>
              </div>
            )}
          </main>

          {/* Table of contents */}
          {doc && <TableOfContents content={doc.content} />}
        </div>
      </div>
    </>
  );
}

// Brimble-style top tabs above the sidebar: Documentation / API Reference / SDKs.
// The active tab comes from the current page's category, so these are plain
// links with an underlined active state (no local state to keep in sync).
function DocsTabs({ activeTab, className }: { activeTab: DocTab; className?: string }) {
  const base = useDocsBase();
  return (
    <nav aria-label="Documentation sections" className={cn("flex items-stretch", className)}>
      {docTabs.map((tab) => {
        const active = tab.name === activeTab.name;
        return (
          <Link
            key={tab.name}
            href={`${base}/${firstSlugOfTab(tab)}`}
            aria-current={active ? "page" : undefined}
            className={cn(
              "-mb-px flex shrink-0 items-center whitespace-nowrap border-b-2 py-2.5 text-[14px] tracking-[-0.01em] transition-colors",
              active
                ? "border-brand font-semibold text-foreground"
                : "border-transparent text-muted-foreground hover:text-foreground",
            )}
          >
            {tab.name}
          </Link>
        );
      })}
    </nav>
  );
}

function DocsSidebar({ pathname, activeTab }: { pathname: string; activeTab: DocTab }) {
  const base = useDocsBase();
  const home = base || "/";
  const cats = categories.filter((c) => activeTab.categories.includes(c.name));
  return (
    <nav aria-label="Documentation" className="px-3 lg:px-4">
      {cats.map((cat, idx) => (
        <div key={cat.name} className={cn("mb-5", idx > 0 && "mt-5 border-t pt-5")}>
          <p className="mb-2 flex items-center gap-2 px-3 text-[13px] font-semibold tracking-[-0.01em] text-foreground">
            <span className="text-foreground/80">{categoryIcons[cat.icon]}</span>
            {cat.name}
          </p>
          <ul className="space-y-px">
            {cat.pages.map((page) => {
              const href = `${base}/${page.slug}`;
              const active = pathname === href || (page.slug === "introduction" && pathname === home);
              return (
                <li key={page.slug}>
                  <Link
                    href={href}
                    aria-current={active ? "page" : undefined}
                    className={cn(
                      "flex items-center rounded-lg px-3 py-2 text-[14.5px] transition-colors lg:py-[7px] lg:text-[13.5px]",
                      active
                        ? "bg-brand/[0.12] font-medium text-brand"
                        : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                    )}
                  >
                    {page.title}
                  </Link>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );
}

function TableOfContents({ content }: { content: string }) {
  const headings = useMemo(
    () =>
      content
        .split("\n")
        .filter((l) => l.startsWith("## ") || l.startsWith("### "))
        .map((l) => {
          const level = l.startsWith("### ") ? 3 : 2;
          const text = l.replace(/^#{2,3}\s+/, "");
          const id = text.toLowerCase().replace(/[^a-z0-9]+/g, "-");
          return { id, text, level };
        }),
    [content],
  );
  const [active, setActive] = useState("");

  useEffect(() => {
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) setActive(entry.target.id);
        }
      },
      { rootMargin: "-80px 0px -80% 0px" },
    );
    headings.forEach((h) => {
      const el = document.getElementById(h.id);
      if (el) observer.observe(el);
    });
    return () => observer.disconnect();
  }, [headings]);

  if (headings.length < 2) return null;

  return (
    <aside className="sticky top-28 hidden h-[calc(100vh-7rem)] w-60 shrink-0 overflow-y-auto py-12 pr-6 xl:block">
      <p className="mb-3 flex items-center gap-2 text-[13px] font-semibold tracking-[-0.01em] text-foreground">
        <List className="h-3.5 w-3.5 text-foreground/70" />
        On this page
      </p>
      <ul className="space-y-0.5 border-l">
        {headings.map((h) => (
          <li key={h.id}>
            <a
              href={`#${h.id}`}
              className={cn(
                "-ml-px block border-l-2 py-1.5 text-[13.5px] leading-snug transition-colors",
                h.level === 3 ? "pl-6" : "pl-4",
                active === h.id
                  ? "border-brand font-medium text-foreground"
                  : "border-transparent text-muted-foreground hover:text-foreground",
              )}
            >
              {h.text}
            </a>
          </li>
        ))}
      </ul>
    </aside>
  );
}

function DocContent({ doc, showHome }: { doc: DocPage; showHome?: boolean }) {
  return (
    <article>
      <h1 className="text-[clamp(2rem,4.2vw,2.75rem)] font-bold leading-[1.05] tracking-[-0.04em] text-balance">{doc.title}</h1>
      <p className="mt-3 text-[17px] leading-relaxed text-muted-foreground sm:text-[18px]">{doc.description}</p>
      {showHome && <DocsHome />}
      <div className="mt-10">
        <MarkdownRenderer content={doc.content} />
      </div>
    </article>
  );
}

// Brimble-style "Get started" hub on the Introduction page: a card per key page
// with its title and one-line description (pulled from the doc itself, so the
// cards never drift from the pages they link to).
const HOME_CARDS = [
  "quickstart",
  "installation",
  "authentication",
  "cli/http",
  "cli/deploy",
  "guides/custom-domains",
  "guides/webhooks",
  "api/overview",
  "sdks/javascript",
];

function DocsHome() {
  const base = useDocsBase();
  const cards = HOME_CARDS.map((slug) => getDoc(slug)).filter((d): d is DocPage => !!d);
  return (
    <section className="mt-12">
      <h2 className="text-[22px] font-bold tracking-[-0.025em]">Get started</h2>
      <div className="mt-5 grid gap-3.5 sm:grid-cols-2 xl:grid-cols-3">
        {cards.map((d) => (
          <Link
            key={d.slug}
            href={`${base}/${d.slug}`}
            className="panel group flex flex-col p-5 transition-colors hover:border-brand/40"
          >
            <span className="flex items-center justify-between gap-2 text-[15.5px] font-semibold tracking-[-0.01em]">
              {d.title}
              <ArrowRight className="h-3.5 w-3.5 shrink-0 -translate-x-1 text-brand opacity-0 transition-all group-hover:translate-x-0 group-hover:opacity-100" />
            </span>
            <span className="mt-1.5 text-[14px] leading-relaxed text-muted-foreground">{d.description}</span>
          </Link>
        ))}
      </div>
    </section>
  );
}

// ⌘K docs search — full-text over titles, descriptions and bodies, with
// keyboard navigation and a snippet per hit. Portalled to <body>.
function DocsSearch({ onClose }: { onClose: () => void }) {
  const router = useRouter();
  const base = useDocsBase();
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const hits = useMemo<DocSearchHit[]>(() => searchDocs(q), [q]);

  useEffect(() => { inputRef.current?.focus(); }, []);
  useEffect(() => { setActive(0); }, [q]);

  const go = useCallback((slug: string) => {
    router.push(`${base}/${slug}`);
    onClose();
  }, [router, onClose, base]);

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") { onClose(); return; }
    if (e.key === "ArrowDown") { e.preventDefault(); setActive((a) => Math.min(a + 1, hits.length - 1)); }
    else if (e.key === "ArrowUp") { e.preventDefault(); setActive((a) => Math.max(a - 1, 0)); }
    else if (e.key === "Enter" && hits[active]) { e.preventDefault(); go(hits[active].slug); }
  };

  return createPortal(
    <div
      className="fixed inset-0 z-[70] flex items-start justify-center bg-black/40 p-4 pt-[12vh] backdrop-blur-sm"
      style={{ animation: "dz-fade .15s ease both" }}
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Search documentation"
        className="w-full max-w-xl overflow-hidden rounded-2xl border bg-background shadow-2xl"
        style={{ animation: "dz-pop .2s cubic-bezier(.2,.7,.2,1) both" }}
        onClick={(e) => e.stopPropagation()}
        onKeyDown={onKey}
      >
        <div className="flex items-center gap-3 border-b px-4">
          <Search className="h-4 w-4 shrink-0 text-muted-foreground" />
          <input
            ref={inputRef}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Search the docs…"
            className="h-12 flex-1 bg-transparent text-[15px] outline-none placeholder:text-muted-foreground/70"
          />
          <button type="button" onClick={onClose} aria-label="Close" className="flex h-7 w-7 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted">
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="max-h-[52vh] overflow-y-auto p-2">
          {q.trim().length < 2 ? (
            <p className="px-3 py-6 text-center text-[13.5px] text-muted-foreground">Type to search titles, descriptions and page content.</p>
          ) : hits.length === 0 ? (
            <p className="px-3 py-6 text-center text-[13.5px] text-muted-foreground">No results for “{q}”.</p>
          ) : (
            <ul>
              {hits.map((h, i) => (
                <li key={h.slug}>
                  <button
                    type="button"
                    onMouseEnter={() => setActive(i)}
                    onClick={() => go(h.slug)}
                    className={cn(
                      "flex w-full items-start gap-3 rounded-xl px-3 py-2.5 text-left transition-colors",
                      active === i ? "bg-brand/[0.08]" : "hover:bg-muted/60",
                    )}
                  >
                    <FileText className="mt-0.5 h-4 w-4 shrink-0 text-brand/70" />
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-2">
                        <span className="truncate text-[14px] font-medium">{h.title}</span>
                        <span className="shrink-0 rounded-full bg-muted px-1.5 py-px text-[10.5px] text-muted-foreground">{h.category}</span>
                      </span>
                      <span className="mt-0.5 block truncate text-[12.5px] text-muted-foreground">{h.snippet}</span>
                    </span>
                    {active === i && <CornerDownLeft className="mt-1 h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="flex items-center gap-3 border-t px-4 py-2 text-[11.5px] text-muted-foreground">
          <span className="flex items-center gap-1"><kbd className="rounded border px-1 font-mono">↑↓</kbd> navigate</span>
          <span className="flex items-center gap-1"><kbd className="rounded border px-1 font-mono">↵</kbd> open</span>
          <span className="flex items-center gap-1"><kbd className="rounded border px-1 font-mono">esc</kbd> close</span>
        </div>
      </div>
    </div>,
    document.body,
  );
}

// Brimble-style page actions: copy the page as Markdown (for LLMs), or open it
// in ChatGPT / Claude pre-loaded to answer questions about it.
function PageActions({ slug }: { slug: string }) {
  const base = useDocsBase();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => { if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("mousedown", onDoc);
    return () => document.removeEventListener("mousedown", onDoc);
  }, [open]);

  const pageUrl = `https://deployzy.com/docs/${slug}`;
  const copyPage = async () => {
    try { await navigator.clipboard.writeText(getDocMarkdown(slug)); setCopied(true); setTimeout(() => setCopied(false), 1800); } catch {}
  };
  const llmPrompt = encodeURIComponent(`Read ${pageUrl} and help me with the Deployzy documentation on this page.`);

  return (
    <div ref={ref} className="relative shrink-0">
      <div className="flex items-center">
        <button
          type="button"
          onClick={copyPage}
          className="flex h-8 items-center gap-1.5 rounded-l-lg border px-2.5 text-[12.5px] text-muted-foreground transition-colors hover:text-foreground"
        >
          {copied ? <Check className="h-3.5 w-3.5 text-brand" /> : <Copy className="h-3.5 w-3.5" />}
          {copied ? "Copied" : "Copy page"}
        </button>
        <button
          type="button"
          onClick={() => setOpen((o) => !o)}
          aria-label="More page actions"
          className="flex h-8 items-center justify-center rounded-r-lg border border-l-0 px-1.5 text-muted-foreground transition-colors hover:text-foreground"
        >
          <ChevronDown className={cn("h-3.5 w-3.5 transition-transform", open && "rotate-180")} />
        </button>
      </div>
      {open && (
        <div className="absolute right-0 top-[calc(100%+6px)] z-40 w-60 overflow-hidden rounded-xl border bg-popover p-1 shadow-xl">
          <button type="button" onClick={() => { copyPage(); setOpen(false); }} className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-muted">
            <Copy className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span><span className="block text-[13px] font-medium">Copy page</span><span className="block text-[11.5px] text-muted-foreground">Markdown for LLMs</span></span>
          </button>
          <a href={`${base}/${slug}`} target="_blank" rel="noopener" className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 transition-colors hover:bg-muted">
            <FileText className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span><span className="block text-[13px] font-medium">Open in new tab</span><span className="block text-[11.5px] text-muted-foreground">This page on its own</span></span>
          </a>
          <a href={`https://chatgpt.com/?q=${llmPrompt}`} target="_blank" rel="noopener" className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 transition-colors hover:bg-muted">
            <MessageSquare className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span><span className="block text-[13px] font-medium">Open in ChatGPT</span><span className="block text-[11.5px] text-muted-foreground">Ask about this page</span></span>
          </a>
          <a href={`https://claude.ai/new?q=${llmPrompt}`} target="_blank" rel="noopener" className="flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 transition-colors hover:bg-muted">
            <Sparkles className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span><span className="block text-[13px] font-medium">Open in Claude</span><span className="block text-[11.5px] text-muted-foreground">Ask about this page</span></span>
          </a>
        </div>
      )}
    </div>
  );
}

/**
 * Split doc markdown into blocks. Fenced code stays whole even when it holds
 * blank lines, and headings are their own block so text right under a heading
 * still renders as a paragraph.
 */
function splitBlocks(content: string): string[] {
  const blocks: string[] = [];
  let buf: string[] = [];
  let inFence = false;
  const flush = () => {
    if (buf.some((l) => l.trim())) blocks.push(buf.join("\n"));
    buf = [];
  };
  for (const line of content.split("\n")) {
    if (line.trim().startsWith("```")) {
      if (inFence) {
        buf.push(line);
        flush();
      } else {
        flush();
        buf.push(line);
      }
      inFence = !inFence;
      continue;
    }
    if (inFence) {
      buf.push(line);
    } else if (!line.trim()) {
      flush();
    } else if (/^#{2,3}\s/.test(line)) {
      flush();
      blocks.push(line);
    } else {
      buf.push(line);
    }
  }
  flush();
  return blocks;
}

function MarkdownRenderer({ content }: { content: string }) {
  const blocks = splitBlocks(content);

  return (
    <div className="space-y-5">
      {blocks.map((block, i) => {
        const trimmed = block.trim();

        if (trimmed.startsWith("```")) {
          const lines = trimmed.split("\n");
          const lang = lines[0].replace("```", "").trim();
          const closed = lines.length > 1 && lines[lines.length - 1].trim().startsWith("```");
          const code = lines.slice(1, closed ? -1 : undefined).join("\n");
          return <CodeBlock key={i} lang={lang} code={code} />;
        }

        if (trimmed.startsWith("## ")) {
          const text = trimmed.replace("## ", "");
          const id = text.toLowerCase().replace(/[^a-z0-9]+/g, "-");
          return (
            <h2
              key={i}
              id={id}
              className="group mb-1 mt-14 flex scroll-mt-32 items-center gap-2 text-[22px] font-bold tracking-[-0.025em]"
            >
              {text}
              <a href={`#${id}`} aria-label="Link to this section" className="text-brand opacity-0 transition-opacity group-hover:opacity-70">
                <Hash className="h-4 w-4" />
              </a>
            </h2>
          );
        }

        if (trimmed.startsWith("### ")) {
          const text = trimmed.replace("### ", "");
          const id = text.toLowerCase().replace(/[^a-z0-9]+/g, "-");
          return (
            <h3
              key={i}
              id={id}
              className="group mb-1 mt-9 flex scroll-mt-32 items-center gap-2 text-[17px] font-semibold tracking-[-0.01em]"
            >
              {text}
              <a href={`#${id}`} aria-label="Link to this section" className="text-brand opacity-0 transition-opacity group-hover:opacity-70">
                <Hash className="h-3.5 w-3.5" />
              </a>
            </h3>
          );
        }

        if (trimmed.startsWith(">")) {
          let text = trimmed.replace(/^>\s?/gm, "");
          const marker = text.match(/^\[!(\w+)\]\s*\n?/);
          const kind = (marker?.[1] || "NOTE").toUpperCase();
          if (marker) text = text.slice(marker[0].length);
          const c = CALLOUTS[kind] ?? CALLOUTS.NOTE;
          const CalloutIcon = c.icon;
          return (
            <div
              key={i}
              className={cn(
                "flex gap-3 rounded-xl border px-4 py-3.5 text-[15px] leading-relaxed text-foreground/85 sm:px-5 sm:py-4",
                c.box,
              )}
            >
              <CalloutIcon className={cn("mt-[3px] h-4 w-4 shrink-0", c.accent)} />
              <div className="min-w-0">
                <p className={cn("mb-1 text-[11.5px] font-semibold uppercase tracking-[0.08em]", c.accent)}>{c.label}</p>
                <InlineMarkdown text={text} />
              </div>
            </div>
          );
        }

        if (trimmed.includes("|") && trimmed.includes("---")) {
          const rows = trimmed
            .split("\n")
            .filter((r) => !r.match(/^\|[\s-|]+\|$/));
          const headers = rows[0]
            ?.split("|")
            .filter(Boolean)
            .map((c) => c.trim());
          const body = rows.slice(1).map((r) =>
            r
              .split("|")
              .filter(Boolean)
              .map((c) => c.trim())
          );
          return (
            <div
              key={i}
              className="max-w-full overflow-x-auto rounded-xl border"
            >
              <table className="w-full text-[14.5px]">
                <thead>
                  <tr className="border-b bg-muted/50">
                    {headers?.map((h, j) => (
                      <th
                        key={j}
                        className="whitespace-nowrap px-4 py-2.5 text-left font-mono text-[11.5px] font-medium uppercase tracking-[0.08em] text-muted-foreground"
                      >
                        {h}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {body.map((row, j) => (
                    <tr
                      key={j}
                      className="border-b last:border-0"
                    >
                      {row.map((cell, k) => (
                        <td key={k} className="px-4 py-3 align-top">
                          <InlineMarkdown text={cell} />
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          );
        }

        if (trimmed.match(/^(\d+\.|- )/m)) {
          const items = trimmed.split("\n").filter(Boolean);
          const ordered = items[0]?.match(/^\d+\./);
          const Tag = ordered ? "ol" : "ul";
          return (
            <Tag
              key={i}
              className={cn(
                "space-y-2 pl-5 text-[15.5px] leading-relaxed text-foreground/80 marker:text-brand",
                ordered ? "list-decimal" : "list-disc"
              )}
            >
              {items.map((item, j) => (
                <li key={j}>
                  <InlineMarkdown
                    text={item.replace(/^(\d+\.|- )/, "").trim()}
                  />
                </li>
              ))}
            </Tag>
          );
        }

        if (trimmed) {
          return (
            <p
              key={i}
              className="break-words text-[15.5px] leading-[1.75] text-foreground/80"
            >
              <InlineMarkdown text={trimmed} />
            </p>
          );
        }

        return null;
      })}
    </div>
  );
}

function CodeBlock({ lang, code }: { lang: string; code: string }) {
  const [copied, setCopied] = useState(false);

  function handleCopy() {
    navigator.clipboard.writeText(code);
    setCopied(true);
    setTimeout(() => setCopied(false), 2000);
  }

  return (
    <div className="group relative max-w-full overflow-hidden rounded-xl border border-black/10 bg-[#0b0c10] dark:border-white/[0.07]">
      <div className="flex items-center gap-2 border-b border-white/[0.06] py-1.5 pl-4 pr-2">
        <span className="h-2 w-2 rounded-full bg-white/10" />
        <span className="h-2 w-2 rounded-full bg-white/10" />
        <span className="ml-1.5 font-mono text-[11.5px] text-white/40">{lang || "code"}</span>
        <button
          type="button"
          onClick={handleCopy}
          aria-label="Copy code"
          className="ml-auto flex items-center gap-1.5 rounded-md px-2 py-1 text-[12px] text-white/45 transition-colors hover:bg-white/5 hover:text-white"
        >
          {copied ? (
            <>
              <Check className="h-3.5 w-3.5 text-brand" />
              <span className="text-brand">Copied</span>
            </>
          ) : (
            <>
              <Copy className="h-3.5 w-3.5" />
              Copy
            </>
          )}
        </button>
      </div>
      <div className="overflow-x-auto">
        <pre className="p-4 text-[13.5px] leading-relaxed">
          <code className="whitespace-pre font-mono text-white/85">{code}</code>
        </pre>
      </div>
    </div>
  );
}

function InlineMarkdown({ text }: { text: string }) {
  const parts: React.ReactNode[] = [];
  let remaining = text;
  let key = 0;

  while (remaining.length > 0) {
    const boldMatch = remaining.match(/\*\*(.+?)\*\*/);
    const codeMatch = remaining.match(/`([^`]+)`/);
    const linkMatch = remaining.match(/\[([^\]]+)\]\(([^)]+)\)/);

    const matches = [
      boldMatch && { type: "bold", index: boldMatch.index!, match: boldMatch },
      codeMatch && { type: "code", index: codeMatch.index!, match: codeMatch },
      linkMatch && { type: "link", index: linkMatch.index!, match: linkMatch },
    ]
      .filter(Boolean)
      .sort((a, b) => a!.index - b!.index);

    if (matches.length === 0) {
      parts.push(remaining);
      break;
    }

    const first = matches[0]!;
    if (first.index > 0) parts.push(remaining.slice(0, first.index));

    if (first.type === "bold") {
      parts.push(
        <strong key={key++} className="font-semibold text-foreground">
          {first.match[1]}
        </strong>
      );
    } else if (first.type === "code") {
      parts.push(
        <code
          key={key++}
          className="break-words rounded-md border bg-muted/70 px-1.5 py-px font-mono text-[0.86em] text-foreground"
        >
          {first.match[1]}
        </code>
      );
    } else if (first.type === "link") {
      const href = first.match[2];
      const isExternal = href.startsWith("http");
      parts.push(
        <Link
          key={key++}
          href={href}
          className="font-medium text-foreground underline decoration-brand/50 underline-offset-4 transition-colors hover:decoration-brand"
          {...(isExternal ? { target: "_blank", rel: "noopener" } : {})}
        >
          {first.match[1]}
          {isExternal && <ExternalLink className="ml-0.5 inline h-3 w-3 align-[-1px]" />}
        </Link>
      );
    }

    remaining = remaining.slice(first.index + first.match[0].length);
  }

  return <>{parts}</>;
}
