#!/bin/sh
# Copyright 2026 anhao <im@alone88.cn>
# SPDX-License-Identifier: Apache-2.0
set -eu

GITHUB_REPO="anhao/harmony-ops"
ATOMGIT_REPO="qq_15502821/harmony-ops"

VERSION="${HARMONY_OPS_VERSION:-}"
SOURCE="${HARMONY_OPS_SOURCE:-auto}"
INSTALL_DIR="${HARMONY_OPS_INSTALL_DIR:-${HOME}/.local/bin}"
NO_SKILL="${HARMONY_OPS_NO_SKILL:-0}"
SKILL_AGENT="${HARMONY_OPS_SKILL_AGENT:-}"

usage() {
  cat <<'EOF'
Install harmony-ops CLI and its embedded AI Skill.

Usage:
  install.sh [options]

Options:
  --version vX.Y.Z      Install a specific release version (default: latest)
  --source SOURCE       Release source: auto, atomgit, or github (default: auto)
  --install-dir DIR     Binary install directory (default: ~/.local/bin)
  --skill-agent NAMES   Comma-separated AI agents (e.g. claude-code,cursor,trae-cn)
  --no-skill            Skip installing the embedded AI Skill
  -h, --help            Show this help message
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --source)
      SOURCE="${2:-}"
      shift 2
      ;;
    --install-dir)
      INSTALL_DIR="${2:-}"
      shift 2
      ;;
    --skill-agent|--skill-target)
      SKILL_AGENT="${2:-}"
      shift 2
      ;;
    --no-skill)
      NO_SKILL=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      usage >&2
      exit 1
      ;;
  esac
done

case "$SOURCE" in
  auto|atomgit|github) ;;
  *)
    echo "Invalid --source '$SOURCE' (expected auto, atomgit, or github)" >&2
    exit 1
    ;;
esac

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux) echo "linux" ;;
    HarmonyOS|OpenHarmony) echo "ohos" ;;
    *)
      echo "Unsupported OS: $(uname -s). On Windows, use install.ps1." >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    arm64|aarch64) echo "arm64" ;;
    x86_64|amd64) echo "amd64" ;;
    *)
      echo "Unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

http_get() {
  url="$1"
  out="$2"
  timeout="${3:-60}"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --connect-timeout 8 --max-time "$timeout" \
      -H "User-Agent: harmony-ops-installer" \
      -o "$out" "$url"
  elif command -v wget >/dev/null 2>&1; then
    wget -q --timeout="$timeout" -U "harmony-ops-installer" -O "$out" "$url"
  else
    echo "Neither curl nor wget is installed." >&2
    exit 1
  fi
}

sha256_file() {
  file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print $1}'
  else
    echo "Neither sha256sum nor shasum is available to verify checksums." >&2
    exit 1
  fi
}

json_extract_tag() {
  json_file="$1"
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$json_file" <<'PY'
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as f:
    data = json.load(f)
tag = data.get("tag_name") or ""
if data.get("draft") or data.get("prerelease"):
    sys.exit(1)
print(tag)
PY
  else
    tr '\n' ' ' < "$json_file" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p'
  fi
}

