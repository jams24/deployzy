"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useRouter } from "next/navigation";
import { useTheme } from "next-themes";
import {
  BookOpenTextIcon, CaretRightIcon, CreditCardIcon, DesktopIcon, GearSixIcon, KeyIcon, LifebuoyIcon,
  LightningIcon, MoonIcon, SignOutIcon, SunIcon, XIcon,
} from "@phosphor-icons/react";
import { api } from "@/lib/api";
import { initials, useSession } from "@/lib/use-me";
import { openReportProblem } from "@/components/dashboard/report-problem";
import { cn } from "@/lib/utils";

// Account menu behind the topbar avatar: who you are, your plan (with the
// Upgrade path front and centre for free accounts), and the account links.
// A dropdown on desktop, a bottom sheet on phones. Portalled to <body> because
// the topbar's backdrop-filter would otherwise trap a fixed sheet inside it.

const PLAN_LABEL: Record<string, string> = { free: "Free", hobby: "Hobby", pro: "Pro", team: "Team" };
const DOCS = process.env.NEXT_PUBLIC_DOCS_URL || "/docs";

export function AccountMenu() {
  const { me, isAdmin } = useSession();
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node;
      if (panelRef.current?.contains(t) || btnRef.current?.contains(t)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-label="Account menu"
        aria-haspopup="menu"
        aria-expanded={open}
        title={me?.email}
        className="ml-0.5 flex h-8 w-8 items-center justify-center rounded-full bg-foreground text-[11.5px] font-bold text-background ring-1 ring-border transition-shadow hover:ring-2 hover:ring-brand/50"
      >
        {initials(me?.name || me?.email || "")}
      </button>
      {/* open only flips on a click, so this never renders during SSR */}
      {open && createPortal(
        <MenuPanel panelRef={panelRef} plan={isAdmin ? "admin" : me?.plan || "free"} name={me?.name || ""} email={me?.email || ""} onClose={() => setOpen(false)} />,
        document.body,
      )}
    </>
  );
}

