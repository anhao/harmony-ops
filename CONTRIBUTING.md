# 贡献指南（Contributing）

感谢你关注并参与 **Harmony Ops** 的共建！无论是提交 Issue 反馈问题、补充 AI Agent 适配、完善文档与 Skill，还是新增/优化华为 AppGallery Connect（AGC）与鸿蒙 PC 工作流，我们都非常欢迎。

- **主社区仓库（AtomGit）**：https://atomgit.com/qq_15502821/harmony-ops
- **镜像仓库（GitHub）**：https://github.com/anhao/harmony-ops

---

## 一、快速开始（本地开发环境）

### 环境要求

- **Go**：版本与 [go.mod](go.mod) 保持一致
- **golangci-lint**：用于静态检查与版权头校验
- **Python 3**：用于 `scripts/package.py` 与纯 Python 鸿蒙 PC `.codesign` 自签名脚本

### 常用命令

```sh
# 本地编译（修改 skills/harmony-ops/ 后需重新编译以嵌入最新 Skill）
go build -o bin/harmony-ops ./cmd/harmony-ops

# 运行全部测试
go test -race ./...
```

---

## 二、开发与安全规范（PR 必查项）

为了让 CLI 契约稳定、AI Agent 可靠调用并保障用户凭证安全，提交 PR 前请确认满足以下约定：

1. **开源版权头（CI 强制校验）**
   - 所有新增或修改的 `.go`、`.py`、`.sh`、`.ps1` 文件必须包含 Apache-2.0 版权头（参见 `internal/distribution/license_header_test.go` 与 `.golangci.yml`）：
     - Go 文件：
       ```go
       // Copyright 2026 anhao <im@alone88.cn>
       // SPDX-License-Identifier: Apache-2.0
       ```
     - Python / Shell / PowerShell 文件：
       ```python
       # Copyright 2026 anhao <im@alone88.cn>
       # SPDX-License-Identifier: Apache-2.0
       ```
2. **CLI 输出与安全契约**
   - 业务命令成功时仅向 `stdout` 输出纯 JSON；失败时向 `stderr` 输出结构化错误并返回非零退出码（严禁往 `stdout` 混入日志或普通文本）。
   - 严禁打印或记录私钥、Client Secret、Access Token、预签名上传/下载 URL。
   - 华为长整型 ID（如 `appId`、`versionId`、`packageId`、`certId`、`profileId`）统一保留字符串精度。
   - 不可逆或立即对外生效的操作（如 `release submit`、`withdraw`、`unpublish`、发布证书创建等）必须保留严格防护。
3. **测试数据脱敏**
   - 单元测试夹具中的 `appId`、包名、应用名、版本号等必须使用占位值（如 `app-1`、`com.example.app`、`示例应用`、`2.0.0`），切勿提交真实线上应用信息或真实凭证。
4. **架构边界与零依赖原则**
   - `harmony-ops` 保持单文件二进制、零外部运行时依赖定位，不在 Go 代码中封装外部包管理器（如 `npm install -g`）自动安装，也不向仓库提交大体积预编译二进制。
   - 应用级命令在未显式传 `--app-id` 时应兼容读取 `.harmony-ops/project.json` 默认配置；涉及工程识别时统一走 `internal/project.Detect` 以兼容原生 ArkTS、Flutter、React Native、uni-app 与自定义目录。
5. **内嵌 AI Skill 同步**
   - 新增或变更高层工作流、参数行为时，请同步更新 [skills/harmony-ops/SKILL.md](skills/harmony-ops/SKILL.md)（保持精炼，仅放路由与护栏）及对应的 `skills/harmony-ops/references/*.md`。

---

## 三、新手推荐的首个 PR：新增 AI Agent 适配

如果你想为自己常用的 AI 编程/办公工具添加一键 Skill 安装支持，改动非常轻量：

1. 在 [internal/skill/agents.go](internal/skill/agents.go) 的 `SupportedAgents` 按字母序添加一条 `AgentSpec`（注明 `Name`、`DisplayName`、`ProjectSkillsDir`、`GlobalSkillsDir`、`DetectDirs`）；
2. 在 [internal/skill/skill_test.go](internal/skill/skill_test.go) 补充对应的注册与自动检测断言；
3. 同步更新 [README.md](README.md) 与 [AGENTS.md](AGENTS.md) 中的支持 Agent 数量。

---

## 四、提交与 PR 流程

1. Fork 仓库并基于最新 `main` 创建语义化特性分支（如 `feat/xxx`、`fix/xxx`、`docs/xxx`）；
2. 推荐使用 Conventional Commits 风格编写提交信息（`feat:` / `fix:` / `docs:` / `refactor:` / `test:` / `ci:`）；
3. 提交前在本地跑完以下全部验证命令（与 CI 门禁一致）：
   ```sh
   golangci-lint run ./...
   go vet ./...
   go test -race ./...
   sh -n install.sh
   python3 -m py_compile scripts/ohos_selfsign.py scripts/package.py scripts/sync_atomgit_release.py
   go build -o bin/harmony-ops ./cmd/harmony-ops
   ```
4. 在 AtomGit（或 GitHub）发起 Pull Request，描述清楚**背景问题、改动点、本地验证方式**，并在需要时关联对应 Issue（如 `Fixes #12`）。
5. 建议同时在 [CHANGELOG.md](CHANGELOG.md) 的 `## [Unreleased]` 下补充一行简明变更说明。发版时，AtomGit 版本页链接使用 `https://atomgit.com/qq_15502821/harmony-ops/releases/vX.Y.Z`，例如 [v0.4.4](https://atomgit.com/qq_15502821/harmony-ops/releases/v0.4.4)。安装脚本和同步脚本按版本查询时仍使用 OpenAPI 的 `/releases/tags/{tag}` 路径。

---

## 五、开源协议

本项目遵循 [Apache-2.0](LICENSE) 开源协议。向本仓库提交贡献即表示你同意你的代码按 Apache-2.0 协议开源分发。
