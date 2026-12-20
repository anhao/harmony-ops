# Copyright 2026 anhao <im@alone88.cn>
# SPDX-License-Identifier: Apache-2.0

"""Build single-binary CLI releases (with embedded AI Skill) and a Homebrew Formula.

Run from any directory with Python 3 and Go:
    python3 scripts/package.py v0.1.0
"""
import argparse
import gzip
import hashlib
import io
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import zipfile

import ohos_selfsign

ROOT = Path(__file__).resolve().parents[1]
REPO = "anhao/harmony-ops"

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("version")
parser.add_argument("--out", type=Path, default=ROOT / "dist")
parser.add_argument(
    "--sign-tool",
    default=os.environ.get("BINARY_SIGN_TOOL", ""),
    help="Optional path to official binary-sign-tool; defaults to built-in pure-Python ohos_selfsign",
)
parser.add_argument(
    "--require-ohos",
    action="store_true",
    help="Fail when the signed ohos-arm64 archive cannot be produced",
)
args = parser.parse_args()

if not re.fullmatch(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", args.version):
    parser.error("expected a stable tag such as v1.2.3")

version = args.version
plain_version = version[1:]
out = args.out.resolve() / version
out.mkdir(parents=True, exist_ok=True)


def write_tar_gz(dest: Path, binary_name: str, data: bytes) -> None:
    buf = io.BytesIO()
    with gzip.GzipFile(filename="", mode="wb", fileobj=buf, mtime=0) as gz:
        with tarfile.open(fileobj=gz, mode="w") as tf:
            info = tarfile.TarInfo(name=binary_name)
            info.size = len(data)
            info.mode = 0o755
            info.mtime = 0
            info.uid = 0
            info.gid = 0
            info.uname = ""
            info.gname = ""
            tf.addfile(info, io.BytesIO(data))
    dest.write_bytes(buf.getvalue())


def write_zip(dest: Path, binary_name: str, data: bytes) -> None:
    with zipfile.ZipFile(dest, "w") as archive:
        info = zipfile.ZipInfo(binary_name)
        info.create_system = 3
        info.external_attr = 0o100755 << 16
        archive.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)


def find_external_sign_tool(explicit: str) -> Path | None:
    if not explicit:
        return None
    candidate = Path(explicit).expanduser()
    if not (candidate.is_file() and os.access(candidate, os.X_OK)):
        raise SystemExit(f"error: --sign-tool / BINARY_SIGN_TOOL is not an executable file: {candidate}")
    return candidate


def sign_ohos_binary(binary: Path, external_tool: Path | None) -> bytes:
    """Self-sign an ELF64 binary for HarmonyOS PC and verify its .codesign section."""
    data = binary.read_bytes()
    # Toolchains with built-in HarmonyOS self-signing (e.g. HarmonyOS-patched Go)
    # already produce a valid .codesign section; keep it instead of re-signing.
    if ohos_selfsign.is_selfsigned(data):
        return data
    if external_tool is None:
        signed_data = ohos_selfsign.sign_or_reuse(data)
        ohos_selfsign.verify_selfsign(signed_data)
        return signed_data

    signed = binary.with_name(binary.name + ".signed")
    subprocess.run(
        [
            str(external_tool),
            "sign",
            "-selfSign",
            "1",
            "-inFile",
            str(binary),
            "-outFile",
            str(signed),
        ],
        check=True,
    )
    if not signed.is_file():
        raise RuntimeError("binary-sign-tool did not produce a signed binary")
    shown = subprocess.run(
        [str(external_tool), "display-sign", "-inFile", str(signed)],
        text=True,
        capture_output=True,
    )
    output = shown.stdout + shown.stderr
    if shown.returncode != 0 or "self-sign" not in output:
        raise RuntimeError("binary-sign-tool signature verification failed:\n" + output.strip())
    data = signed.read_bytes()
    ohos_selfsign.verify_selfsign(data)
    return data


