# Frontend Guidelines

## Structure

Next.js routes and layouts live in `src/app/`, global styles in `src/app/globals.css`, and static assets in `public/`. The `@/` alias resolves to `src/`.

## Development and Testing

Run these commands from `frontend/`:

- `npm install` installs dependencies.
- `npm run dev` starts the development server at `http://localhost:3000`.
- `npm run lint` runs ESLint; `npm run build` creates a production build; `npm run start` serves that build.

Run lint and build checks for frontend changes. No frontend test runner or coverage threshold is currently configured; add focused tests when introducing a suitable framework. Include screenshots in pull requests for visible UI changes.

## Style

Use two-space indentation in TypeScript, TSX, and configuration files. Use PascalCase for React components and Next.js conventions for route filenames such as `page.tsx` and `layout.tsx`. Follow the configured Next.js ESLint rules and TypeScript strict mode.

<!-- BEGIN:nextjs-agent-rules -->

## This is NOT the Next.js you know

This version has breaking changes — APIs, conventions, and file structure may all differ from your training data. Read the relevant guide in `node_modules/next/dist/docs/` (resolved from this file's directory; in monorepos the `next` package may not be visible from the repo root) before writing any code. Heed deprecation notices.

This block is written and re-added by `next dev` — verify at `node_modules/next/dist/server/lib/generate-agent-files.js`. Removing it from a diff only re-creates the uncommitted change; committing it with your work keeps the tree clean.

<!-- END:nextjs-agent-rules -->
