import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  output: "standalone",
  // Phosphor ships one module per icon; only load the ones we import.
  experimental: { optimizePackageImports: ["@phosphor-icons/react"] },
  async redirects() {
    return [
      // Self-hosting was retired when the platform source went private;
      // BYOC is the "run it on your own VPS" path now.
      { source: "/docs/guides/self-hosting", destination: "/docs/guides/byoc", permanent: true },
      { source: "/docs/self-hosting", destination: "/docs/guides/byoc", permanent: true },
      // Pricing lives on the home page (#pricing section), not a standalone
      // route. Redirect so old sitemap/backlink hits to /pricing resolve to the
      // homepage instead of 404ing into Next's noindex not-found page.
      { source: "/pricing", destination: "/#pricing", permanent: true },
    ];
  },
  // docs.deployzy.com hosts the docs with clean URLs (docs.deployzy.com/quickstart).
  // The whole host maps under the /docs route. Scoped by `has: host`, so it never
  // affects deployzy.com or app.deployzy.com routing.
  async rewrites() {
    const onDocs = { type: "host" as const, value: "docs.deployzy.com" };
    return {
      // Runs before the marketing "/" page is served, so the bare docs host
      // lands on the docs home instead of the landing page.
      beforeFiles: [
        { source: "/", has: [onDocs], destination: "/docs" },
      ],
      // Runs after static/_next are served (assets untouched). The identity rule
      // leaves already-/docs paths alone so deep links and refreshes don't
      // double-prefix; the catch-all maps everything else under /docs.
      afterFiles: [
        { source: "/docs/:path*", has: [onDocs], destination: "/docs/:path*" },
        { source: "/:path*", has: [onDocs], destination: "/docs/:path*" },
      ],
    };
  },
};

export default nextConfig;
