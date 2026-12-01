"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { use, useState, useEffect, useMemo, useRef, useCallback } from "react";
import { createPortal } from "react-dom";
import { useTheme } from "next-themes";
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
import { SOCIALS } from "@/lib/socials";
import { useDocsBase } from "@/components/docs/docs-base";
import { useSignedIn } from "@/lib/use-signed-in";
import {
  BookOpen,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  CircleAlert,
  Clipboard,
  ClipboardCheck,
  Code,
  CornerDownLeft,
  Database,
  FileText,
  Hash,
  Info,
  Lightbulb,
  Menu,
  MessageSquare,
  Monitor,
  Moon,
  Package,
  Rocket,
  Search,
  Sparkles,
  Sun,
  Terminal,
  TextAlignStart,
  ThumbsDown,
  ThumbsUp,
  TriangleAlert,
  X,
} from "lucide-react";

// ─────────────────────────────────────────────────────────────────────────────
// Docs shell, modelled on Brimble's Mintlify docs (paper.brimble.io): a docs
// header with a centred search and section tabs, a sidebar of grouped pages, a
// 40rem reading column, an "On this page" rail, and a page footer with a
// helpfulness vote, previous/next cards and social links. Brand stays Deployzy
// green; typography is Inter (scoped in app/docs/layout.tsx).
// ─────────────────────────────────────────────────────────────────────────────

const APP = process.env.NEXT_PUBLIC_APP_URL || "";
const SITE = process.env.NEXT_PUBLIC_SITE_URL || "";
const API = process.env.NEXT_PUBLIC_API_URL || "";

const ICONS: Record<string, typeof Rocket> = {
  rocket: Rocket,
  terminal: Terminal,
  code: Code,
  package: Package,
  book: BookOpen,
  sparkles: Sparkles,
  database: Database,
  search: Search,
};

const TAB_ICONS: Record<string, typeof Rocket> = {
  Documentation: BookOpen,
  "API Reference": Code,
  SDKs: Package,
};

// Mintlify-style callouts: `> [!NOTE]`, `> [!TIP]`, `> [!IMPORTANT]`,
// `> [!WARNING]`, `> [!CAUTION]` / `[!DANGER]`. Plain `>` is a Note.
const CALLOUTS: Record<string, { icon: typeof Info; box: string; iconC: string; text: string }> = {
  NOTE: {
    icon: Info,
    box: "border-sky-500/20 bg-sky-50/60 dark:border-sky-500/30 dark:bg-sky-500/10",
    iconC: "text-sky-500",
    text: "text-sky-950 dark:text-sky-100",
  },
  TIP: {
    icon: Lightbulb,
    box: "border-emerald-500/25 bg-emerald-50/60 dark:border-emerald-500/30 dark:bg-emerald-500/10",
    iconC: "text-emerald-600 dark:text-emerald-400",
    text: "text-emerald-950 dark:text-emerald-100",
  },
  IMPORTANT: {
    icon: Sparkles,
    box: "border-violet-500/20 bg-violet-50/60 dark:border-violet-500/30 dark:bg-violet-500/10",
    iconC: "text-violet-500 dark:text-violet-400",
    text: "text-violet-950 dark:text-violet-100",
  },
  WARNING: {
    icon: TriangleAlert,
    box: "border-amber-500/25 bg-amber-50/60 dark:border-amber-500/30 dark:bg-amber-500/10",
    iconC: "text-amber-500",
    text: "text-amber-950 dark:text-amber-100",
  },
  CAUTION: {
    icon: CircleAlert,
    box: "border-red-500/20 bg-red-50/60 dark:border-red-500/30 dark:bg-red-500/10",
    iconC: "text-red-500",
    text: "text-red-950 dark:text-red-100",
  },
};
CALLOUTS.DANGER = CALLOUTS.CAUTION;

/** Heading text → anchor id. Shared by the renderer and the "On this page" rail. */
function headingId(text: string): string {
  return plain(text).toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
}

