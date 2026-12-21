# Security policy

## Supported versions

Security fixes land on the latest release line. Older releases do not
receive backported fixes.

| Version | Supported |
|---|---|
| 1.x.x (latest release) | Yes |
| Pre-1.0.0 builds | No |

## Reporting a vulnerability

Please report security vulnerabilities **privately**:

- Preferred: GitHub Private Vulnerability Reporting on this repository
  (Security tab → “Report a vulnerability”), or
- Open a minimal placeholder issue asking for a private channel
  (no technical details in the public issue)

Please do **not** open public issues, discussions, or pull requests
describing a suspected vulnerability until it has been addressed.

## What to expect

- Acknowledgement within about a week (single-maintainer project)
- A fix in the next release, coordinated disclosure via a GitHub
  Security Advisory, and credit in the advisory and changelog unless
  you prefer to remain anonymous
- No bounty program

## Scope

This policy covers the HarborMaster core repository. The drydock and
barrelman plugin repositories follow the same reporting process (the
organization-wide default in `goharbormaster/.github` applies there).
For the full security model — authentication, RBAC/Quartermaster
credential handling, trust boundaries, and known limitations — see
[docs/security.md](docs/security.md).
