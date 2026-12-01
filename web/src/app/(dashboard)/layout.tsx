"use client";

import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import { usePathname } from "next/navigation";
import { AnimatePresence, motion } from "framer-motion";
import { SWRConfig } from "swr";
import { BookOpenTextIcon, CaretDownIcon, DatabaseIcon, GlobeHemisphereWestIcon, IconContext, LightningIcon, ListIcon, MagnifyingGlassIcon, PlusIcon, RocketLaunchIcon, SparkleIcon, SquaresFourIcon } from "@phosphor-icons/react";
import { UpgradeDialogHost } from "@/components/upgrade-dialog";
import { AuthGuard } from "@/components/dashboard/auth-guard";
import { AnnouncementBanner } from "@/components/dashboard/announcement-banner";
import { NotificationBell } from "@/components/dashboard/notification-bell";
import { ReportProblem } from "@/components/dashboard/report-problem";
import { AccountMenu } from "@/components/dashboard/account-menu";
import { useCanonicalAppHost } from "@/lib/canonical-host";
import { Sidebar } from "@/components/dashboard/sidebar";
import { ThemeToggle } from "@/components/theme-toggle";
import { CommandMenu, openCommandMenu } from "@/components/dashboard/command-menu";
import { MobileDrawer, MobileTabBar, showsTabBar } from "@/components/dashboard/mobile-nav";
import { pageTitle } from "@/components/dashboard/nav-config";
import { useModKey, useSession } from "@/lib/use-me";
import { swrConfig } from "@/lib/swr";
import { OnboardingProvider } from "@/lib/onboarding";
import { ProductTour } from "@/components/onboarding/product-tour";
import { SetupChecklist } from "@/components/onboarding/setup-checklist";

// Dashboard shell: sidebar on desktop; topbar + bottom tab bar + drawer on
// phones; ⌘K command menu everywhere. Decoration is pointer-events-none and
// built from theme tokens so light and dark both stay clean.

const iconBtn =
  "flex h-9 w-9 items-center justify-center rounded-xl text-muted-foreground transition-colors hover:bg-foreground/[0.05] hover:text-foreground";

// Create shortcuts behind the topbar split-button — each lands on a real flow.
const CREATE_ITEMS = [
  { href: "/new", icon: RocketLaunchIcon, title: "Deploy a project", desc: "Repo, folder or Docker image" },
  { href: "/new/template", icon: SquaresFourIcon, title: "From a template", desc: "n8n, Ghost, Uptime Kuma…" },
  { href: "/new?type=database", icon: DatabaseIcon, title: "New database", desc: "Postgres, Redis, Mongo, MySQL" },
  { href: "/agent", icon: SparkleIcon, title: "Build with Agent", desc: "Describe it in plain English" },
  { href: "/domains", icon: GlobeHemisphereWestIcon, title: "Add a domain", desc: "Serve on your own domain" },
] as const;