/** Strip inline markdown (code ticks, bold, links) for display in the rail. */
function plain(text: string): string {
  return text.replace(/`([^`]+)`/g, "$1").replace(/\*\*(.+?)\*\*/g, "$1").replace(/\[([^\]]+)\]\([^)]+\)/g, "$1");
}

/** Make a content link base-aware: /docs/x → /x on docs.deployzy.com. */
function docHref(href: string, base: string): string {
  if (href === "/docs" || href === "/docs/") return base || "/";
  if (href.startsWith("/docs/")) return `${base}${href.slice(5)}`;
  return href;
}

export default function DocsPage({ params }: { params: Promise<{ slug?: string[] }> }) {
  const { slug } = use(params);
  const pathname = usePathname();
  const docSlug = slug?.join("/") || "introduction";
  const doc = getDoc(docSlug) ?? undefined;
  const adjacent = getAdjacentPages(docSlug);
  const activeTab = getTabForCategory(doc?.category);

  const [navOpen, setNavOpen] = useState(false);
  const [searchOpen, setSearchOpen] = useState(false);
  const closeNav = useCallback(() => setNavOpen(false), []);
  const closeSearch = useCallback(() => setSearchOpen(false), []);

  // ⌘K / Ctrl-K opens search from anywhere in the docs.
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

  // Close the mobile drawer whenever the route changes.
  useEffect(() => setNavOpen(false), [pathname]);

  useEffect(() => {
    document.title = doc ? `${doc.title} - Deployzy Docs` : "Page not found - Deployzy Docs";
  }, [doc]);

  return (
    <>
      <DocsHeader
        activeTab={activeTab}
        doc={doc}
        onSearch={() => setSearchOpen(true)}
        onMenu={() => setNavOpen(true)}
      />
      {searchOpen && <DocsSearch onClose={closeSearch} />}
      {navOpen && <MobileNav pathname={pathname} activeTab={activeTab} onClose={closeNav} />}

      <div className="mx-auto flex w-full max-w-[90rem]">
        {/* Sidebar */}
        <aside className="docs-scroll sticky top-24 hidden h-[calc(100vh-6rem)] w-[19rem] shrink-0 overflow-y-auto border-r border-foreground/[0.08] px-5 pb-10 pt-5 lg:block">
          <DocsSidebar pathname={pathname} activeTab={activeTab} />
        </aside>

        {/* Reading column */}
        <main className="min-w-0 flex-1 px-5 pb-10 pt-8 sm:px-8 lg:px-12 lg:pt-10 xl:px-10">
          <div className="mx-auto w-full max-w-[40rem]">
            {doc ? (
              <>
                <DocHeader doc={doc} slug={docSlug} />
                <div className="mt-8">
                  <MarkdownRenderer content={doc.content} />
                </div>
                <PageFeedback key={docSlug} slug={docSlug} />
                <PrevNext prev={adjacent.prev} next={adjacent.next} />
                <DocsFooter />
              </>
            ) : (
              <NotFound />
            )}
          </div>
        </main>

        {/* On this page */}
        {doc && <TableOfContents key={docSlug} content={doc.content} />}
      </div>
    </>
  );
}

// ── Header ───────────────────────────────────────────────────────────────────

function DocsHeader({
  activeTab,
  doc,
  onSearch,
  onMenu,
}: {
  activeTab: DocTab;
  doc?: DocPage;
  onSearch: () => void;
  onMenu: () => void;
}) {
  const base = useDocsBase();
  const signedIn = useSignedIn();

  return (
    <header className="sticky top-0 z-40 border-b border-foreground/[0.08] bg-background/90 backdrop-blur-xl">
      <div className="relative mx-auto flex h-14 max-w-[90rem] items-center gap-3 px-4 lg:px-9">
        <Link href={base || "/"} className="flex shrink-0 items-center gap-2.5" aria-label="Deployzy Docs home">
          <img src="/logo-mark.png" alt="" className="h-7 w-7 rounded-lg" />
          <span className="text-[15px] font-semibold tracking-[-0.01em]">Deployzy</span>
          <span className="rounded-md bg-brand/10 px-1.5 py-0.5 text-[11px] font-semibold text-brand">Docs</span>
        </Link>

        {/* Centred search (Brimble/Mintlify) */}
        <div className="absolute left-1/2 top-1/2 hidden w-[min(24rem,34vw)] -translate-x-1/2 -translate-y-1/2 md:block">
          <button
            type="button"
            onClick={onSearch}
            className="flex h-9 w-full items-center gap-2 rounded-full bg-foreground/[0.04] pl-3.5 pr-3 text-[14px] text-muted-foreground ring-1 ring-inset ring-foreground/[0.07] transition-colors hover:bg-foreground/[0.07] hover:text-foreground dark:ring-0"
          >
            <Search className="h-4 w-4 shrink-0" />
            <span className="flex-1 text-left">Search...</span>
            <kbd className="font-sans text-[12px] text-muted-foreground/80">⌘K</kbd>
          </button>
        </div>

        <div className="ml-auto flex items-center gap-2">
          <button
            type="button"
            onClick={onSearch}
            aria-label="Search docs"
            className="flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground md:hidden"
          >
            <Search className="h-[18px] w-[18px]" />
          </button>
          <div className="hidden items-center gap-2 xl:flex">
            {!signedIn && <HeaderPill href={`${APP}/overview`}>Dashboard</HeaderPill>}
            <HeaderPill href={`${SITE}/blog`}>Blog</HeaderPill>
            <HeaderPill href="https://status.deployzy.com">Status</HeaderPill>
          </div>
          <a
            href={signedIn ? `${APP}/overview` : `${APP}/sign-up`}
            className="hidden h-9 items-center gap-0.5 rounded-xl bg-[var(--dz-green)] pl-3.5 pr-2.5 text-[14px] font-semibold text-[oklch(0.16_0.02_165)] transition-[filter] hover:brightness-105 sm:flex"
          >
            {signedIn ? "Dashboard" : "Sign up"}
            <ChevronRight className="h-4 w-4" />
          </a>
          <ThemeMenu />
          <button
            type="button"
            onClick={onMenu}
            aria-label="Open navigation"
            className="flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground hover:bg-foreground/[0.05] hover:text-foreground lg:hidden"
          >
            <Menu className="h-[18px] w-[18px]" />
          </button>
        </div>
      </div>

      {/* Desktop: section tabs */}
      <nav aria-label="Documentation sections" className="mx-auto hidden h-10 max-w-[90rem] items-stretch gap-6 px-4 lg:flex lg:px-9">
        {docTabs.map((tab) => {
          const active = tab.name === activeTab.name;
          return (
            <Link
              key={tab.name}
              href={`${base}/${firstSlugOfTab(tab)}`}
              aria-current={active ? "page" : undefined}
              className={cn(
                "-mb-px flex items-center whitespace-nowrap border-b-[1.5px] text-[14px] font-medium transition-colors",
                active
                  ? "border-brand text-foreground"
                  : "border-transparent text-foreground/60 hover:border-foreground/20 hover:text-foreground",
              )}
            >
              {tab.name}
            </Link>
          );
        })}
      </nav>

      {/* Mobile: where am I + open nav */}
      <button
        type="button"
        onClick={onMenu}
        className="flex h-11 w-full items-center gap-2 border-t border-foreground/[0.06] px-4 text-left text-[14px] lg:hidden"
      >
        <Menu className="h-4 w-4 shrink-0 text-muted-foreground" />
        <span className="shrink-0 text-muted-foreground">{doc?.category ?? "Docs"}</span>
        <ChevronRight className="h-3.5 w-3.5 shrink-0 text-muted-foreground/60" />
        <span className="truncate font-medium">{doc?.title ?? "Navigation"}</span>
      </button>
    </header>
  );
}

function HeaderPill({ href, children }: { href: string; children: React.ReactNode }) {
  return (
    <a
      href={href}
      className="flex h-9 items-center rounded-xl bg-foreground/[0.04] px-3.5 text-[14px] font-medium text-foreground/90 transition-colors hover:bg-foreground/[0.08] hover:text-foreground"
    >
      {children}
    </a>
  );
}

function ThemeMenu() {
  const { theme, setTheme, resolvedTheme } = useTheme();
  const [open, setOpen] = useState(false);
  const [mounted, setMounted] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => setMounted(true), []);
  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", onDoc);
    return () => document.removeEventListener("mousedown", onDoc);
  }, [open]);

  const Current = !mounted || theme === "system" ? Monitor : resolvedTheme === "dark" ? Moon : Sun;
  const options = [
    { value: "system", label: "System", icon: Monitor },
    { value: "light", label: "Light", icon: Sun },
    { value: "dark", label: "Dark", icon: Moon },
  ];

  return (
    <div ref={ref} className="relative">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-label="Theme"
        aria-expanded={open}
        className="flex h-8 w-8 items-center justify-center rounded-full bg-foreground/[0.05] text-muted-foreground transition-colors hover:bg-foreground/[0.09] hover:text-foreground"
      >
        <Current className="h-4 w-4" />
      </button>
      {open && (
        <div className="absolute right-0 top-[calc(100%+8px)] z-50 w-36 rounded-xl border border-foreground/[0.08] bg-popover p-1 shadow-xl">
          {options.map((o) => {
            const selected = mounted && theme === o.value;
            return (
              <button
                key={o.value}
                type="button"
                onClick={() => {
                  setTheme(o.value);
                  setOpen(false);
                }}
                className={cn(
                  "flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-[14px] transition-colors hover:bg-foreground/[0.05]",
                  selected ? "text-brand" : "text-foreground/80",
                )}
              >
                <o.icon className="h-4 w-4" />
                <span className="flex-1 text-left">{o.label}</span>
                {selected && <Check className="h-3.5 w-3.5" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

// ── Navigation ───────────────────────────────────────────────────────────────

function DocsSidebar({
  pathname,
  activeTab,
  onNavigate,
}: {
  pathname: string;
  activeTab: DocTab;
  onNavigate?: () => void;
}) {
  const base = useDocsBase();
  const home = base || "/";
  const cats = categories.filter((c) => activeTab.categories.includes(c.name));
  return (
    <nav aria-label="Pages">
      {cats.map((cat, idx) => {
        const Icon = ICONS[cat.icon] ?? BookOpen;
        return (
          <div key={cat.name}>
            {idx > 0 && <div className="mx-1 mb-5 mt-3 h-px bg-foreground/[0.08]" />}
            <h5 className="mb-2 flex items-center gap-2 pl-4 text-[12px] font-bold leading-4 text-foreground">
              <Icon className="h-4 w-4" strokeWidth={1.75} />
              {cat.name}
            </h5>
            <ul className="space-y-px">
              {cat.pages.map((page) => {
                const href = `${base}/${page.slug}`;
                const active = pathname === href || (page.slug === "introduction" && pathname === home);
                return (
                  <li key={page.slug}>
                    <Link
                      href={href}
                      onClick={onNavigate}
                      aria-current={active ? "page" : undefined}
                      className={cn(
                        "flex min-h-8 items-center rounded-xl py-1.5 pl-4 pr-3 text-[14px] leading-5 transition-colors",
                        active
                          ? "bg-brand/10 font-medium text-brand"
                          : "text-muted-foreground hover:bg-foreground/[0.04] hover:text-foreground",
                      )}
                    >
                      {page.title}
                    </Link>
                  </li>
                );
              })}
            </ul>
          </div>
        );
      })}
    </nav>
  );
}

function MobileNav({
  pathname,
  activeTab,
  onClose,
}: {
  pathname: string;
  activeTab: DocTab;
  onClose: () => void;
}) {
  const base = useDocsBase();
  // The tab the drawer shows; starts on the current page's tab.
  const [tab, setTab] = useState<DocTab>(activeTab);

  useEffect(() => {
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      document.body.style.overflow = prev;
      window.removeEventListener("keydown", onKey);
    };
  }, [onClose]);

  return createPortal(
    <div className="fixed inset-0 z-50 lg:hidden">
      <div className="absolute inset-0 bg-black/40 backdrop-blur-[2px]" onClick={onClose} style={{ animation: "dz-fade .15s ease both" }} />
      <div className="absolute inset-y-0 left-0 flex w-[min(20rem,88vw)] flex-col border-r border-foreground/[0.08] bg-background shadow-2xl">
        <div className="flex h-14 shrink-0 items-center justify-between px-5">
          <Link href={base || "/"} onClick={onClose} className="flex items-center gap-2.5">
            <img src="/logo-mark.png" alt="" className="h-7 w-7 rounded-lg" />
            <span className="text-[15px] font-semibold">Deployzy</span>
            <span className="rounded-md bg-brand/10 px-1.5 py-0.5 text-[11px] font-semibold text-brand">Docs</span>
          </Link>
          <button type="button" onClick={onClose} aria-label="Close navigation" className="flex h-8 w-8 items-center justify-center rounded-lg text-muted-foreground hover:bg-foreground/[0.05]">
            <X className="h-[18px] w-[18px]" />
          </button>
        </div>
        <div className="space-y-px px-3 pb-3">
          {docTabs.map((t) => {
            const Icon = TAB_ICONS[t.name] ?? BookOpen;
            const active = t.name === tab.name;
            return (
              <button
                key={t.name}
                type="button"
                onClick={() => setTab(t)}
                className={cn(
                  "flex h-9 w-full items-center gap-2.5 rounded-xl px-3 text-[14px] font-medium transition-colors",
                  active ? "bg-foreground/[0.06] text-foreground" : "text-muted-foreground hover:bg-foreground/[0.04] hover:text-foreground",
                )}
              >
                <Icon className="h-4 w-4" strokeWidth={1.75} />
                {t.name}
              </button>
            );
          })}
        </div>
        <div className="mx-5 h-px bg-foreground/[0.08]" />
        <div className="docs-scroll flex-1 overflow-y-auto px-3 pb-10 pt-5">
          <DocsSidebar pathname={pathname} activeTab={tab} onNavigate={onClose} />
        </div>
      </div>
    </div>,
    document.getElementById("docs-root") ?? document.body,
  );
}

function TableOfContents({ content }: { content: string }) {
  const headings = useMemo(() => {
    const out: { id: string; text: string; level: number }[] = [];
    let inFence = false;
    for (const l of content.split("\n")) {
      if (l.trim().startsWith("```")) inFence = !inFence;
      if (inFence) continue;
      const m = l.match(/^(#{2,3})\s+(.+)$/);
      if (m) out.push({ id: headingId(m[2]), text: plain(m[2]), level: m[1].length });
    }
    return out;
  }, [content]);
  const [active, setActive] = useState(headings[0]?.id ?? "");

  useEffect(() => {
    const els = headings.map((h) => document.getElementById(h.id)).filter((e): e is HTMLElement => !!e);
    const onScroll = () => {
      // At the very bottom the last heading may never reach the top band.
      if (window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 4) {
        setActive(headings[headings.length - 1]?.id ?? "");
        return;
      }
      let current = headings[0]?.id ?? "";
      for (const el of els) {
        if (el.getBoundingClientRect().top <= 120) current = el.id;
        else break;
      }
      setActive(current);
    };
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, [headings]);

  if (headings.length < 2) return <div className="hidden w-[20.5rem] shrink-0 xl:block" />;

  return (
    <aside className="docs-scroll sticky top-24 hidden h-[calc(100vh-6rem)] w-[20.5rem] shrink-0 overflow-y-auto pb-10 pl-2 pr-14 pt-12 xl:block">
      <p className="flex items-center gap-2 text-[14px] font-medium text-foreground">
        <TextAlignStart className="h-3.5 w-3.5" />
        On this page
      </p>
      <ul className="mt-2.5">
        {headings.map((h) => (
          <li key={h.id}>
            <a
              href={`#${h.id}`}
              className={cn(
                "block border-l py-1 text-[14px] leading-6 transition-colors",
                h.level === 3 ? "pl-7" : "pl-4",
                active === h.id
                  ? "border-brand text-brand"
                  : "border-foreground/10 text-muted-foreground hover:text-foreground",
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

// ── Page ─────────────────────────────────────────────────────────────────────

function DocHeader({ doc, slug }: { doc: DocPage; slug: string }) {
  const base = useDocsBase();
  const firstOfCategory = categories.find((c) => c.name === doc.category)?.pages[0]?.slug ?? "introduction";
  return (
    <header>
      <div className="flex items-start justify-between gap-6">
        <div className="min-w-0">
          <Link href={`${base}/${firstOfCategory}`} className="text-[14px] font-semibold text-brand transition-opacity hover:opacity-80">
            {doc.category}
          </Link>
          <h1 className="mt-2 text-balance text-[30px] font-semibold leading-[1.15] tracking-[-0.025em] text-foreground sm:text-[36px] sm:leading-10">
            {doc.title}
          </h1>
        </div>
        <div className="mt-[30px] hidden shrink-0 sm:block">
          <PageActions slug={slug} />
        </div>
      </div>
      <p className="mt-2 text-[17px] leading-7 text-muted-foreground sm:text-[18px]">{doc.description}</p>
      <div className="mt-4 sm:hidden">
        <PageActions slug={slug} />
      </div>
    </header>
  );
}

// Copy the page as Markdown (for LLMs), or open it in ChatGPT / Claude.
function PageActions({ slug }: { slug: string }) {
  const base = useDocsBase();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", onDoc);
    return () => document.removeEventListener("mousedown", onDoc);
  }, [open]);

  const pageUrl = `https://docs.deployzy.com/${slug}`;
  const copyPage = async () => {
    try {
      await navigator.clipboard.writeText(getDocMarkdown(slug));
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {}
  };
  const llmPrompt = encodeURIComponent(`Read ${pageUrl} and help me with the Deployzy documentation on this page.`);
  const item = "flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-foreground/[0.05]";

  return (
    <div ref={ref} className="relative inline-flex">
      <button
        type="button"
        onClick={copyPage}
        className="flex h-[34px] items-center gap-2 rounded-l-xl border border-foreground/10 px-3 text-[14px] text-foreground/85 transition-colors hover:bg-foreground/[0.04]"
      >
        {copied ? <ClipboardCheck className="h-4 w-4 text-brand" /> : <Clipboard className="h-4 w-4" />}
        {copied ? "Copied" : "Copy page"}
      </button>
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-label="More page actions"
        aria-expanded={open}
        className="flex h-[34px] w-[34px] items-center justify-center rounded-r-xl border border-l-0 border-foreground/10 text-muted-foreground transition-colors hover:bg-foreground/[0.04] hover:text-foreground"
      >
        <ChevronDown className={cn("h-4 w-4 transition-transform", open && "rotate-180")} />
      </button>
      {open && (
        <div className="absolute right-0 top-[calc(100%+6px)] z-30 w-64 rounded-xl border border-foreground/[0.08] bg-popover p-1 shadow-xl">
          <button type="button" onClick={() => { copyPage(); setOpen(false); }} className={item}>
            <Clipboard className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span>
              <span className="block text-[13.5px] font-medium">Copy page</span>
              <span className="block text-[12px] text-muted-foreground">Copy this page as Markdown for LLMs</span>
            </span>
          </button>
          <a href={`${base}/${slug}`} target="_blank" rel="noopener" className={item}>
            <FileText className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span>
              <span className="block text-[13.5px] font-medium">Open in new tab</span>
              <span className="block text-[12px] text-muted-foreground">This page on its own</span>
            </span>
          </a>
          <a href={`https://chatgpt.com/?q=${llmPrompt}`} target="_blank" rel="noopener" className={item}>
            <MessageSquare className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span>
              <span className="block text-[13.5px] font-medium">Open in ChatGPT</span>
              <span className="block text-[12px] text-muted-foreground">Ask questions about this page</span>
            </span>
          </a>
          <a href={`https://claude.ai/new?q=${llmPrompt}`} target="_blank" rel="noopener" className={item}>
            <Sparkles className="h-4 w-4 shrink-0 text-muted-foreground" />
            <span>
              <span className="block text-[13.5px] font-medium">Open in Claude</span>
              <span className="block text-[12px] text-muted-foreground">Ask questions about this page</span>
            </span>
          </a>
        </div>
      )}
    </div>
  );
}

// "Was this page helpful?" → POST /api/v1/docs/feedback. A "No" offers an
// optional note, which lands in the admin Feedback queue.
function PageFeedback({ slug }: { slug: string }) {
  const storeKey = `dz_docs_vote:${slug}`;
  const [vote, setVote] = useState<"yes" | "no" | null>(null);
  const [stage, setStage] = useState<"idle" | "note" | "done" | "error">("idle");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    try {
      const v = localStorage.getItem(storeKey);
      if (v === "yes" || v === "no") {
        setVote(v);
        setStage("done");
      }
    } catch {}
  }, [storeKey]);

  const send = async (helpful: boolean, comment = "") => {
    setBusy(true);
    try {
      const res = await fetch(`${API}/api/v1/docs/feedback`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ slug, helpful, comment }),
      });
      if (!res.ok) throw new Error(String(res.status));
      try { localStorage.setItem(storeKey, helpful ? "yes" : "no"); } catch {}
      return true;
    } catch {
      setStage("error");
      return false;
    } finally {
      setBusy(false);
    }
  };

  const choose = async (v: "yes" | "no") => {
    setVote(v);
    const ok = await send(v === "yes");
    if (ok) setStage(v === "no" ? "note" : "done");
  };

  const btn = (v: "yes" | "no") =>
    cn(
      "flex h-9 items-center gap-2 rounded-xl border px-3 text-[14px] transition-colors disabled:opacity-60",
      vote === v
        ? "border-brand/40 bg-brand/10 text-brand"
        : "border-foreground/10 text-foreground/80 hover:bg-foreground/[0.04] hover:text-foreground",
    );

  return (
    <div className="mt-16">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-[15px] text-muted-foreground">
          {stage === "done"
            ? vote === "yes"
              ? "Thanks — glad it helped."
              : "Thanks — we’ll use your feedback to improve this page."
            : stage === "error"
              ? "Couldn’t send that. Please try again."
              : "Was this page helpful?"}
        </p>
        {stage !== "done" && stage !== "note" && (
          <div className="flex gap-2.5">
            <button type="button" disabled={busy} onClick={() => choose("yes")} aria-pressed={vote === "yes"} className={btn("yes")}>
              <ThumbsUp className="h-4 w-4" /> Yes
            </button>
            <button type="button" disabled={busy} onClick={() => choose("no")} aria-pressed={vote === "no"} className={btn("no")}>
              <ThumbsDown className="h-4 w-4" /> No
            </button>
          </div>
        )}
      </div>
      {stage === "note" && (
        <form
          className="mt-4 space-y-2.5"
          onSubmit={async (e) => {
            e.preventDefault();
            if (!note.trim()) {
              setStage("done");
              return;
            }
            if (await send(false, note.trim())) setStage("done");
          }}
        >
          <textarea
            value={note}
            onChange={(e) => setNote(e.target.value)}
            rows={3}
            maxLength={1000}
            autoFocus
            placeholder="What was missing, wrong, or confusing? (optional)"
            className="w-full resize-y rounded-xl border border-foreground/10 bg-transparent px-3.5 py-2.5 text-[14px] leading-6 outline-none placeholder:text-muted-foreground/70 focus:border-brand/50"
          />
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => setStage("done")} className="h-9 rounded-xl px-3 text-[14px] text-muted-foreground hover:text-foreground">
              Skip
            </button>
            <button type="submit" disabled={busy} className="h-9 rounded-xl bg-foreground px-3.5 text-[14px] font-medium text-background transition-opacity hover:opacity-90 disabled:opacity-60">
              Send feedback
            </button>
          </div>
        </form>
      )}
    </div>
  );
}

