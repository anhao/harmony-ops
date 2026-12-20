# AGENTS.md

`harmony-ops` 仓库的 AI 编码协作指南。

## 项目概览

`harmony-ops` 是一个 CLI-First 的 Go 工具（Cobra），内置 AI Skill（`skills/harmony-ops/`），用于通过华为 AppGallery Connect（AGC）运营鸿蒙应用与元服务。

### 核心目录说明

- `cmd/harmony-ops/` — CLI 入口。
- `internal/cli/` — Cobra 命令定义、根/子命令帮助分组（`Recommended Workflows` 与 `Connect API Operations`）、参数解析与默认 `--app-id` 解析。
- `internal/operations/` — 数据驱动的华为 Connect API 目录（`catalog.json`）及通用 HTTP 请求执行。
- `internal/connect/` — Service Account RSA 签名、API Client / OAuth Token 鉴权与 HTTP 传输。
- `internal/config/` — 私有凭证与签名材料存储（`0700`/`0600`、自动 `.gitignore`）以及项目默认配置（`.harmony-ops/project.json`）。
- `internal/project/` — 多框架鸿蒙工程自动识别（原生 ArkTS、Flutter `ohos/`、React Native `harmony/`/`ohos/`、uni-app `manifest.json`/`harmony-configs/` 及自定义 `harmony-dir`）。
- `internal/doctor/` — 只读环境、凭证、证书/Profile 有效期预警与 Skill 状态体检。
- `internal/provisioning/` 与 `internal/signing/` — 发布证书复用与防重入锁（`cert ensure`）、CMS 验签 Profile 下载与构建清单生成（`provision profile-fetch`）。
- `internal/release/`、`internal/upload/`、`internal/reports/`、`internal/apps/`、`internal/games/` — 高层业务工作流实现。
- `internal/skill/` 与 `skills/embed.go` — 通过 `//go:embed` 将 Skill 内嵌进二进制，使用 `~/.harmony-ops/skill-store/harmony-ops` + 软链优先（失败回退复制）分发到 53 个 AI Agent。
- `internal/upgrade/` 与 `internal/distribution/` — 单文件二进制自升级（默认 `auto`：AtomGit 优先、GitHub 回退）、SHA-256 校验、Homebrew 路径识别与升级后自动 `skill sync`；`distribution.OS()` 识别鸿蒙 PC（`uname` 为 `HarmonyOS` → `ohos`）并校验 `.codesign` 段，防止用未签名包替换签名安装。
- `internal/fsutil/` — hmdfs 等受限文件系统的降级封装（硬链接不可用时存在性检查 + rename 发布，chmod 不可用时尽力而为）。
- `scripts/package.py`、`scripts/ohos_selfsign.py`、`scripts/sync_atomgit_release.py`、`install.sh`、`install.ps1` — 7 平台单文件打包（含纯 Python 鸿蒙 PC `.codesign` 自签名）、Homebrew Formula 生成、AtomGit Release 同步与跨平台一键安装脚本。

## 核心约束

1. **CLI-First 与内嵌 Skill 同步**：`skills/harmony-ops/SKILL.md` 及 `references/*.md` 通过 `skills/embed.go` 编译进二进制。保持 `SKILL.md` 精炼（只放路由表、工作流顺序与风控护栏，具体命令参数留给 `--help`），修改 Skill 文档后需重新编译 `./bin/harmony-ops`。
2. **输出与安全契约**：
   - 业务命令成功时向 `stdout` 输出 JSON，失败时向 `stderr` 输出结构化错误并返回非零退出码。
   - 严禁打印或记录私钥、client secret、access token 或预签名上传 URL。
   - 华为长整型数字标识符必须保持字符串精度。
   - 对外生效或不可逆操作（如 `release submit`、`withdraw`、`unpublish`、发布证书 `cert-create` 等）必须保留严格防护。
3. **默认 `app-id` 与多框架兼容**：
   - 应用级高层命令及必填 `appId!` 的接口命令，在未传 `--app-id` 时应自动读取 `.harmony-ops/project.json` 中的默认 `app-id`（显式传参始终优先）。
   - 依赖工程结构的命令（`doctor`、`provision profile-fetch`）必须统一走 `internal/project.Detect`，确保原生、Flutter、React Native、uni-app 与自定义 `harmony-dir` 均可正常识别。
4. **Lint 与版权头校验**：
   - 所有 `.go`、`.py`、`.sh`、`.ps1` 文件必须通过 `.golangci.yml`（`goheader` + `govet` + `staticcheck` + `ineffassign` + `unused`）及 `internal/distribution/license_header_test.go` 校验。
5. **发版与仓库地址规范**：
   - 正式发版使用严格 SemVer 标签 `vX.Y.Z`（如 `v0.1.0`），由 `.github/workflows/release.yml` 调用 `scripts/package.py` 打包发布。
   - 仓库地址统一指向 `github.com/anhao/harmony-ops` 与 `atomgit.com/qq_15502821/harmony-ops`。
   - 鸿蒙 PC（HiShell）只执行带 `.codesign` 签名的 ELF：`scripts/package.py` 默认通过内置纯 Python `scripts/ohos_selfsign.py`（也支持 `--sign-tool` 指定官方 `binary-sign-tool`）跨平台生成并校验 `ohos-arm64` 资产，在 `ubuntu-latest` 发布流水线与 CI 打包检查中均以 `--require-ohos` 强制产出并登记进 `SHA256SUMS`，详见 `docs/harmonyos-pc.md`。

## 提交前验证命令

```sh
golangci-lint run ./...
go vet ./...
go test -race ./...
sh -n install.sh
python3 -m py_compile scripts/package.py scripts/sync_atomgit_release.py
go build -o bin/harmony-ops ./cmd/harmony-ops
```
