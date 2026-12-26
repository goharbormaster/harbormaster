# frontend

`github.com/goharbormaster/harbormaster/frontend`

Go embed package for the built React frontend. `FS` embeds `dist/` (the built SPA), `packs/` (pluggable per-folder language packs), and `themes/` (built-in family metadata), so the single binary serves the whole UI with no separate web server.

Package documentation:

```go
Package frontend embeds the built React UI (produced by
`npm run build` in this directory) plus the i18n language packs
and built-in theme metadata, so the Go server can serve the
whole frontend from the binary. The dist directory is build
output (gitignored except .gitkeep); CI and release builds run
the Node build before compiling the binary.
```

## Exported API

**Constants and variables:** `FS`

## Notes

- Consumed by `internal/backend` (themes discovery) and `internal/backend/handlers` (SPA index, hashed assets, i18n packs, favicons).
- `dist/` is a build artifact (Vite output) and must exist before `go build`.
- `npm test` runs the Vitest suite (`src/**/*.test.ts`); `npm run typecheck` checks it too.
- `npm run lint` runs ESLint (`eslint.config.js`). `typescript` is pinned to the TS 6 API
  (`@typescript/typescript6`) because typescript-eslint needs it; the TS 7 compiler is
  installed as `@typescript/native`, so `npx tsc` still uses TS 7.
