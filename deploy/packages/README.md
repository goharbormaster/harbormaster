# Packages

Distribution packages built from the release binaries by
`.github/scripts/build-packages.sh` in `.github/workflows/release.yml`
(release tags only - nothing is packaged on pull requests):

| Target | Format | Install |
|---|---|---|
| Debian/Ubuntu | `harbormaster_<version>_<arch>.deb` | `sudo apt install ./harbormaster_*.deb` |
| Fedora/RHEL/openSUSE | `harbormaster-<version>.<arch>.rpm` | `sudo dnf install ./harbormaster-*.rpm` |
| Alpine | `harbormaster_<version>_<arch>.apk` | `sudo apk add --allow-untrusted ./harbormaster_*.apk` |
| macOS/Linux | `harbormaster.rb` (Homebrew formula) | `brew install --formula ./harbormaster.rb` |
| Windows | `harbormaster-winget.zip` (manifests) | `winget install --manifest harbormaster-winget` |

The Linux packages install the binary to `/opt/harbormaster/` (with the
bundled `apps/` and `bundles/` catalog next to it), create the
`harbormaster` service user, the `/var/lib/harbormaster` data dir and
`/etc/harbormaster/harbormaster.env` (from the example, `0600`), and drop
the systemd unit. The service is not enabled automatically:

```bash
sudoedit /etc/harbormaster/harbormaster.env
sudo systemctl enable --now harbormaster
```

The Homebrew formula and winget manifests are bare server binaries (no
catalog, no plugins): host tools (`helm`, `kubectl`, `git`) still come from
`PATH`, and plugins are installed via the CLI (`harbormaster drydock
install ...`) or the Drydocks UI. For a fully bundled setup use the Docker
image, the Helm chart or the Linux packages.

Templates live here: `nfpm.yaml` (Linux packages), `postinstall.sh` /
`preremove.sh` (service user + systemd handling), `harbormaster.rb.tmpl`,
and `winget/*.yaml.tmpl`.

## Publishing to winget / Homebrew

The release attaches the rendered files; submitting them upstream is a
manual step (or a later workflow):

- winget: `wingetcreate submit --manifest harbormaster-winget` (or open a
  PR against `microsoft/winget-pkgs` with
  `manifests/g/goharbormaster/HarborMaster/<version>/`). The
  `goharbormaster.HarborMaster` package ID must be reserved first.
- Homebrew: push `harbormaster.rb` to a `homebrew-tap` repository, then
  `brew install goharbormaster/tap/harbormaster`.

Unsigned packages/binaries: macOS Gatekeeper and Windows SmartScreen warn
about the unknown publisher, and `apk` needs `--allow-untrusted` (no
signing key is configured).
