import { headers } from "next/headers";
import { Inter } from "next/font/google";
import { DocsBaseProvider } from "@/components/docs/docs-base";

// The docs read in Inter (as Brimble/Mintlify docs do). next/font scopes it to
// this subtree, so the marketing site and dashboard keep Geist.
const inter = Inter({ subsets: ["latin"], variable: "--font-docs", display: "swap" });

// On docs.deployzy.com the docs are served at the root (clean URLs), so in-page
// links drop the /docs prefix. On deployzy.com/docs they keep it.
export default async function DocsLayout({ children }: { children: React.ReactNode }) {
  const host = (await headers()).get("host") ?? "";
  const onDocsHost = host.split(":")[0].toLowerCase().startsWith("docs.");
  return (
    <DocsBaseProvider base={onDocsHost ? "" : "/docs"}>
      {/* #docs-root also hosts portals (search) so they inherit the docs font. */}
      <div id="docs-root" className={`${inter.variable} docs-root min-h-screen bg-background text-foreground`}>
        {children}
      </div>
    </DocsBaseProvider>
  );
}