json_extract_asset_url() {
  json_file="$1"
  asset_name="$2"
  if command -v python3 >/dev/null 2>&1; then
    python3 - "$json_file" "$asset_name" <<'PY'
import json, sys
with open(sys.argv[1], "r", encoding="utf-8") as f:
    data = json.load(f)
want = sys.argv[2]
for asset in data.get("assets") or []:
    if asset.get("name") == want and asset.get("browser_download_url"):
        print(asset["browser_download_url"])
        sys.exit(0)
sys.exit(1)
PY
  else
    tr '\n' ' ' < "$json_file" \
      | sed 's/},{/}\n{/g' \
      | awk -v want="\"$asset_name\"" '
          index($0, "\"name\"") && index($0, want) {
            if (match($0, /"browser_download_url"[[:space:]]*:[[:space:]]*"[^"]+"/)) {
              s = substr($0, RSTART, RLENGTH)
              sub(/^"browser_download_url"[[:space:]]*:[[:space:]]*"/, "", s)
              sub(/"$/, "", s)
              print s
              exit 0
            }
          }
        '
  fi
}

release_api_url() {
  src="$1"
  if [ "$src" = "atomgit" ]; then
    if [ -n "$VERSION" ]; then
      echo "https://api.atomgit.com/api/v5/repos/${ATOMGIT_REPO}/releases/tags/${VERSION}"
    else
      echo "https://api.atomgit.com/api/v5/repos/${ATOMGIT_REPO}/releases/latest?type=latest"
    fi
  else
    if [ -n "$VERSION" ]; then
      echo "https://api.github.com/repos/${GITHUB_REPO}/releases/tags/${VERSION}"
    else
      echo "https://api.github.com/repos/${GITHUB_REPO}/releases/latest"
    fi
  fi
}

OS="$(detect_os)"
ARCH="$(detect_arch)"
if [ "$OS" = "ohos" ] && [ "$ARCH" != "arm64" ]; then
  echo "Unsupported HarmonyOS architecture: $(uname -m) (only arm64 is published)" >&2
  exit 1
fi
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

if [ "$SOURCE" = "auto" ]; then
  SOURCES="atomgit github"
else
  SOURCES="$SOURCE"
fi

SELECTED_SOURCE=""
TAG=""
ARCHIVE_NAME=""
ARCHIVE_FILE=""
SUMS_FILE=""

for src in $SOURCES; do
  meta_file="${TMP_DIR}/release-${src}.json"
  api_url="$(release_api_url "$src")"
  echo "Checking ${src} release metadata..." >&2
  if ! http_get "$api_url" "$meta_file" 15 2>/dev/null; then
    continue
  fi
  tag="$(json_extract_tag "$meta_file" 2>/dev/null || true)"
  case "$tag" in
    v[0-9]*.[0-9]*.[0-9]*) ;;
    *) continue ;;
  esac
  archive_name="harmony-ops-${tag}-${OS}-${ARCH}.tar.gz"
  archive_url="$(json_extract_asset_url "$meta_file" "$archive_name" 2>/dev/null || true)"
  sums_url="$(json_extract_asset_url "$meta_file" "SHA256SUMS" 2>/dev/null || true)"
  if [ -z "$archive_url" ] || [ -z "$sums_url" ]; then
    continue
  fi
  sums_file="${TMP_DIR}/SHA256SUMS"
  archive_file="${TMP_DIR}/${archive_name}"
  echo "Downloading ${archive_name} from ${src}..." >&2
  if http_get "$sums_url" "$sums_file" 30 2>/dev/null && http_get "$archive_url" "$archive_file" 180 2>/dev/null; then
    SELECTED_SOURCE="$src"
    TAG="$tag"
    ARCHIVE_NAME="$archive_name"
    ARCHIVE_FILE="$archive_file"
    SUMS_FILE="$sums_file"
    break
  fi
done

if [ -z "$SELECTED_SOURCE" ]; then
  echo "Failed to download harmony-ops release from: ${SOURCES}" >&2
  exit 1
fi

EXPECTED_SHA="$(awk -v name="$ARCHIVE_NAME" '$2 == name { print tolower($1) }' "$SUMS_FILE")"
if [ -z "$EXPECTED_SHA" ]; then
  echo "Missing SHA256SUMS entry for ${ARCHIVE_NAME}" >&2
  exit 1
fi
ACTUAL_SHA="$(sha256_file "$ARCHIVE_FILE" | tr '[:upper:]' '[:lower:]')"
if [ "$EXPECTED_SHA" != "$ACTUAL_SHA" ]; then
  echo "SHA-256 mismatch for ${ARCHIVE_NAME}" >&2
  exit 1
fi

EXTRACT_DIR="${TMP_DIR}/extract"
mkdir -p "$EXTRACT_DIR" "$INSTALL_DIR"
tar -xzf "$ARCHIVE_FILE" -C "$EXTRACT_DIR"
if [ ! -f "${EXTRACT_DIR}/harmony-ops" ]; then
  echo "Archive did not contain harmony-ops binary" >&2
  exit 1
fi

TARGET_BIN="${INSTALL_DIR}/harmony-ops"
TMP_BIN="${INSTALL_DIR}/.harmony-ops.tmp.$$"
cp "${EXTRACT_DIR}/harmony-ops" "$TMP_BIN"
# HarmonyOS hmdfs synthesizes 0660/2771 modes and may reject chmod; the binary
# is already executable for its owner, so treat chmod as best-effort.
chmod 0755 "$TMP_BIN" 2>/dev/null || true
if [ ! -x "$TMP_BIN" ]; then
  echo "Installed binary is not executable: $TMP_BIN" >&2
  exit 1
fi
mv "$TMP_BIN" "$TARGET_BIN"

echo "Installed harmony-ops ${TAG} (${SELECTED_SOURCE}) to ${TARGET_BIN}"

if [ "$NO_SKILL" != "1" ]; then
  if [ -n "$SKILL_AGENT" ]; then
    "$TARGET_BIN" skill install --agent "$SKILL_AGENT"
  else
    "$TARGET_BIN" skill install
  fi
fi

case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo ""
    echo "Add ${INSTALL_DIR} to your PATH to run 'harmony-ops' directly:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
