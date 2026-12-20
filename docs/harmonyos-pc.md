# 鸿蒙 PC（HarmonyOS PC / HiShell）兼容说明

`harmony-ops` 在鸿蒙 PC 的系统终端（HiShell）里原生运行，发布产物为自签名静态二进制 `harmony-ops-<tag>-ohos-arm64.tar.gz`。本文说明适配原因、构建签名方式与已验证的行为。

## 为什么不能直接运行 Linux arm64 版本

| 现象 | 根因 | 处理 |
|---|---|---|
| `./harmony-ops` 报 `Permission denied`，`chmod +x` 无效 | HiShell 执行 ELF 时强制校验代码签名；未签名程序被直接拒绝 | 用 OpenHarmony SDK 的 `binary-sign-tool sign -selfSign 1` 自签名，签名后写入 `.codesign` 段 |
| 安装脚本报 `Unsupported OS: HarmonyOS` | Go/Linux 产物的 `uname -s` 是 `Linux`，而鸿蒙 PC 返回 `HarmonyOS` | `install.sh` 识别 `HarmonyOS`/`OpenHarmony` 并选择 `ohos-arm64` 资产 |
| `config set` / `config import` / `hmapp` 登录报 `link ... operation not permitted` | 用户目录是 hmdfs，不支持硬链接（`EPERM`） | `fsutil.LinkOrRename` 在硬链接不可用时降级为存在性检查 + 原子 rename |
| 权限位不生效或 `chmod` 报 `EPERM` | hmdfs 合成属主与权限位（文件显示 `0660`、目录显示 `2771`） | 私有目录/临时文件 `chmod` 改为尽力而为，不再因权限元数据失败中断 |
| 自升级后无法启动 | `upgrade` 把发布包里的未签名二进制覆盖到已签名安装上 | 升级按 `ohos-arm64` 资产下载；若当前安装带签名，拒绝用未签名二进制替换 |
| `doctor` 无法区分平台与签名状态 | 缺少运行时平台识别 | `distribution.OS()` 通过 `uname` 识别 `ohos`；`doctor` 输出 `cli.platform` 与 `cli.code_signature` |

鸿蒙 PC 的 `flock` 文件锁、符号链接、rename 和 HTTPS（含系统根证书）实测可用，无需额外适配。

## 安装

发布包含 `ohos-arm64` 资产后，直接使用与 macOS/Linux 相同的一键脚本：

```sh
curl -fsSL https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.sh | sh
```

`install.sh` 会自动识别 `HarmonyOS`，下载 `harmony-ops-<tag>-ohos-arm64.tar.gz` 并校验 `SHA256SUMS`，默认安装到 `~/.local/bin`。安装后可运行：

```sh
harmony-ops --version
harmony-ops doctor          # cli.platform=ohos, cli.code_signature=present
```

> 旧版本（≤ v0.4.0）的 Release 没有 `ohos-arm64` 资产。在首个带 `ohos-arm64` 资产的版本发布前，需手动下载/构建签名包完成一次安装；之后的 `harmony-ops upgrade` 会自动走 `ohos-arm64`。

## 构建与签名（维护者）

```sh
# 任意平台（macOS / Linux x86_64 / Linux arm64 / Windows / 鸿蒙 PC）直接一键打包全部 7 平台产物：
python3 scripts/package.py v0.4.1 --require-ohos
```

- 产物：`dist/v0.4.1/harmony-ops-v0.4.1-ohos-arm64.tar.gz`，并在 `SHA256SUMS` 中登记。
- 默认使用内置纯 Python 标准库实现 [scripts/ohos_selfsign.py](../scripts/ohos_selfsign.py)（基于 [SwimmingTiger/ohos-bst-light](https://github.com/SwimmingTiger/ohos-bst-light) `0BSD` 算法，零二进制依赖），自动对 `linux/arm64` 静态二进制注入 4 KiB `.codesign` fs-verity 自签名段并做完整性回检。若构建产物已带有合法的 self-sign 段（例如鸿蒙 PC 上的 Go 链接器会自动自签名），打包时直接复用该签名；已有但校验不通过的 `.codesign` 段会先剥离再重新签名。
- 如需改用官方 OpenHarmony `binary-sign-tool`，仍可通过 `BINARY_SIGN_TOOL=/path/to/binary-sign-tool` 或 `--sign-tool <path>` 显式指定，打包脚本会自动调用 `-selfSign 1` 并校验 `display-sign` 输出与 `.codesign` 摘要。
- 发布流水线（`.github/workflows/release.yml`）与 CI 打包校验（`.github/workflows/ci.yml`）均在标准 `ubuntu-latest` 上执行 `python3 scripts/package.py ... --require-ohos`，无需 arm64 runner 或 musl 运行时，每次发版自动生成已签名的 `ohos-arm64` 资产。

## 已验证项（鸿蒙 PC，HiShell / aarch64）

- 签名后的二进制在 hmdfs 工作区与 `~/.local/bin` 可直接执行，`--version`、`doctor`、`skill install` 正常。
- `config set`、`config init --scope global`、`config import certificate` 在 hmdfs 上成功（此前因硬链接 `EPERM` 失败）。
- `upgrade --file` 使用已签名 `ohos-arm64` 包升级成功，升级后仍为 `self-sign`，`skill sync` 正常。
- `upgrade --file` 使用未签名包时被拒绝，原有已签名二进制保持不变（`release binary is missing a HarmonyOS code signature; refusing to replace the signed installation`）。
- 模拟 Release API 运行 `install.sh`：正确识别 `HarmonyOS`、下载 `ohos-arm64` 资产并通过 SHA-256 校验。

## 已知限制

- hmdfs 不保留真实权限位：`.harmony-ops` 的私密权限（`0700`/`0600`）在 hmdfs 上显示为 `2771`/`0660`，由文件系统按当前用户合成；请依赖鸿蒙的账户与应用沙箱隔离，不要把凭证目录复制到公共可写目录。
- 并发首次导入在无硬链接文件系统上降级为“存在性检查 + rename”，极端并发下失去硬链接的原子排他保证；正常单用户 CLI 使用不受影响。
- `sideload build` 需要本机 PATH 中有 DevEco 命令行工具（`hvigorw`、`java`）；与平台本身兼容性无关，按原有方式准备即可。
