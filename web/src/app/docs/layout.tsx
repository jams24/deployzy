import { headers } from "next/headers";
import { DocsBaseProvider } from "@/components/docs/docs-base";

// When the docs are served on docs.deployzy.com, a host-scoped next.config
// rewrite maps the whole host under /docs, so in-page links must omit the /docs
// prefix. Detect the host here (SSR-accurate via the Host header) and hand the
// right base down, so both the server render and the client router produce the
// same clean URLs.
export default async function DocsLayout({ children }: { children: React.ReactNode }) {
  const host = (await headers()).get("host") ?? "";
  const onDocsHost = host.split(":")[0].toLowerCase().startsWith("docs.");
  return <DocsBaseProvider base={onDocsHost ? "" : "/docs"}>{children}</DocsBaseProvider>;
}
