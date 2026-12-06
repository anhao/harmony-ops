# Copyright 2026 anhao <im@alone88.cn>
# SPDX-License-Identifier: Apache-2.0

"""Create an AtomGit release and upload build artifacts via OpenAPI v5.

Usage:
    ATOMGIT_TOKEN=... python3 scripts/sync_atomgit_release.py v0.1.0 dist/v0.1.0
"""
import argparse
import json
import os
from pathlib import Path
import sys
import urllib.error
import urllib.parse
import urllib.request

API_BASE = "https://api.atomgit.com/api/v5"


def api_request(method: str, url: str, token: str, payload: dict | None = None) -> tuple[int, bytes]:
    data = None
    headers = {
        "PRIVATE-TOKEN": token,
        "User-Agent": "harmony-ops-release",
        "Accept": "application/json",
    }
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read()


def ensure_release(repo: str, tag: str, target_commitish: str, body: str, token: str) -> None:
    check_url = f"{API_BASE}/repos/{repo}/releases/tags/{urllib.parse.quote(tag, safe='')}"
    status, _ = api_request("GET", check_url, token)
    if status == 200:
        print(f"AtomGit release {tag} already exists")
        return
    if status not in (400, 404):
        raise RuntimeError(f"AtomGit release lookup failed: HTTP {status}")

    create_url = f"{API_BASE}/repos/{repo}/releases"
    payload = {
        "tag_name": tag,
        "target_commitish": target_commitish,
        "name": tag,
        "body": body or f"Harmony Ops {tag}",
        "prerelease": False,
    }
    status, resp_body = api_request("POST", create_url, token, payload)
    if status not in (200, 201):
        raise RuntimeError(f"AtomGit create release failed: HTTP {status} {resp_body.decode('utf-8', 'replace')}")
    print(f"Created AtomGit release {tag}")


def upload_asset(repo: str, tag: str, file_path: Path, token: str) -> None:
    q_tag = urllib.parse.quote(tag, safe="")
    q_name = urllib.parse.quote(file_path.name, safe="")
    url_endpoint = f"{API_BASE}/repos/{repo}/releases/{q_tag}/upload_url?file_name={q_name}"
    status, resp_body = api_request("GET", url_endpoint, token)
    if status != 200:
        raise RuntimeError(
            f"AtomGit upload_url failed for {file_path.name}: HTTP {status} {resp_body.decode('utf-8', 'replace')}"
        )
    meta = json.loads(resp_body.decode("utf-8"))
    upload_url = meta.get("url") or meta.get("upload_url")
    if not upload_url:
        raise RuntimeError(f"AtomGit upload_url response missing url for {file_path.name}")

    headers = {}
    raw_headers = meta.get("headers") or {}
    if isinstance(raw_headers, dict):
        for k, v in raw_headers.items():
            headers[str(k)] = str(v)
    if not any(k.lower() == "content-type" for k in headers):
        headers["Content-Type"] = "application/octet-stream"

    data = file_path.read_bytes()
    req = urllib.request.Request(upload_url, data=data, headers=headers, method="PUT")
    try:
        with urllib.request.urlopen(req, timeout=300) as resp:
            if resp.status not in (200, 201, 204):
                raise RuntimeError(f"PUT {file_path.name} returned HTTP {resp.status}")
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode("utf-8", "replace")
        raise RuntimeError(f"PUT {file_path.name} failed: HTTP {exc.code} {detail}") from exc
    print(f"Uploaded {file_path.name} ({len(data)} bytes) to AtomGit {tag}")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("tag", help="Release tag, e.g. v0.1.0")
    parser.add_argument("dist_dir", type=Path, help="Directory containing release archives and SHA256SUMS")
    parser.add_argument("--repo", default="qq_15502821/harmony-ops", help="AtomGit owner/repo")
    parser.add_argument("--target", default="main", help="Target branch or commitish")
    parser.add_argument("--body", default="", help="Release description")
    args = parser.parse_args()

    token = os.environ.get("ATOMGIT_TOKEN", "").strip()
    if not token:
        print("ATOMGIT_TOKEN is not set", file=sys.stderr)
        return 1

    dist_dir = args.dist_dir.resolve()
    assets = sorted(
        [*dist_dir.glob("*.tar.gz"), *dist_dir.glob("*.zip"), dist_dir / "SHA256SUMS"],
        key=lambda p: p.name,
    )
    missing = [p for p in assets if not p.is_file()]
    if missing or len(assets) < 2:
        print(f"Missing release artifacts in {dist_dir}", file=sys.stderr)
        return 1

    ensure_release(args.repo, args.tag, args.target, args.body, token)
    for asset in assets:
        upload_asset(args.repo, args.tag, asset, token)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
