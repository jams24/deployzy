"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { api } from "@/lib/api";
import { onWrongAppHost } from "@/lib/canonical-host";
import { TerminalWindowIcon } from "@phosphor-icons/react";

export function AuthGuard({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const [checked, setChecked] = useState(false);
  const [authed, setAuthed] = useState(false);

  useEffect(() => {
    // On the root domain the layout is about to move us to app.deployzy.com
    // with the full URL. This effect runs first (child before parent), so
    // bouncing to /sign-in here used to drop the path and query — that's what
    // lost the GitHub connect callback and email deep links.
    if (onWrongAppHost()) return;

    // Come back to the page the user asked for after signing in.
    const here = window.location.pathname + window.location.search;
    const toSignIn = here && here !== "/" ? `/sign-in?redirect=${encodeURIComponent(here)}` : "/sign-in";

    const token = api.getToken();
    if (!token) {
      router.replace(toSignIn);
      return;
    }

    // Verify the token is still valid
    api.getMe()
      .then(() => {
        setAuthed(true);
        setChecked(true);
      })
      .catch(() => {
        api.setToken(null);
        router.replace(toSignIn);
      });
  }, [router]);

  if (!checked || !authed) {
    return (
      <div className="flex h-screen items-center justify-center">
        <div className="flex items-center gap-3 text-muted-foreground">
          <img src="/logo-tile.png" alt="Deployzy" className="h-8 w-8 rounded-lg animate-pulse" />
          <span className="text-sm">Loading...</span>
        </div>
      </div>
    );
  }

  return <>{children}</>;
}