// Our take on Brimble's topbar Create control: an ink split-button — the left
// half deploys, the caret opens shortcuts to the specific create flows.
function CreateMenu() {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => { if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false); };
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("mousedown", onDoc);
    document.addEventListener("keydown", onKey);
    return () => { document.removeEventListener("mousedown", onDoc); document.removeEventListener("keydown", onKey); };
  }, [open]);
  return (
    <div ref={ref} className="relative ml-0.5">
      <div className="flex items-center">
        <Link href="/new" aria-label="Create new" className="pill pill-new !rounded-r-none !pr-2.5">
          <PlusIcon className="h-4 w-4" weight="regular" />
          <span className="hidden sm:inline">New</span>
        </Link>
        <button
          type="button"
          onClick={() => setOpen((o) => !o)}
          aria-label="More create options"
          aria-expanded={open}
          className="pill pill-new !rounded-l-none !px-1.5 border-l border-white/15 dark:border-black/20"
        >
          <CaretDownIcon weight="bold" className={`h-3 w-3 transition-transform ${open ? "rotate-180" : ""}`} />
        </button>
      </div>
      <AnimatePresence>
        {open && (
          <motion.div
            initial={{ opacity: 0, y: -4, scale: 0.98 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -4, scale: 0.98 }}
            transition={{ duration: 0.16, ease: [0.16, 1, 0.3, 1] }}
            className="absolute right-0 top-[calc(100%+8px)] z-40 w-[250px] origin-top-right overflow-hidden rounded-[14px] border bg-popover p-1.5 shadow-[0_24px_60px_-20px_rgba(0,0,0,.4)]"
          >
            <p className="eyebrow px-2.5 pb-1 pt-1.5">Create</p>
            {CREATE_ITEMS.map((it) => (
              <Link
                key={it.title}
                href={it.href}
                onClick={() => setOpen(false)}
                className="group flex items-center gap-2.5 rounded-[10px] px-2.5 py-2 transition-colors hover:bg-muted"
              >
                <it.icon weight="duotone" className="dz-ico h-[18px] w-[18px] shrink-0 text-muted-foreground group-hover:text-foreground" />
                <span className="min-w-0">
                  <span className="block text-[13px] font-medium leading-tight">{it.title}</span>
                  <span className="block truncate text-[11.5px] text-muted-foreground">{it.desc}</span>
                </span>
              </Link>
            ))}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}

function Topbar({ onMenu }: { onMenu: () => void }) {
  const pathname = usePathname();
  const mod = useModKey();
  const { me, isAdmin } = useSession();

  return (
    <header className="frost sticky top-0 z-20 flex h-14 shrink-0 items-center gap-2 border-b border-[var(--dz-hairline)] px-3 sm:gap-3 sm:px-5">
      {/* Phones get "More" in the tab bar; full-height routes hide it, so the menu lives here. */}
      {!showsTabBar(pathname) && (
        <button type="button" onClick={onMenu} aria-label="Open menu" className={`${iconBtn} md:hidden`}>
          <ListIcon className="h-[18px] w-[18px]" />
        </button>
      )}
      <Link href="/overview" aria-label="Deployzy home" className="shrink-0 md:hidden">
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src="/logo-mark.png" alt="" className="h-7 w-7 rounded-lg" />
      </Link>

      <span className="min-w-0 flex-1 truncate pl-1.5 text-[15px] font-semibold tracking-tight text-foreground md:pl-0">{pageTitle(pathname)}</span>

      <button
        type="button"
        onClick={openCommandMenu}
        className="hidden h-9 w-[clamp(200px,24vw,300px)] items-center gap-2 rounded-xl border border-[var(--dz-hairline)] bg-background/70 px-3 text-[13.5px] text-muted-foreground transition-colors hover:border-foreground/15 hover:text-foreground md:flex dark:bg-white/[0.03]"
      >
        <MagnifyingGlassIcon className="h-3.5 w-3.5" />
        <span className="flex-1 text-left">Search or jump to…</span>
        <kbd className="rounded-md border px-1.5 font-mono text-[11px]">{mod}K</kbd>
      </button>

      <div className="flex items-center gap-0.5 sm:gap-1">
        <button type="button" onClick={openCommandMenu} aria-label="Search" className={`${iconBtn} md:hidden`}>
          <MagnifyingGlassIcon className="h-[18px] w-[18px]" />
        </button>
        <a href={process.env.NEXT_PUBLIC_DOCS_URL || "/docs"} target="_blank" rel="noopener" className={`${iconBtn} hidden w-auto gap-1.5 px-2.5 text-[13.5px] lg:flex`}>
          <BookOpenTextIcon className="h-4 w-4" />
          Docs
        </a>

        {/* Free accounts: a permanent, visible way to upgrade (phones too). */}
        {me && !isAdmin && (me.plan || "free") === "free" && (
          <Link href="/billing?tab=plans" className="pill pill-launch pill-sm mr-0.5 !h-8 !gap-1 !px-2.5 text-[13px]" title="See plans and upgrade">
            <LightningIcon weight="fill" className="h-3.5 w-3.5" />
            Upgrade
          </Link>
        )}

        {/* Primary create action — split-button with create shortcuts */}
        <CreateMenu />

        <ReportProblem className="hidden sm:flex" />
        <NotificationBell />
        <span className="hidden sm:block"><ThemeToggle /></span>
        <AccountMenu />
      </div>
    </header>
  );
}

// Every Phosphor icon in the app defaults to duotone: an outline plus a soft
// fill, which `.dz-ico` / `.dz-ico-on` in globals.css can recolour.
const ICONS = { weight: "duotone" as const };

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  const [drawerOpen, setDrawerOpen] = useState(false);
  // Dashboard is canonical on app.deployzy.com — move any root-domain landing there.
  const wrongHost = useCanonicalAppHost();

  // The app's calmer type scale (globals.css) applies under html.dz-app, so
  // sheets and menus portalled to <body> get it too.
  useEffect(() => {
    document.documentElement.classList.add("dz-app");
    return () => document.documentElement.classList.remove("dz-app");
  }, []);

  const openDrawer = useCallback(() => setDrawerOpen(true), []);
  const closeDrawer = useCallback(() => setDrawerOpen(false), []);
  // The admin console brings its own section rail, so on wide screens the
  // dashboard sidebar steps aside and the console gets the full width.
  const pathname = usePathname();
  const adminConsole = pathname === "/admin";

  if (wrongHost) {
    return <div className="flex h-[100dvh] items-center justify-center bg-background text-[13.5px] text-muted-foreground">Redirecting…</div>;
  }

  return (
    <AuthGuard>
      <SWRConfig value={swrConfig}>
      <IconContext.Provider value={ICONS}>
      <OnboardingProvider>
      <div className="flex h-[100dvh] overflow-hidden bg-background">
        <Sidebar className={adminConsole ? "hidden md:flex lg:hidden" : "hidden md:flex"} />
        <MobileDrawer open={drawerOpen} onClose={closeDrawer} />

        <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[oklch(0.982_0_0)] dark:bg-transparent">
          <Topbar onMenu={openDrawer} />
          <AnnouncementBanner />
          <main className="relative flex-1 overflow-y-auto overscroll-contain">
            <div aria-hidden className="pointer-events-none absolute inset-x-0 top-0 h-80 overflow-hidden">
              <div className="animate-aurora-a absolute -top-40 left-1/2 h-72 w-[720px] -translate-x-1/2 rounded-full bg-brand/[0.06] blur-[120px]" />
              <div className="animate-aurora-b absolute -top-24 right-[8%] h-48 w-[420px] rounded-full bg-brand-cyan/[0.045] blur-[110px]" />
            </div>

            <div className={`relative mx-auto px-4 py-6 sm:px-6 sm:py-8 ${adminConsole ? "max-w-[1720px]" : "max-w-6xl lg:px-8"}`}>{children}</div>
            <UpgradeDialogHost />
          </main>
          <MobileTabBar onMore={openDrawer} />
        </div>

        <CommandMenu />
        <ProductTour />
        <SetupChecklist />
      </div>
      </OnboardingProvider>
      </IconContext.Provider>
      </SWRConfig>
    </AuthGuard>
  );
}
