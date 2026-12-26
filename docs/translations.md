# Translations (frontend, plugins, documentation)

HarborMaster's UI ships in **English** (source and fallback).
Add a language without core changes: copy the English pack folder.
Packs are community-driven; a partial translation registers in
the switcher immediately, with missing keys falling back to English.

## Frontend language packs (pluggable, key-based)

```
frontend/
└── packs/                     # one folder per language pack
    └── en/
        ├── index.js           # STRINGS: dotted key -> source text
        └── lang.json          # pack metadata: { "id": "en", "label": "English" }
```

There is no central manifest: the server discovers packs by
scanning `packs/<dir>/lang.json` in the embedded React assets and
reports them at `GET /api/i18n/languages` (`[{id, label, dir}]`,
English first). The React app fetches that list, shows the
registered languages in the header switcher, and loads every pack
module from `/js/i18n/<dir>/index.js` at provider init (packs are
small; switching does not load on demand).

Translations are **key-based**: packs map stable dotted keys
(`settings.pluto.title`, `vuln.scan.failed.message`) to localized
text in each language. Wording changes in one language never break
the others, and missing keys fall back to the English pack.

How it works:

- The i18n provider (`frontend/src/i18n/index.tsx`) fetches
  `/api/i18n/languages` (falling back to a built-in English-only
  list if unreachable), detects the user's language (stored
  `hm_lang` preference, only when that pack is registered), and
  dynamically imports packs from `/js/i18n/<dir>/index.js`.
  English is also bundled statically as the instant first-render
  base and the fallback for missing keys.
- UI code calls `t('settings.pluto.title', { name })` (React:
  `const { t } = useT()`) — the key is a dotted identifier,
  `{param}` placeholders live in the translated values.
- **Kubernetes API status values are never translated**: pod
  phases/reasons, node readiness, container states and similar
  values coming from the cluster itself stay English in every
  language (their pack values are English by design). Only
  HarborMaster's own UI strings and its own status enums localize.
- Switching language happens in the header language menu (and in
  **User Settings → Language**) and applies live in both
  directions.
- Pack values that start with an emoji pictograph (a legacy-UI
  convention, e.g. "⚙️ User Settings") have the glyph stripped by
  the React `t()` — pair translated labels with Lucide icons in
  components instead of relying on emoji prefixes.

### Adding a language

1. Copy a pack folder: `frontend/packs/en/` →
   `frontend/packs/de/` (rename the folder to your language
   code).
2. Translate the `STRINGS` values in `de/index.js` (keys stay the
   same dotted identifiers; untranslated keys fall back to English).
3. Set the pack metadata in `de/lang.json`:
   `{ "id": "de", "label": "Deutsch" }` (the folder name is the `dir`).
4. Rebuild the binary — packs are embedded (`go:embed`), so a new
   pack ships with the next build; no frontend rebuild is needed
   for packs. It appears in the language switcher automatically.

### Adding or changing UI strings

- New UI string: add the key to **both** English copies —
  `frontend/packs/en/index.js` and the bundled static copy
  `frontend/src/i18n/en.ts` (kept byte-identical; the provider
  uses `en.ts` for first render and the pack as fallback) — and to
  any community packs you maintain, then call `t('your.key')` in
  the component. Namespace by area: `settings.*`, `update.*`,
  `vuln.*`, `jobs.*`, `cluster.*`, `apps.*`, `bundles.*`, `networks.*`,
  `bilge.*`, `inspector.*`, `nodes.*`, `drydocks.*`, `ui.*`, `common.*`.
- Changing wording: edit the values in every pack — keys (and all
  call sites) stay untouched. Renaming a key means renaming it in
  every pack and at every call site (grep the key).
- Icons: render Lucide icons in components, not emoji prefixes in
  pack values (the React `t()` strips leading pictographs).

## Plugin field localization

Drydock plugins localize schema labels via the SDK maps
(`pkg/plugins`, see [drydocks.md](drydocks.md)). `ConnFieldSchema` and
`AdditionalFieldSchema` carry `Labels` only;
`SettingsFieldSchema` (example below) carries `Labels` and
`Descriptions`:

```go
Labels: map[string]string{
    "en": "Operation timeout (seconds)",
    "de": "Vorgangs-Timeout (Sekunden)",
},
Descriptions: map[string]string{
    "en": "Per-operation vmrest timeout (...).",
    "de": "Pro-Vorgang vmrest-Timeout (...).",
},
```

The host passes all maps through (`/api/drydocks`, deploy modal,
Settings → Drydocks); the UI picks the current language's entry and
falls back to `Label`/`Description`.

## Documentation translations

Documentation ships in English only. To translate it, open a pull
request mirroring the `docs/` tree under `docs/<lang>/` (same
filenames), keep code blocks, commands, env vars and identifiers
verbatim, adjust relative links for the extra level, and link the
tree from `docs/README.md`. Screenshots in `assets/screenshots/`
are shared across languages.
