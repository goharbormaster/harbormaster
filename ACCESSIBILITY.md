# Accessibility

HarborMaster is a self-hosted Kubernetes cluster manager made of a React web
console, a CLI, and an embedded documentation view. We want operators with
different abilities, devices and assistive technologies to be able to install,
run and troubleshoot their clusters, and we want people with accessibility
expertise to be able to contribute.

This document covers what we prioritize, what we expect from contributors, how
to report a barrier, and what we already know is imperfect. If you hit a
barrier, the [reporting section](#reporting-accessibility-issues) is the part
that matters most.

## Priorities

We work toward **WCAG 2.1 level AA as an aspirational goal**. We have not
completed a formal evaluation, so this is *not* a conformance claim - treat it
as the direction we aim in, not a certification.

What we prioritize, roughly in order:

- **Keyboard operability.** Navigation, forms, tables and dialogs in the
  console should be reachable and usable with a keyboard alone (Tab, Enter,
  Space, Escape, arrow keys), with a visible focus indicator.
- **Screen-reader semantics.** Prefer semantic HTML, and use ARIA to fill the
  gaps (labels, live regions, state) rather than to replace native elements.
- **Color contrast across themes.** The console bundles several theme families
  (default, phosphor, neon grid, neon sunset) in light and dark modes. We aim
  for readable contrast in all of them; the decorative neon themes are the most
  likely to fall short for some text.
- **Localization readiness.** The UI is built on a key-based i18n layer with
  English bundled as the guaranteed language; additional language packs are
  discovered at runtime.
- **Plain, concise content.** Clear labels and error messages, since the tool
  is often used under time pressure.

## Contributor expectations

For any user-facing change to the console (`frontend/`):

- Prefer a native element (`button`, `a`, `input`, `label`, `table`, `dialog`)
  before adding `role`/`aria-*`; add ARIA only for what native semantics do not
  express.
- Give every image an `alt` (empty for purely decorative ones), associate form
  labels with their controls, and manage focus when opening/closing dialogs or
  route changes.
- Exercise the change with the keyboard and check the focus order before
  submitting.
- Keep strings going through the i18n `t()` layer rather than hard-coding text.
- Frontend tests use `vitest` with `@testing-library/react` and
  `@testing-library/user-event`; add or update a test for user-facing
  interaction changes where practical, and prefer querying by accessible role
  and name (`getByRole`) so the test also guards the accessible name.
- Run `npm run typecheck` (`tsc --noEmit`), `npm run lint` and `npm run build`
  in `frontend/`; CI runs the frontend checks on pull requests.

We do **not** yet run an automated accessibility checker (such as axe) in CI.
Until we do, please include a short note in your pull request describing what
you checked (keyboard path, screen reader if you used one, theme tested). A
screenshot or recording is welcome but optional.

## Reporting accessibility issues

Open a GitHub issue on
[goharbormaster/harbormaster](https://github.com/goharbormaster/harbormaster/issues)
using the bug report template, and start the title with **`Accessibility:`**.
For general questions or ideas, [GitHub Discussions](https://github.com/orgs/goharbormaster/discussions)
is a good place; for anything that could be a security problem (for example a
control whose accessible name exposes a secret), follow [SECURITY.md](SECURITY.md)
instead.

Useful context, when you can share it:

- The task you were trying to do (for example "install an app bundle").
- The view or route in the console (HarborMaster is self-hosted, so a screenshot
  of the screen is often clearer than a URL).
- What happened versus what you expected.
- Browser and version, operating system, and the assistive technology you used
  (keyboard only, NVDA, JAWS, VoiceOver, Narrator, a screen magnifier, ...).
- The theme in use, if it seems relevant.

Screenshots or recordings are optional, and you never need to disclose a
disability or a diagnosis to report a barrier or to request help.

### Severity

Maintainers assign or confirm severity during triage; reporters do not need to
pick one. The levels we use:

- **Blocker** - a core task cannot be completed at all with the assistive
  technology in use (for example a form that cannot be submitted, or a button
  that cannot be reached by keyboard).
- **Major** - the task is possible but with a significant workaround or real
  difficulty (for example a dialog that traps focus, or a critical control with
  no accessible name).
- **Minor** - friction, but a straightforward alternative exists (for example a
  missing label on an icon that also has adjacent text, or low contrast in a
  non-essential decorative element).

### How we respond

HarborMaster is maintained by a single maintainer, and accessibility reports
are handled on a best-effort basis - there is no guaranteed response or fix
timeline. In practice you can expect:

- A reply on the issue once it is triaged, with the assigned severity.
- A workaround or alternative path when we know one (another view, a keyboard
  shortcut, a different theme).
- A request to verify the fix when one is available, if you are willing.

If an issue is a documented limitation below, we will say so and still record
your report so we can track demand.

## Ownership and maintenance

The project maintainer (`@JoePeach88`) owns accessibility for HarborMaster.
That includes triaging reports, keeping this document current, and reviewing
console changes for the contributor expectations above. This document is
reviewed when the UI or theme set changes and at each release; ownership
transfers with repository maintainership. Anyone can propose edits to this file
by pull request.

## Supported environments

- **Web console:** recent desktop versions of Chromium-based browsers (Chrome,
  Edge), Firefox and Safari. The console is a desktop-oriented admin UI; it
  renders on smaller screens but is not optimized for mobile.
- **Keyboard:** fully supported as an input method and the primary basis for
  our accessibility work.
- **Screen readers:** standard semantics are intended to work with NVDA,
  JAWS, VoiceOver and Narrator, but these combinations have **not** been
  formally tested. If you test one and it works (or does not), a report is
  valuable.
- **CLI:** runs in any terminal; it relies on the terminal's own accessibility
  features.
- **Themes:** all bundled themes in light and dark modes are supported; contrast
  is best in the default theme.

We have not evaluated every combination of browser, screen reader and theme,
and we do not claim support for ones we have not looked at.

## Known limitations

- No formal WCAG evaluation has been done, so there is no published
  conformance level.
- There is no automated accessibility check in CI yet.
- Complex widgets - large Kubernetes resource tables, the manifest/YAML
  editors, and drag-style interactions - are the most likely to have keyboard
  or labeling gaps.
- The decorative neon themes may not meet contrast targets for all text.
- English is the only bundled language; other language packs are
  community-provided and may lag behind English, and their translation quality
  varies.
- Third-party plugins (drydocks, barrelmen) and the Swagger view under
  `/swagger` are outside the console's own markup and may not meet the same bar.

What *has* been checked: the console is built with semantic HTML plus ARIA,
the frontend passes its type, lint and build checks, and some component tests
(among them the field and sortable-table tests) query elements by accessible
role and label, which also guards their accessible names. Known barriers are
tracked as `Accessibility:`-titled issues in the repository.

## Feedback and improvements

Suggestions about this document or the project's accessibility practices are
welcome as an issue or a pull request editing this file. For an actual barrier
you are hitting right now, please use the
[reporting process](#reporting-accessibility-issues) above so it gets triaged.