function PrevNext({
  prev,
  next,
}: {
  prev?: { slug: string; title: string } | null;
  next?: { slug: string; title: string } | null;
}) {
  const base = useDocsBase();
  if (!prev && !next) return null;
  const card =
    "group flex flex-col rounded-2xl border border-foreground/[0.08] px-4 py-3 transition-colors hover:border-foreground/20";
  return (
    <nav aria-label="Pagination" className="mt-12 grid gap-4 sm:grid-cols-2">
      {prev ? (
        <Link href={`${base}/${prev.slug}`} className={card}>
          <span className="text-[16px] font-medium text-foreground">{prev.title}</span>
          <span className="mt-1 flex items-center gap-1 text-[14px] text-muted-foreground">
            <ChevronLeft className="h-3.5 w-3.5 transition-transform group-hover:-translate-x-0.5" /> Previous
          </span>
        </Link>
      ) : (
        <div className="hidden sm:block" />
      )}
      {next && (
        <Link href={`${base}/${next.slug}`} className={cn(card, "items-end text-right")}>
          <span className="text-[16px] font-medium text-foreground">{next.title}</span>
          <span className="mt-1 flex items-center gap-1 text-[14px] text-muted-foreground">
            Next <ChevronRight className="h-3.5 w-3.5 transition-transform group-hover:translate-x-0.5" />
          </span>
        </Link>
      )}
    </nav>
  );
}

