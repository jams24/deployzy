"use client";

import useSWR, { type SWRConfiguration, type SWRResponse } from "swr";
import { API, headers } from "@/components/project/project-shared";

// One cache, shared across every dashboard page. The win: revisiting a page
// paints the last-known data instantly from this module-level cache, then
// revalidates in the background — no blank-and-spinner on every navigation.

export class ApiError extends Error {
  status: number;
  constructor(status: number, message?: string) {
    super(message || `HTTP ${status}`);
    this.status = status;
    this.name = "ApiError";
  }
}

// Single GET fetcher for all dashboard reads. Throws on non-2xx so SWR exposes
// an `error`; callers fall back with `data ?? []` so a failed call never blanks
// a page. Keyed by the request path, so the same path is deduped + shared.
export async function apiFetcher<T = unknown>(path: string): Promise<T> {
  const r = await fetch(`${API}${path}`, { headers: headers() });
  if (!r.ok) throw new ApiError(r.status);
  return (await r.json()) as T;
}

// App-wide SWR defaults (applied via <SWRConfig> in the dashboard layout):
// show cached data instantly, refresh on focus/reconnect, and never thrash on
// auth/not-found errors (those are terminal, not transient).
export const swrConfig: SWRConfiguration = {
  fetcher: apiFetcher,
  keepPreviousData: true,
  revalidateOnFocus: true,
  revalidateOnReconnect: true,
  dedupingInterval: 4000,
  errorRetryCount: 3,
  onErrorRetry: (err, _key, _cfg, revalidate, { retryCount }) => {
    const status = (err as ApiError)?.status;
    if (typeof status === "number" && status >= 400 && status < 500) return; // 401/403/404 won't fix on retry
    if (retryCount >= 3) return;
    setTimeout(() => revalidate({ retryCount }), 2000 * (retryCount + 1));
  },
};

// Thin wrapper so pages read cleanly:
//   const { data, isLoading } = useApi<Project[]>("/api/v1/projects");
// Pass `null` as the key to skip (conditional fetch). `data` is cached across
// navigations; `isLoading` is true only on a genuine first load (no cache yet).
export function useApi<T = unknown>(
  key: string | null,
  config?: SWRConfiguration<T>,
): SWRResponse<T, ApiError> {
  return useSWR<T, ApiError>(key, apiFetcher, config);
}
