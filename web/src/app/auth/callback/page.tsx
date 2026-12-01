"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { api } from "@/lib/api";
import { AFTER_LOGIN_KEY, StatusBadge, StatusScreen } from "@/components/auth/auth-shell";

function CallbackHandler() {
  const router = useRouter();
  const searchParams = useSearchParams();

  useEffect(() => {
    const token = searchParams.get("token");
    if (token) {
      api.setToken(token);
      // Don't leave the session token sitting in history.
      window.history.replaceState({}, "", "/auth/callback");
      let next = "/overview";
      try {
        const saved = sessionStorage.getItem(AFTER_LOGIN_KEY);
        sessionStorage.removeItem(AFTER_LOGIN_KEY);
        if (saved && saved.startsWith("/") && !saved.startsWith("//")) next = saved;
      } catch {}
      router.replace(next);
    } else {
      router.replace("/sign-in?error=Authentication failed");
    }
  }, [searchParams, router]);

  return null;
}

export default function AuthCallbackPage() {
  return (
    <StatusScreen badge={<StatusBadge tone="busy" />} title="Signing you in" subtitle="One moment while we open your dashboard.">
      <Suspense>
        <CallbackHandler />
      </Suspense>
    </StatusScreen>
  );
}
