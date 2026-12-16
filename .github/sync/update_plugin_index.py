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

    index_path.write_text(text, encoding="utf-8")
    if changes:
        print("index updates:")
        for c in changes:
            print(f"  {c}")
    else:
        print("index already up to date")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