function MenuPanel({
  panelRef, plan, name, email, onClose,
}: {
  panelRef: React.RefObject<HTMLDivElement | null>; plan: string; name: string; email: string; onClose: () => void;
}) {
  const router = useRouter();
  const { theme, setTheme } = useTheme();
  const free = plan === "free";

  // Lock page scroll while the phone sheet is up.
  useEffect(() => {
    if (window.matchMedia("(min-width: 768px)").matches) return;
    const prev = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => { document.body.style.overflow = prev; };
  }, []);

  const row = "flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-[14px] text-foreground/90 transition-colors hover:bg-foreground/[0.05] md:py-2 md:text-[13.5px]";
  const links = [
    { href: "/billing", icon: CreditCardIcon, label: "Billing & usage" },
    { href: "/settings", icon: GearSixIcon, label: "Settings" },
    { href: "/api-keys", icon: KeyIcon, label: "API keys" },
  ];

  return (
    <div className="fixed inset-0 z-[70] md:pointer-events-none" role="dialog" aria-modal="true" aria-label="Account">
      {/* Phone backdrop */}
      <button type="button" aria-label="Close" onClick={onClose} className="absolute inset-0 bg-black/45 backdrop-blur-[2px] animate-[dz-fade_160ms_ease-out] md:hidden" />
      <div
        ref={panelRef}
        className={cn(
          "absolute inset-x-0 bottom-0 max-h-[88dvh] overflow-y-auto rounded-t-3xl border-t border-[var(--dz-hairline)] bg-background p-3 pb-[max(1rem,env(safe-area-inset-bottom))] shadow-2xl animate-[dz-pop_200ms_cubic-bezier(0.2,0.8,0.2,1)]",
          "md:pointer-events-auto md:inset-x-auto md:bottom-auto md:right-4 md:top-[60px] md:w-[320px] md:rounded-2xl md:border md:p-2 md:pb-2",
        )}
      >
        <span className="mx-auto mb-2 block h-1 w-10 rounded-full bg-foreground/15 md:hidden" aria-hidden />

        {/* Who */}
        <div className="flex items-center gap-3 px-3 py-2.5">
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-foreground text-[13px] font-bold text-background">
            {initials(name || email)}
          </span>
          <div className="min-w-0 flex-1">
            <p className="truncate text-[14.5px] font-semibold leading-tight">{name || "Your account"}</p>
            <p className="truncate text-[12.5px] text-muted-foreground">{email}</p>
          </div>
          <button type="button" onClick={onClose} aria-label="Close" className="flex h-8 w-8 items-center justify-center rounded-full text-muted-foreground hover:bg-foreground/[0.06] md:hidden">
            <XIcon className="h-4 w-4" />
          </button>
        </div>

        {/* Plan */}
        <div className="mx-1 mb-2 rounded-2xl border border-[var(--dz-hairline)] bg-foreground/[0.02] p-3.5">
          <div className="flex items-center justify-between">
            <span className="text-[12.5px] text-muted-foreground">Current plan</span>
            <span className="rounded-full bg-brand/[0.12] px-2 py-0.5 text-[12px] font-semibold text-[var(--dz-green-strong)] dark:text-brand">
              {plan === "admin" ? "Admin" : PLAN_LABEL[plan] ?? plan}
            </span>
          </div>
          {free ? (
            <>
              <p className="mt-2.5 text-[13px] leading-snug text-foreground/85">
                Get more projects, private repos, the web terminal, sandboxes and higher limits.
              </p>
              <Link href="/billing?tab=plans" onClick={onClose} className="pill pill-launch pill-sm mt-3 w-full justify-center">
                <LightningIcon weight="fill" className="h-4 w-4" /> Upgrade plan
              </Link>
            </>
          ) : plan !== "admin" ? (
            <Link href="/billing?tab=plans" onClick={onClose} className="mt-2.5 flex items-center justify-between text-[13px] font-medium text-foreground/85 hover:text-foreground">
              Change or manage plan <CaretRightIcon className="h-3.5 w-3.5" />
            </Link>
          ) : null}
        </div>

        {/* Links */}
        <nav className="space-y-px px-1">
          {links.map((l) => (
            <Link key={l.href} href={l.href} onClick={onClose} className={row}>
              <l.icon weight="duotone" className="dz-ico h-[18px] w-[18px] text-muted-foreground" /> {l.label}
            </Link>
          ))}
          <a href={DOCS} target="_blank" rel="noopener" onClick={onClose} className={row}>
            <BookOpenTextIcon weight="duotone" className="dz-ico h-[18px] w-[18px] text-muted-foreground" /> Docs
          </a>
          <button type="button" onClick={() => { onClose(); openReportProblem(); }} className={row}>
            <LifebuoyIcon weight="duotone" className="dz-ico h-[18px] w-[18px] text-muted-foreground" /> Report a problem
          </button>
        </nav>

        {/* Theme */}
        <div className="mx-1 mt-2 flex items-center justify-between rounded-xl px-3 py-2">
          <span className="text-[13.5px] text-foreground/90">Theme</span>
          <div className="inline-flex rounded-lg bg-foreground/[0.05] p-0.5">
            {[
              { v: "system", icon: DesktopIcon, label: "System" },
              { v: "light", icon: SunIcon, label: "Light" },
              { v: "dark", icon: MoonIcon, label: "Dark" },
            ].map((t) => (
              <button key={t.v} type="button" onClick={() => setTheme(t.v)} aria-label={t.label} title={t.label}
                className={cn("flex h-7 w-8 items-center justify-center rounded-md transition-colors",
                  theme === t.v ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground")}>
                <t.icon className="h-4 w-4" />
              </button>
            ))}
          </div>
        </div>

        <div className="mx-1 mt-1 border-t border-[var(--dz-hairline)] pt-1">
          <button
            type="button"
            onClick={() => { api.logout(); onClose(); router.push("/sign-in"); }}
            className={cn(row, "text-muted-foreground")}
          >
            <SignOutIcon weight="duotone" className="dz-ico h-[18px] w-[18px]" /> Sign out
          </button>
        </div>
      </div>
    </div>
  );
}
