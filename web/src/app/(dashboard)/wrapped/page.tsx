"use client";

import { useCallback, useMemo } from "react";
import { useRouter } from "next/navigation";
import { WrappedStory } from "@/components/wrapped/story";
import { useApi } from "@/lib/swr";
import type { Wrapped } from "@/lib/wrapped";

export default function WrappedPage() {
  const router = useRouter();
  const key = useMemo(() => {
    const tz = typeof Intl !== "undefined" ? Intl.DateTimeFormat().resolvedOptions().timeZone : "";
    return `/api/v1/wrapped?year=2026${tz ? `&tz=${encodeURIComponent(tz)}` : ""}`;
  }, []);
  const { data, error } = useApi<Wrapped>(key, { revalidateOnFocus: false });
  const close = useCallback(() => {
    if (window.history.length > 1) router.back();
    else router.push("/overview");
  }, [router]);
  return <WrappedStory data={data ?? null} error={error ? "Couldn't load your Wrapped right now. Try again in a minute." : undefined} onClose={close} />;
}
