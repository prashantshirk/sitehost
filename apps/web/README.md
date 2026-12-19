# SiteHost web dashboard

React 19 + TypeScript + Vite + Tailwind CSS v4 dashboard for SiteHost.

## Run locally

```bash
npm install
npm run dev   # http://localhost:5173, proxies /api and /internal to http://localhost:8080
```

Start the Go API on :8080 first. With no Supabase env vars set, the login page
uses local dev login (`POST /api/dev/login`) and stores the token in
`localStorage`.

## Supabase Auth

Copy `.env.example` to `.env` and set both `VITE_SUPABASE_URL` and
`VITE_SUPABASE_ANON_KEY` (anon key only). The dashboard then uses Supabase
email/password, Google and GitHub OAuth, and password reset; the Supabase
access token is sent as the Bearer token to the API.

## Verify

```bash
npm run typecheck
npm run build
```

Shared API shapes live in `src/lib/types.ts` and are mirrored in
`packages/shared-types/index.d.ts`.

## Design system

Vercel-style dashboard built with shadcn/ui components in `src/components/ui/`
(button, input, card, badge, tabs, dialog, dropdown-menu, avatar, separator,
skeleton, sonner-style toaster, table, switch, select, label, alert, progress)
on Radix primitives, class-variance-authority, clsx, tailwind-merge and
lucide-react icons. Typography is Geist Sans + Geist Mono from the `geist`
package. Tailwind v4 with shadcn oklch CSS variables; dark mode via class
strategy, defaulting to the system preference.