function DocsFooter() {
  return (
    <footer className="mt-16 flex flex-wrap items-center justify-between gap-4 border-t border-foreground/[0.08] pb-4 pt-8">
      <div className="flex items-center gap-5">
        {SOCIALS.map((s) => (
          <a key={s.label} href={s.href} target="_blank" rel="noopener noreferrer" aria-label={s.label} className="text-muted-foreground transition-colors hover:text-foreground">
            <svg viewBox="0 0 24 24" className="h-[18px] w-[18px] fill-current" aria-hidden="true">
              <path d={s.path} />
            </svg>
          </a>
        ))}
      </div>
      <a href="mailto:support@deployzy.com" className="text-[14px] text-muted-foreground transition-colors hover:text-foreground">
        support@deployzy.com
      </a>
    </footer>
  );
}

function NotFound() {
  const base = useDocsBase();
  return (
    <div className="py-24 text-center">
      <p className="text-[56px] font-semibold leading-none tracking-[-0.03em] text-brand">404</p>
      <h1 className="mt-4 text-[22px] font-semibold">Page not found</h1>
      <p className="mt-2 text-muted-foreground">This page doesn’t exist or has moved.</p>
      <Link href={`${base}/introduction`} className="mt-6 inline-flex h-9 items-center gap-1 rounded-xl border border-foreground/10 px-3.5 text-[14px] font-medium hover:bg-foreground/[0.04]">
        Back to the docs <ChevronRight className="h-4 w-4" />
      </Link>
    </div>
  );
}

