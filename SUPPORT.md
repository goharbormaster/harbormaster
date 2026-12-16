# Support

HarborMaster is maintained by a single maintainer. Support is
community-driven and best-effort — please pick the right channel
below so your question reaches the right place quickly.

## Documentation first

Most setup, configuration, and day-2 questions are answered in the
docs that ship with the binary:

- [Installation](INSTALL.md) — systemd, Docker Compose, Helm, and
  macOS/Windows workstation setups
- [Documentation index](docs/README.md) — settings, security,
  drydocks, barrelmen, HarborMaster-as-Code, themes, HA, and more
- The in-app **Documentation** view (`?view=docs`) — the same docs,
  searchable, without leaving HarborMaster

## Questions and ideas

Use [GitHub Discussions](https://github.com/orgs/goharbormaster/discussions):

- **General** — introductions, first questions, setup stories
- **Q&A** — how-to questions (OIDC connections, drydock setup,
  as-code workflows); mark the answer that helped you
- **Ideas** — feature and plugin ideas (drydocks/barrelmen you’d
  like to see)
- **Show and tell** — your `harbor.yaml` specs, fleet screenshots,
  CI setups

Please search existing discussions before opening a new one.

## Bug reports

Open an [issue](https://github.com/goharbormaster/harbormaster/issues)
with:

- HarborMaster version (`harbormaster --version`) and install mode
  (binary/systemd, Docker, Helm)
- Steps to reproduce, expected vs. actual behavior
- Relevant job logs — **redact secrets, tokens, kubeconfigs, and
  private keys first** (share structure, not credential material)
- For plugin issues: the exact drydock/barrelman name and version

## Security vulnerabilities

Do **not** report security vulnerabilities in public issues or
discussions. See [SECURITY.md](SECURITY.md) for private reporting
via GitHub's Private Vulnerability Reporting.

## Plugin support

Drydocks and barrelmen are separate repositories under the
`goharbormaster` org. Please file plugin-specific bugs against that
plugin's repository (its README links the exact CLI install command);
core HarborMaster behavior belongs in this repository.

## Expectations

- Single maintainer: acknowledgement is best-effort, typically within
  a few days; complex items may wait for a release cycle
- Only the latest release line receives fixes (see `SECURITY.md`)
- Commercial support is not offered
