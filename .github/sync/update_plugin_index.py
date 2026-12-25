#!/usr/bin/env python3
"""Update latest versions in the website plugin index from GitHub Releases.

Reads SITE_DIR/index/plugins.json, queries the latest release of every
listed plugin repository, and rewrites each entry's "latest" value in
place (preserving the file's formatting). A repo with no published
release gets null. Env: SITE_DIR, PLUGINS_TOKEN (GitHub App token with
read access to the plugin repos).
"""

import json
import os
import re
import sys
import urllib.error
import urllib.request
from pathlib import Path


def latest_release(full_repo: str, token: str):
    req = urllib.request.Request(
        f"https://api.github.com/repos/{full_repo}/releases/latest",
        headers={
            "Authorization": f"Bearer {token}",
            "Accept": "application/vnd.github+json",
            "X-GitHub-Api-Version": "2022-11-28",
        },
    )
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            return json.load(resp)["tag_name"]
    except urllib.error.HTTPError as e:
        if e.code == 404:
            return None
        raise


OWNER = "goharbormaster"


def requested_repos() -> list[str]:
    """Repositories the workflow asks to track, normalized to owner/name."""
    raw = os.environ.get("REPOSITORIES", "")
    repos = []
    for line in raw.splitlines():
        name = line.strip()
        if name:
            repos.append(name if "/" in name else f"{OWNER}/{name}")
    return repos


def add_entries(text: str, repos: list[str], token: str):
    """Adds index entries for tracked repositories that are not listed yet.

    Entries are inserted after the last entry of the same kind and the
    trailing commas are normalized so the file stays valid JSON.
    """
    lines = text.splitlines(keepends=True)
    added: list[str] = []
    for full in repos:
        if f'"repo": "{full}"' in "".join(lines):
            continue
        repo_name = full.rsplit("/", 1)[-1]
        kind = "drydock" if repo_name.startswith("drydock-") else "barrelman"
        short = repo_name[len(kind) + 1:] if repo_name.startswith(kind + "-") else repo_name
        tag = latest_release(full, token)
        latest = json.dumps(tag) if tag else "null"
        entry = f'    {{ "name": "{short}", "kind": "{kind}", "repo": "{full}", "latest": {latest} }},\n'
        idx = None
        for i, line in enumerate(lines):
            if f'"kind": "{kind}"' in line:
                idx = i
        if idx is None:
            for i, line in enumerate(lines):
                if line.strip().startswith("]"):
                    idx = i - 1
                    break
        if idx is None:
            print(f"error: cannot place {full} in the index", file=sys.stderr)
            return "", added
        lines.insert(idx + 1, entry)
        added.append(f"{full} ({latest})")
    # Normalize trailing commas: every entry but the last carries one.
    entry_idx = [i for i, line in enumerate(lines) if '"repo":' in line]
    if entry_idx:
        last = entry_idx[-1]
        for i in entry_idx:
            stripped = lines[i].rstrip()
            if i == last:
                if stripped.endswith(","):
                    lines[i] = stripped[:-1] + "\n"
            elif not stripped.endswith(","):
                lines[i] = stripped + ",\n"
    return "".join(lines), added

def main() -> int:
    site_dir = Path(os.environ["SITE_DIR"])
    token = os.environ["PLUGINS_TOKEN"]
    index_path = site_dir / "index" / "plugins.json"
    text = index_path.read_text(encoding="utf-8")

    repos = list(dict.fromkeys(re.findall(r'"repo":\s*"(goharbormaster/[^"]+)"', text)))
    if not repos:
        print("error: no plugin entries found in index", file=sys.stderr)
        return 1

    changes = []
    for full in repos:
        tag = latest_release(full, token)
        new_value = json.dumps(tag) if tag else "null"
        pattern = re.compile(
            r'("repo":\s*"' + re.escape(full) + r'"[^}]*?"latest":\s*)("[^"]*"|null)'
        )

        def repl(m):
            if m.group(2) != new_value:
                changes.append(f"{full}: {m.group(2)} -> {new_value}")
            return m.group(1) + new_value

        text, n = pattern.subn(repl, text, count=1)
        if n != 1:
            print(f"error: could not find latest field for {full}", file=sys.stderr)
            return 1

    text, added = add_entries(text, requested_repos(), token)

    index_path.write_text(text, encoding="utf-8")
    if changes:
        print("index updates:")
        for c in changes:
            print(f"  {c}")
    if added:
        print("index additions:")
        for a in added:
            print(f"  {a}")
    if not changes and not added:
        print("index already up to date")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