// ── Search (⌘K) ──────────────────────────────────────────────────────────────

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
        className="w-full max-w-xl overflow-hidden rounded-2xl border border-foreground/[0.08] bg-background shadow-2xl"
        style={{ animation: "dz-pop .2s cubic-bezier(.2,.7,.2,1) both" }}
        onClick={(e) => e.stopPropagation()}
        onKeyDown={onKey}
      >
        <div className="flex items-center gap-3 border-b border-foreground/[0.08] px-4">
          <Search className="h-4 w-4 shrink-0 text-muted-foreground" />
          <input
            ref={inputRef}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Search the docs..."
            className="h-12 flex-1 bg-transparent text-[15px] outline-none placeholder:text-muted-foreground/70"
          />
          <button type="button" onClick={onClose} aria-label="Close" className="flex h-7 items-center rounded-md border border-foreground/10 px-1.5 text-[11px] text-muted-foreground hover:bg-foreground/[0.05]">
            Esc
          </button>
        </div>

        <div className="docs-scroll max-h-[52vh] overflow-y-auto p-2">
          {q.trim().length < 2 ? (
            <p className="px-3 py-6 text-center text-[14px] text-muted-foreground">Search titles, descriptions and page content.</p>
          ) : hits.length === 0 ? (
            <p className="px-3 py-6 text-center text-[14px] text-muted-foreground">No results for “{q}”.</p>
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
                      active === i ? "bg-brand/10" : "hover:bg-foreground/[0.04]",
                    )}
                  >
                    <FileText className={cn("mt-0.5 h-4 w-4 shrink-0", active === i ? "text-brand" : "text-muted-foreground")} />
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-2">
                        <span className="truncate text-[14px] font-medium">{h.title}</span>
                        <span className="shrink-0 text-[12px] text-muted-foreground">{h.category}</span>
                      </span>
                      <span className="mt-0.5 block truncate text-[13px] text-muted-foreground">{h.snippet}</span>
                    </span>
                    {active === i && <CornerDownLeft className="mt-1 h-3.5 w-3.5 shrink-0 text-muted-foreground" />}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </div>,
    document.getElementById("docs-root") ?? document.body,
  );
}