def render_formula(tag: str, ver: str, digests: dict[str, str]) -> str:
    base = f"https://github.com/{REPO}/releases/download/{tag}"
    return f"""class HarmonyOps < Formula
  desc "CLI and AI Skill for operating HarmonyOS apps on Huawei AppGallery Connect"
  homepage "https://github.com/{REPO}"
  version "{ver}"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "{base}/harmony-ops-{tag}-darwin-arm64.tar.gz"
      sha256 "{digests['darwin-arm64']}"
    end
    on_intel do
      url "{base}/harmony-ops-{tag}-darwin-amd64.tar.gz"
      sha256 "{digests['darwin-amd64']}"
    end
  end

  on_linux do
    on_arm do
      url "{base}/harmony-ops-{tag}-linux-arm64.tar.gz"
      sha256 "{digests['linux-arm64']}"
    end
    on_intel do
      url "{base}/harmony-ops-{tag}-linux-amd64.tar.gz"
      sha256 "{digests['linux-amd64']}"
    end
  end

  def install
    bin.install "harmony-ops"
  end

  def caveats
    <<~EOS
      To install the embedded AI Skill into your agent directories, run:
        harmony-ops skill install

      After future Homebrew upgrades, sync the Skill files with:
        harmony-ops skill sync
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{{bin}}/harmony-ops --version")
  end
end
"""


sums: list[str] = []
digests: dict[str, str] = {}

with tempfile.TemporaryDirectory(dir=out) as tmp:
    stage = Path(tmp)
    for system in ("darwin", "linux", "windows"):
        for arch in ("arm64", "amd64"):
            env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0")
            binary = "harmony-ops.exe" if system == "windows" else "harmony-ops"
            built = stage / f"{system}-{arch}-{binary}"
            subprocess.run(
                [
                    "go",
                    "build",
                    "-trimpath",
                    "-buildvcs=false",
                    "-ldflags",
                    f"-s -w -buildid= -X harmony-ops/internal/distribution.Version={version}",
                    "-o",
                    built,
                    "./cmd/harmony-ops",
                ],
                cwd=ROOT,
                env=env,
                check=True,
            )
            ext = "zip" if system == "windows" else "tar.gz"
            filename = f"harmony-ops-{version}-{system}-{arch}.{ext}"
            archive_path = stage / filename
            data = built.read_bytes()
            if ext == "zip":
                write_zip(archive_path, binary, data)
            else:
                write_tar_gz(archive_path, binary, data)
            digest = hashlib.sha256(archive_path.read_bytes()).hexdigest()
            digests[f"{system}-{arch}"] = digest
            sums.append(f"{digest}  {filename}")

    # HarmonyOS PC (HiShell) only executes ELF binaries carrying a valid code
    # signature. Reuse the static linux/arm64 binary and self-sign it using the
    # built-in pure-Python ohos_selfsign signer (or explicit --sign-tool).
    external_tool = find_external_sign_tool(args.sign_tool)
    ohos_binary = stage / "linux-arm64-harmony-ops"
    signed_data = sign_ohos_binary(ohos_binary, external_tool)
    filename = f"harmony-ops-{version}-ohos-arm64.tar.gz"
    archive_path = stage / filename
    write_tar_gz(archive_path, "harmony-ops", signed_data)
    digest = hashlib.sha256(archive_path.read_bytes()).hexdigest()
    digests["ohos-arm64"] = digest
    sums.append(f"{digest}  {filename}")

    (stage / "SHA256SUMS").write_text("\n".join(sorted(sums)) + "\n", encoding="ascii")
    (stage / "harmony-ops.rb").write_text(
        render_formula(version, plain_version, digests), encoding="utf-8"
    )
    for file in [
        *stage.glob("*.tar.gz"),
        *stage.glob("*.zip"),
        stage / "SHA256SUMS",
        stage / "harmony-ops.rb",
    ]:
        file.replace(out / file.name)

print(out)
