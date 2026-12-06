"""Build portable CLI + Skill bundles. Run from any directory with Python 3 and Go."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
SKILL = ROOT / "skills/harmony-ops"
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("version")
parser.add_argument("--out", type=Path, default=ROOT / "dist")
args = parser.parse_args()
if not re.fullmatch(r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)", args.version):
    parser.error("expected a stable tag such as v1.2.3")
version = args.version
out = args.out.resolve() / version
out.mkdir(parents=True, exist_ok=True)
description = (SKILL / "SKILL.md").read_text().split("---", 2)[1]
entry = f"""---{description}---

先读本 Skill 同目录的 `CURRENT`，取得当前版本号，再读取 `versions/<版本号>/GUIDE.md`。其中的相对引用以该版本目录为基准。
在用户的应用工程目录执行命令，使用本 Skill 顶层的 `harmony-ops`（Windows 用 `harmony-ops.exe`）的绝对路径。
用户要求升级时先执行 `upgrade --check`，国内节点加 `--source atomgit`。执行 `upgrade` 后重新读取 CURRENT 和对应版本的指引。
"""
sums = []
with tempfile.TemporaryDirectory(dir=out) as tmp:
    stage = Path(tmp)
    for system in ("darwin", "windows"):
        for arch in ("arm64", "amd64"):
            env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0")
            binary = "harmony-ops.exe" if system == "windows" else "harmony-ops"
            for name, pkg in (("launcher", "bundle-launcher"), ("cli", "harmony-ops")):
                subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags",
                                f"-s -w -buildid= -X harmony-ops/internal/distribution.Version={version}",
                                "-o", stage / name, f"./cmd/{pkg}"], cwd=ROOT, env=env, check=True)
            filename = f"harmony-ops-{version}-{system}-{arch}.zip"
            version_dir = f"versions/{version}/"
            files = {"CURRENT": (version + "\n").encode(), "SKILL.md": entry.encode(),
                     binary: (stage / "launcher").read_bytes(),
                     version_dir + binary: (stage / "cli").read_bytes()}
            for file in sorted(SKILL.rglob("*.md")):
                path = file.relative_to(SKILL).as_posix()
                files[version_dir + ("GUIDE.md" if path == "SKILL.md" else path)] = file.read_bytes()
            with zipfile.ZipFile(stage / filename, "w") as archive:
                for path, data in sorted(files.items()):
                    info = zipfile.ZipInfo("harmony-ops/" + path)
                    info.create_system = 3
                    info.external_attr = (0o100755 if path.endswith(binary) else 0o100644) << 16
                    archive.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)
            digest = hashlib.sha256((stage / filename).read_bytes()).hexdigest()
            sums.append(f"{digest}  {filename}")
    (stage / "SHA256SUMS").write_text("\n".join(sorted(sums)) + "\n", encoding="ascii")
    for file in [*stage.glob("*.zip"), stage / "SHA256SUMS"]:
        file.replace(out / file.name)
print(out)