// ── Markdown ─────────────────────────────────────────────────────────────────

/**
 * Split doc markdown into blocks. Fenced code and `:::` directives stay whole
 * even across blank lines; headings are their own block.
 */
function splitBlocks(content: string): string[] {
  const blocks: string[] = [];
  let buf: string[] = [];
  let inFence = false;
  let inDirective = false;
  const flush = () => {
    if (buf.some((l) => l.trim())) blocks.push(buf.join("\n"));
    buf = [];
  };
  for (const line of content.split("\n")) {
    const t = line.trim();
    if (!inDirective && t.startsWith("```")) {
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
    if (!inFence && t.startsWith(":::")) {
      if (inDirective) {
        buf.push(line);
        flush();
        inDirective = false;
      } else {
        flush();
        buf.push(line);
        inDirective = true;
      }
      continue;
    }
    if (inFence || inDirective) buf.push(line);
    else if (!t) flush();
    else if (/^#{2,3}\s/.test(line)) {
      flush();
      blocks.push(line);
    } else buf.push(line);
  }
  flush();
  return blocks;
}

function MarkdownRenderer({ content }: { content: string }) {
  const blocks = splitBlocks(content);
  return (
    <div className="space-y-5 text-[16px] leading-7 text-muted-foreground">
      {blocks.map((block, i) => renderBlock(block, i))}
    </div>
  );
}

function renderBlock(block: string, i: number): React.ReactNode {
  const trimmed = block.trim();

  if (trimmed.startsWith("```")) {
    const lines = trimmed.split("\n");
    const lang = lines[0].replace("```", "").trim().toLowerCase();
    const closed = lines.length > 1 && lines[lines.length - 1].trim().startsWith("```");
    const code = lines.slice(1, closed ? -1 : undefined).join("\n");
    if (!lang && isEndpointList(code)) return <EndpointList key={i} code={code} />;
    return <CodeBlock key={i} lang={lang} code={code} />;
  }

  if (trimmed.startsWith(":::cards")) {
    return <CardGroup key={i} block={trimmed} />;
  }

  const h = trimmed.match(/^(#{2,3})\s+(.+)$/);
  if (h && !trimmed.includes("\n")) {
    const level = h[1].length;
    const text = h[2];
    const id = headingId(text);
    const Tag = level === 2 ? "h2" : "h3";
    return (
      <Tag
        key={i}
        id={id}
        className={cn(
          "group relative scroll-mt-28 font-semibold text-foreground",
          level === 2 ? "!mt-10 text-[24px] leading-8 tracking-[-0.025em]" : "!mt-8 text-[20px] leading-7 tracking-[-0.02em]",
        )}
      >
        <a
          href={`#${id}`}
          aria-label="Link to this section"
          className="absolute -left-8 top-1/2 hidden h-6 w-6 -translate-y-1/2 items-center justify-center rounded-md border border-foreground/10 text-muted-foreground opacity-0 transition-opacity hover:text-foreground group-hover:opacity-100 sm:flex"
        >
          <Hash className="h-3.5 w-3.5" />
        </a>
        <InlineMarkdown text={text} />
      </Tag>
    );
  }

  if (trimmed.startsWith(">")) {
    let text = trimmed.replace(/^>\s?/gm, "");
    const marker = text.match(/^\[!(\w+)\]\s*\n?/);
    const kind = (marker?.[1] || "NOTE").toUpperCase();
    if (marker) text = text.slice(marker[0].length);
    const c = CALLOUTS[kind] ?? CALLOUTS.NOTE;
    const Icon = c.icon;
    return (
      <div key={i} className={cn("flex gap-3 rounded-2xl border px-5 py-4 text-[15px] leading-6", c.box)}>
        <Icon className={cn("mt-[3px] h-4 w-4 shrink-0", c.iconC)} />
        <div className={cn("min-w-0", c.text)}>
          <InlineMarkdown text={text} />
        </div>
      </div>
    );
  }

  if (trimmed.startsWith("|") && trimmed.includes("---")) {
    const rows = trimmed.split("\n").filter((r) => !/^\|[\s:|-]+\|$/.test(r.trim()));
    const cells = (r: string) => r.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim());
    const headers = cells(rows[0] ?? "");
    const body = rows.slice(1).map(cells);
    return (
      <div key={i} className="docs-scroll max-w-full overflow-x-auto rounded-[10px] border border-foreground/[0.08] bg-card">
        <table className="w-full border-collapse text-left text-[14px] leading-5">
          <thead>
            <tr className="border-b border-foreground/[0.08]">
              {headers.map((hd, j) => (
                <th key={j} className="whitespace-nowrap px-4 py-2.5 text-[13px] font-semibold text-foreground">
                  <InlineMarkdown text={hd} />
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {body.map((row, j) => (
              <tr key={j} className="border-b border-foreground/[0.06] last:border-0">
                {row.map((cell, k) => (
                  <td key={k} className="px-4 py-3 align-top text-foreground/80">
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

  if (/^(\d+\.|-)\s/.test(trimmed)) {
    const items = trimmed.split("\n").filter(Boolean);
    const ordered = /^\d+\./.test(items[0] ?? "");
    const Tag = ordered ? "ol" : "ul";
    return (
      <Tag
        key={i}
        className={cn(
          "space-y-2 pl-6",
          ordered ? "list-decimal marker:text-muted-foreground" : "list-disc marker:text-foreground/30",
        )}
      >
        {items.map((item, j) => (
          <li key={j} className="pl-1">
            <InlineMarkdown text={item.replace(/^(\d+\.|-)\s+/, "").trim()} />
          </li>
        ))}
      </Tag>
    );
  }

  return (
    <p key={i} className="break-words">
      <InlineMarkdown text={trimmed} />
    </p>
  );
}

// `:::cards 2|3` with lines `- [icon] [Title](/docs/x) Description` → card grid.
function CardGroup({ block }: { block: string }) {
  const base = useDocsBase();
  const lines = block.split("\n");
  const cols = lines[0].match(/(\d)/)?.[1] === "2" ? 2 : 3;
  const cards = lines
    .slice(1)
    .map((l) => l.trim().match(/^-\s+(?:([a-z-]+)\s+)?\[([^\]]+)\]\(([^)]+)\)\s*(.*)$/))
    .filter((m): m is RegExpMatchArray => !!m)
    .map((m) => ({ icon: m[1], title: m[2], href: docHref(m[3], base), desc: m[4] }));
  return (
    <div className={cn("!mt-6 grid gap-4 sm:grid-cols-2", cols === 3 && "lg:grid-cols-3")}>
      {cards.map((c) => {
        const Icon = c.icon ? ICONS[c.icon] : undefined;
        return (
          <Link
            key={c.href + c.title}
            href={c.href}
            className="group flex flex-col rounded-2xl border border-foreground/10 bg-card p-6 transition-colors hover:border-brand/50 dark:border-white/[0.14]"
          >
            {Icon && <Icon className="mb-4 h-6 w-6 text-brand" strokeWidth={1.75} />}
            <span className="text-[16px] font-semibold leading-6 text-foreground">{c.title}</span>
            <span className="mt-1 text-[15px] leading-6 text-muted-foreground">{c.desc}</span>
          </Link>
        );
      })}
    </div>
  );
}

// ── Code ─────────────────────────────────────────────────────────────────────

const METHOD_RE = /^(GET|POST|PUT|PATCH|DELETE|WS|GET\/POST)\s+(\S+)(.*)$/;

function isEndpointList(code: string): boolean {
  const lines = code.split("\n").filter((l) => l.trim());
  return lines.length > 0 && lines.every((l) => METHOD_RE.test(l.trim()));
}

const METHOD_STYLE: Record<string, string> = {
  GET: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-400",
  POST: "bg-sky-500/10 text-sky-700 dark:text-sky-400",
  PUT: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
  PATCH: "bg-amber-500/10 text-amber-700 dark:text-amber-400",
  DELETE: "bg-red-500/10 text-red-700 dark:text-red-400",
  WS: "bg-violet-500/10 text-violet-700 dark:text-violet-400",
};

// Mintlify-style endpoint rows: a coloured method badge and the path.
function EndpointList({ code }: { code: string }) {
  const rows = code
    .split("\n")
    .map((l) => l.trim().match(METHOD_RE))
    .filter((m): m is RegExpMatchArray => !!m);
  return (
    <div className="divide-y divide-foreground/[0.06] overflow-hidden rounded-2xl border border-foreground/10 bg-card dark:border-white/[0.14]">
      {rows.map((m, j) => (
        <div key={j} className="flex items-center gap-3 px-4 py-3">
          <span className={cn("shrink-0 rounded-md px-1.5 py-0.5 font-mono text-[11.5px] font-bold", METHOD_STYLE[m[1].split("/")[0]] ?? METHOD_STYLE.GET)}>
            {m[1]}
          </span>
          <code className="min-w-0 break-all font-mono text-[13.5px] text-foreground">
            {m[2].split(/(\{[^}]+\}|:[a-z_]+)/i).map((part, k) =>
              /^(\{[^}]+\}|:[a-z_]+)$/i.test(part) ? (
                <span key={k} className="text-brand">{part}</span>
              ) : (
                part
              ),
            )}
          </code>
          {m[3].trim() && <span className="ml-auto hidden truncate text-[13px] text-muted-foreground sm:block">{m[3].trim().replace(/^[—–-]\s*/, "")}</span>}
        </div>
      ))}
    </div>
  );
}

function CodeBlock({ lang, code }: { lang: string; code: string }) {
  const [copied, setCopied] = useState(false);
  const lines = useMemo(() => highlight(code, lang), [code, lang]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {}
  };

  return (
    <div className="docs-code group relative max-w-full overflow-hidden rounded-2xl border border-black/10 bg-white dark:border-white/[0.14] dark:bg-card">
      <button
        type="button"
        onClick={copy}
        aria-label={copied ? "Copied" : "Copy code"}
        className="absolute right-3 top-3 z-10 flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-foreground/[0.06] hover:text-foreground"
      >
        {copied ? <Check className="h-4 w-4 text-brand" /> : <Clipboard className="h-4 w-4" />}
      </button>
      <pre className="docs-scroll overflow-x-auto py-3.5 pl-4 pr-12 text-[13.5px] leading-6">
        <code className="font-mono">
          {lines.map((toks, li) => (
            <span key={li} className="block min-h-6">
              {toks.map((t, ti) => (t.c ? <span key={ti} className={t.c}>{t.t}</span> : t.t))}
            </span>
          ))}
        </code>
      </pre>
    </div>
  );
}

type Tok = { t: string; c?: string };

const JS_KW = new Set(
  "import from export default const let var function return await async new if else for while of in class extends try catch finally throw typeof instanceof interface type as void delete switch case break continue yield".split(" "),
);
const PY_KW = new Set(
  "import from def return await async if elif else for while in class try except finally raise with as lambda not and or is pass yield global nonlocal assert del".split(" "),
);
const LITERALS = new Set(["true", "false", "null", "undefined", "None", "True", "False", "this", "self"]);

/** Small, dependency-free highlighter for the languages the docs use. */
function highlight(code: string, lang: string): Tok[][] {
  const l = lang.toLowerCase();
  const lines = code.split("\n");
  if (["bash", "sh", "shell", "zsh", "console", "terminal"].includes(l)) return highlightShell(lines);
  if (["js", "javascript", "ts", "typescript", "jsx", "tsx"].includes(l)) return lines.map((ln) => highlightGeneric(ln, JS_KW, "//"));
  if (["py", "python"].includes(l)) return lines.map((ln) => highlightGeneric(ln, PY_KW, "#"));
  if (l === "json") return lines.map((ln) => highlightGeneric(ln, new Set(), "", true));
  if (["yaml", "yml", "toml", "env", "dockerfile"].includes(l)) return lines.map(highlightYaml);
  if (!l) return lines.map(highlightPlain);
  return lines.map((ln) => [{ t: ln }]);
}

function highlightShell(lines: string[]): Tok[][] {
  let continued = false;
  return lines.map((line) => {
    const out: Tok[] = [];
    let expectCmd = !continued;
    const re = /(\s+)|("(?:\\.|[^"\\])*"?|'[^']*'?)|(#.*$)|(&&|\|\||[|;])|(\\$)|([^\s|;"'&]+)/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(line))) {
      const [tok, ws, str, comment, op, cont, word] = m;
      if (ws) out.push({ t: tok });
      else if (str) out.push({ t: tok, c: "tk-str" });
      else if (comment) out.push({ t: tok, c: "tk-c" });
      else if (op) {
        out.push({ t: tok, c: "tk-dim" });
        expectCmd = true;
      } else if (cont) out.push({ t: tok, c: "tk-dim" });
      else if (word) {
        if (expectCmd && /^[A-Z_][A-Z0-9_]*=/.test(word)) out.push({ t: word, c: "tk-var" });
        else if (expectCmd && word === "$") out.push({ t: word, c: "tk-dim" });
        else if (expectCmd) {
          out.push({ t: word, c: "tk-cmd" });
          expectCmd = word === "sudo";
        } else if (word.startsWith("-")) out.push({ t: word, c: "tk-flag" });
        else if (word.startsWith("$")) out.push({ t: word, c: "tk-var" });
        else out.push({ t: word, c: "tk-str" });
      } else {
        // Stray character (e.g. a lone `&`): emit it and move on.
        out.push({ t: tok });
      }
      if (!tok) re.lastIndex++;
    }
    continued = /\\\s*$/.test(line);
    return out;
  });
}

function highlightGeneric(line: string, keywords: Set<string>, comment: string, json = false): Tok[] {
  const out: Tok[] = [];
  const re = /(\/\/.*$|#.*$)|("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`)|(\b\d+(?:\.\d+)?\b)|([A-Za-z_$][\w$]*)|(\s+)|([\s\S])/g;
  let m: RegExpExecArray | null;
  while ((m = re.exec(line))) {
    const [tok, cmt, str, num, ident] = m;
    if (cmt) {
      if (comment && tok.startsWith(comment)) out.push({ t: tok, c: "tk-c" });
      else {
        // Not a comment in this language (e.g. `#` in JS): emit one char and rescan.
        out.push({ t: tok[0] });
        re.lastIndex = m.index + 1;
      }
    } else if (str) {
      const isKey = json && /^\s*:/.test(line.slice(m.index + tok.length));
      out.push({ t: tok, c: isKey ? "tk-prop" : "tk-str" });
    } else if (num) out.push({ t: tok, c: "tk-num" });
    else if (ident) {
      const after = line.slice(m.index + tok.length);
      const before = line.slice(0, m.index);
      if (keywords.has(tok)) out.push({ t: tok, c: "tk-kw" });
      else if (LITERALS.has(tok)) out.push({ t: tok, c: "tk-const" });
      else if (/^\s*\(/.test(after)) out.push({ t: tok, c: "tk-fn" });
      else if (/\.\s*$/.test(before)) out.push({ t: tok, c: "tk-prop" });
      else if (/^[A-Z]/.test(tok)) out.push({ t: tok, c: "tk-type" });
      else if (/^\s*:/.test(after) && !json) out.push({ t: tok, c: "tk-prop" });
      else out.push({ t: tok });
    } else out.push({ t: tok });
  }
  return out;
}

function highlightYaml(line: string): Tok[] {
  const c = line.match(/^(\s*)(#.*)$/);
  if (c) return [{ t: c[1] }, { t: c[2], c: "tk-c" }];
  const kv = line.match(/^(\s*-?\s*)([\w.-]+)(\s*[:=])(.*)$/);
  if (kv) return [{ t: kv[1] }, { t: kv[2], c: "tk-prop" }, { t: kv[3], c: "tk-dim" }, { t: kv[4], c: kv[4].trim() ? "tk-str" : undefined }];
  return [{ t: line }];
}

// Untagged blocks: HTTP headers ("Name: value") and URLs get light colour;
// terminal output and diagrams stay plain.
function highlightPlain(line: string): Tok[] {
  const hdr = line.match(/^([A-Za-z][\w-]*)(:\s)(.*)$/);
  if (hdr && !/^https?$/i.test(hdr[1])) return [{ t: hdr[1], c: "tk-prop" }, { t: hdr[2] }, { t: hdr[3], c: "tk-str" }];
  if (/^\s*(https?|wss?|tcp):\/\/\S+\s*$/.test(line)) return [{ t: line, c: "tk-str" }];
  return [{ t: line }];
}

// ── Inline ───────────────────────────────────────────────────────────────────

function InlineMarkdown({ text }: { text: string }) {
  const base = useDocsBase();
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
          <InlineMarkdown text={first.match[1]} />
        </strong>,
      );
    } else if (first.type === "code") {
      parts.push(
        <code
          key={key++}
          className="break-words rounded-md border border-foreground/[0.08] bg-foreground/[0.05] px-[0.4em] py-[0.15em] font-mono text-[0.85em] font-medium text-foreground"
        >
          {first.match[1]}
        </code>,
      );
    } else {
      const href = docHref(first.match[2], base);
      const external = /^(https?:|mailto:)/.test(href);
      const cls =
        "font-semibold text-foreground border-b border-brand/70 transition-colors hover:border-brand hover:text-brand";
      parts.push(
        external ? (
          <a key={key++} href={href} className={cls} {...(href.startsWith("http") ? { target: "_blank", rel: "noopener" } : {})}>
            {first.match[1]}
          </a>
        ) : (
          <Link key={key++} href={href} className={cls}>
            {first.match[1]}
          </Link>
        ),
      );
    }

    remaining = remaining.slice(first.index + first.match[0].length);
  }

  return <>{parts}</>;
}
