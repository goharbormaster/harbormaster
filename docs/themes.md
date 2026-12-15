# Themes (pluggable)

Themes are a **family × mode** phosphor: the active variant is
`data-theme="<family>-<mode>"` on `<html>` (e.g. `phosphor-dark`),
stored per browser in `localStorage` (`hm_theme`). The header toggle
flips only the mode (dark ⇄ bright) within the current family. In
user settings, the **Theme** combobox picks the family (mode
preserved) and a separate **Mode** dropdown picks dark/light. Three
families ship built in — Default, Phosphor and Neon Grid, each in
dark and light. Operators can add families at runtime, no rebuild
(see [below](#creating-a-runtime-theme-no-rebuild)). Screenshots:
[settings.md](settings.md).

## How theming works

The frontend is React + Tailwind v4 (`frontend-react/`). All
built-in palettes live in `frontend-react/src/index.css`:

- the bare `:root { … }` block is the `default-dark` palette and,
  being unscoped, the fallback for any variable a variant does not
  set (including runtime themes);
- each other variant redeclares the palette under
  `:root[data-theme="<family>-<mode>"]`;
- shadcn design tokens (`--background`, `--card`, `--primary`, …)
  are derived from the legacy palette variables (`--bg`, `--card`,
  `--primary`, …) in the same stylesheet, so redefining a legacy
  variable recolors the whole UI, toasts, comboboxes and scrollbars
  included. The dialog backdrop is not theme-derived: it is a fixed
  `bg-black/40` (`components/ui/dialog.tsx`, `alert-dialog.tsx`).
  Family differences are token values (colors, `--radius`,
  `--font-family-sans`), not per-family component CSS.

Runtime themes (below) override the same legacy variables through
an injected stylesheet, so they flow through the token mapping
unchanged.

### Variable contract

| Variable | Used for |
|---|---|
| `--bg` | Page background |
| `--card` | Cards, panels, dialogs, menus |
| `--surface-dark` | Inset surfaces (inputs in some families, code-adjacent panels) |
| `--surface-code` | Code/terminal surfaces |
| `--border` | Borders everywhere |
| `--text` / `--muted` | Primary / secondary text |
| `--primary` / `--primary-hover` | Accent actions (active tabs, primary buttons…) |
| `--accent-blue` / `--accent-blue-light` | Links, highlights, focus rings, headings |
| `--danger` / `--success` / `--warn` | Status colors |
| `--font-family-sans` | Sans font stack (Phosphor sets a monospace terminal stack, Neon Grid a techno stack; other families inherit the token-block default) |
| `--radius` | Single radius source; Tailwind `--radius-sm/md/lg/xl` are derived from it in `@theme inline` (also drives stepper/tab corners) |
| `--scrollbar-thumb` / `--scrollbar-thumb-hover` | Scrollbar colors |

`--font-mono` is not a palette variable: no block sets it, and the
one consumer (`markdown-body code`) falls back to
`ui-monospace, monospace`. No built-in block sets `color-scheme`;
`ThemeProvider` toggles the `.dark` class for dark/light Tailwind
variants. Runtime themes may set `color-scheme` for native widgets —
mode detection does not read it.

## Creating a runtime theme (no rebuild)

Drop a folder into the data
directory — `<data-dir>/themes/` is listed in the
[data directory layout](../INSTALL.md#data-directory-layout):

```
<data-dir>/themes/neon/theme.css    # palette + scoped overrides
<data-dir>/themes/neon/theme.json   # optional metadata
```

The folder name is the family id and must be a slug
(`^[a-z0-9][a-z0-9_-]*$`). The server discovers it via
`GET /api/themes` (re-scan on every request — reload the
page), injects the stylesheet (`GET /themes/<family>/theme.css`,
served `no-cache`) after the built-in styles, and the family
appears in the theme combobox right away. Modes are detected from
the selectors present in `theme.css`: a
`data-theme="<family>-dark"` selector (or a bare `:root { … }`
block) counts as dark, `data-theme="<family>-light"` as light; a
folder with neither is ignored. Ship both variants: the combobox
preserves the current mode, so a dark-only family picked while in
light mode falls back to the default palette until the user flips
the header toggle.

Minimal `theme.css` (both variants; unset variables fall back to
the default-dark palette, so a light variant must define all color
variables):

```css
:root[data-theme="neon-dark"] {
    color-scheme: dark;
    --bg: #0b0f14;
    --card: #12181f;
    --surface-dark: #0b0f14;
    --surface-code: #05070a;
    --border: #2a3340;
    --text: #e6edf3;
    --muted: #8b98a9;
    --primary: #00c853;
    --primary-hover: #00e676;
    --accent-blue: #00e676;
    --accent-blue-light: #69f0ae;
    --danger: #ff5252;
    --success: #00c853;
    --warn: #ffd740;
    --font-family-sans: "Segoe UI", system-ui, sans-serif;
}

:root[data-theme="neon-light"] {
    color-scheme: light;
    --bg: #f4f7f5;
    --card: #ffffff;
    --surface-dark: #eef3f0;
    --surface-code: #101613;
    --border: #d5ddd8;
    --text: #16211a;
    --muted: #5f6f66;
    --primary: #008744;
    --primary-hover: #006d38;
    --accent-blue: #008744;
    --accent-blue-light: #00a152;
    --danger: #c5221f;
    --success: #008744;
    --warn: #b06000;
    --font-family-sans: "Segoe UI", system-ui, sans-serif;
}

/* Scoped shape/component overrides (optional), e.g. squared buttons: */
:root[data-theme^="neon-"] button {
    border-radius: 2px;
}
```

Optional `theme.json` metadata (shown in the combobox, with
author/version/description rendered under it in user settings;
`label` falls back to the title-cased slug, `icon` to 🎨):

```json
{
  "label": "Neon Nights",
  "icon": "🌃",
  "author": "Jane Dev",
  "version": "2.1.0",
  "description": "Neon demo theme."
}
```

A folder named like a built-in family (`default`, `phosphor`, `neongrid`)
overrides that family's stylesheet. The
theme choice itself is per browser — it is not stored server-side —
so every user picks their own family/mode.

## Creating a built-in family

To ship a family in the binary (embedded):

1. Add the family's palette blocks to
   `frontend-react/src/index.css`: `:root[data-theme="<family>-dark"]`
   and `:root[data-theme="<family>-light"]` redeclaring the legacy
   variables (plus `--radius` / `--font-family-sans` when they
   differ). The bare `:root` default-dark baseline stays untouched.
2. Add `frontend-react/themes/<family>/theme.json` — `label`,
   `icon`, `author`, `version`, `description`, `modes` (the backend
   test requires author/version/description to be non-empty).
3. Register the family in `internal/backend/themes.go`
   (`builtinThemeMeta` label/icon, `builtinThemeOrder` position).
4. Capture `assets/screenshots/theme-<family>-dark.png` and
   `theme-<family>-light.png`, and add the family to the table and
   screenshots in [settings.md](settings.md#themes-pluggable).
5. Verify: `go test ./internal/backend/ -run Theme`, then check
   both modes visually — main views, settings tabs, and a modal.

## Troubleshooting

- **Not in the combobox** — check the folder slug, that
  `theme.css` exists, that it contains a
  `data-theme="<family>-dark"` / `"<family>-light"` selector (or a
  bare `:root` block), and reload the page (discovery results are
  cached per page load). `GET /api/themes` shows what the server
  found.
- **Colors look like Default** — the selector's `data-theme` value
  must match `"<family>-<mode>"` exactly; variables you don't set
  fall back to the unscoped default-dark `:root` palette, which
  reads as a theme reset in light mode.
- **Overrides lose to built-ins** — prefix with
  `:root[data-theme^="<family>-"]` (as the built-in families do);
  the runtime sheet is injected after the bundled styles, but unscoped
  rules still lose to the families' scoped ones.
