/**
 * The dashboard is exported as static files and served by the orchestrator (`serve --web-dir web/out`),
 * so the UI and API share one origin. See design/build-roadmap.md, Plan 02.
 * @type {import('next').NextConfig}
 */
const nextConfig = {
  output: "export",
  trailingSlash: true,
  reactStrictMode: true,
  images: { unoptimized: true },
};

export default nextConfig;
