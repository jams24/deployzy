"use client";

import { createContext, useContext } from "react";

// Doc links are prefixed with this. "" when the docs are served on their own
// host (docs.deployzy.com) — a next.config rewrite maps /<slug> → /docs/<slug>,
// so links must be clean. "/docs" when served under deployzy.com/docs. The docs
// server layout sets it from the request Host header, so SSR and client agree
// (no hydration mismatch, unlike reading window.location in render).
const DocsBaseContext = createContext<string>("/docs");

export function DocsBaseProvider({ base, children }: { base: string; children: React.ReactNode }) {
  return <DocsBaseContext.Provider value={base}>{children}</DocsBaseContext.Provider>;
}

export function useDocsBase() {
  return useContext(DocsBaseContext);
}
