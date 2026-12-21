# GRID public site

This Next.js workspace exports nine pages to `apps/website/out`. It has no cluster credentials, runtime API client, telemetry service, dashboard imports, rewrites or server functions. All fonts and illustrations ship locally. The six-step network simulation is illustrative and supports manual navigation, pause and reduced motion.

The Workload Studio and Benchmarks images are lossless WebP copies of local GRID console test screenshots. Check any replacement captures for sensitive data before including them. The matrix timings come from [Phase 67 local results](../../docs/PROTOTYPE_3_STATE.md#local-results). They describe two individual warm-image observations on one computer with simulated worker profiles. Physical cluster verification remains pending.

## Preview locally

Use a current Node.js installation with support for JSON import attributes (Node 22.12+ or 24 recommended) and the root npm lockfile. From the repository root on a fresh checkout, run the following.

```powershell
npm ci
npm run lint:site
$env:GRID_SITE_DOWNLOADS = 'github'
npm run build:site
$env:GRID_TEST_CHROMIUM = 'C:\Program Files\Google\Chrome\Application\chrome.exe'
npm run test:site
npm run preview:site
```

Visit [the static preview](http://127.0.0.1:3100/). Stop it before running browser tests, which use the same loopback port. Playwright's installed Chromium can also be used by leaving `GRID_TEST_CHROMIUM` unset. For hot reload use `npm run dev:site`. The development server shows the pending-download view. Use the static build to test real downloads.

## Release files

Set `GRID_SITE_DOWNLOADS` for the build and browser tests to choose a mode.

| Mode | Behavior |
| --- | --- |
| `pending` | Public downloads await approval. Displays sizes and hashes without active installer links. The default for local checkouts. |
| `local` | Reads the eight approved filenames from `dist/windows/technical-preview/0.3.0/github/assets/`. Verifies size and SHA-256 against `assets.json` before and after writing to `out/files/`. Set explicitly for an isolated preview. |
| `github` | Checks the public GitHub release at build time. The build requires every reviewed asset URL, size and SHA-256 digest to match GitHub. No installers are copied. |

The v0.3.0 prerelease is published. Vercel builds on this branch default to `github` mode and still verify the current assets before rendering links. A build can explicitly select `pending` for review. The downloads page also links to v0.2.5. The GitHub mode refuses to build if the release or any reviewed asset is missing. Keep the local preview export separate from the public deployment. For another release, review the candidate independently and update `assets.json`, `release.json`, release descriptions and tests together.

## Vercel handoff

Deployment and GitHub publication are separate decisions. Both require explicit approval. Do not connect the repository to automatic deployments before approval. The site can be served as plain static files, with no hosted database or paid service dependency.

- Create a separate site project using `apps/website` as its root. Allow access to the parent workspace lockfile during build. Use the Other framework preset, Node 24, the repository’s npm workspace install, build command `npm run build` in the site directory and output directory `out`. The site’s `vercel.json` sets static output and response headers. Keep the dashboard and private GRID services outside this project.
- Use only public build settings. Leave `GRID_SITE_URL` unset for reviews. This disallows crawling. For the approved production build, set it to the public HTTPS origin without a subpath to generate canonical URLs, Open Graph URLs and a nine-page sitemap. If the Vercel project overrides the download mode, use `GRID_SITE_DOWNLOADS=github` for this published release. Never supply operator tokens, private profiles, API endpoints or signing credentials.
- Review eligibility for the hosting plan and verify the actual deployed headers, static routes, direct navigation, GitHub access and downloads before announcing availability. Check a sample download against an independently trusted manifest. The local tests do not exercise the hosting provider, Windows signing, real mobile hardware or assistive technology.

See [the release checklist](../../docs/TECHNICAL_PREVIEW_RELEASE.md) for the existing candidate and publication gates.
