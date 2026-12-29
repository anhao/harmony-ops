<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/logo-dark.svg">
    <img src="docs/brand/logo.svg" alt="Harmony Ops" width="420">
  </picture>
</h1>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-blue.svg" alt="License: Apache-2.0"></a>
  <a href="https://atomgit.com/qq_15502821/harmony-ops/releases"><img src="https://img.shields.io/github/v/release/anhao/harmony-ops?label=Release" alt="Release"></a>
  <a href="https://atomgit.com/qq_15502821/harmony-ops"><img src="https://img.shields.io/badge/AtomGit-qq__15502821%2Fharmony--ops-orange" alt="AtomGit"></a>
</p>

**Harmony Ops** 是面向 AI Agent 和开发者的命令行工具（CLI），可通过华为 AppGallery Connect（AGC）在华为应用市场发布和运营鸿蒙应用与元服务。工具以单个可执行文件分发，内置完整 AI Skill，无需安装 Go。

- **多框架工程自动识别**：开箱兼容原生 ArkTS / DevEco（`AppScope/app.json5`）、Flutter（`ohos/`）、React Native（`harmony/`）、uni-app（`manifest.json` / `harmony-configs/`）及自定义多仓库子目录。
- **审核风险智能预检**：提交前统一检查隐私/PAC、权限与离线声明冲突、签名材料泄露、ArkUI 交互反模式、真机验收证据和差异化能力声明；加 `--online` 再合并 AGC 版本状态与商店更新文案。
- **分工清晰**：专注 AGC 上架与运营（凭证、签名证书/Profile、传包编译、提审与审拒排查、数据报表、评论质量、内测、域名、内购商品与游戏回调）以及社区渠道分发；代码编写、UI 调试、本地 `.app` 编译与运行截屏**推荐**配合 [`devecocli`](https://atomgit.com/openharmony-sig/deveco-cli)（非强制，同样兼容 DevEco Studio 及对应框架构建工具）。

安装完成后，在你的应用工程目录打开 AI 会话，可以直接说：
- “带我配置华为凭证，先体检一下当前工程，看看我有哪些应用。”
- “查一下上周下载量和用户数，跟前一周对比有没有变好。”
- “应用审核被拒了，帮我查一下版本状态和未处理的问题工单。”
- “检查一下当前版本能不能提审。”
- “替我准备这个项目的发布证书和 Profile。”
- “检查鸿蒙 PC 的 Developer ID 签名，打一个可侧载的安装包。”

> 首次配置华为凭证可参考 [新手配置指南](docs/first-use.md)（含 Service Account 与 API Client 创建入口、文件导入和首次只读验证）。

## 核心功能一览

覆盖 **20 个命令组、140+ 子命令**，所有业务命令统一输出 JSON（stdout）与结构化错误（stderr），便于 AI 与脚本可靠调用。

### 发版与核心运营

| 功能模块 | 命令组 | 核心能力 | 鉴权凭证 |
|---|---|---|---|
| **环境与工程体检** | `doctor` | 一键只读检查工程框架、包名、凭证有效性、默认证书与 Profile 有效期预警、Keystore 与 Skill 状态；`--verify` 做在线连通性探测 | 本地 / 可选在线 |
| **审核风险预检** | `precheck` | 离线检查工程与 PAC/权限、签名凭证的 Git 状态、`--package` 指定的发布包、ArkUI 链式弹层风险和设备测试源；可选读取真机验收证据。`--strict` 对警告也返回非零，`--online` 合并版本状态、商店更新文案和隐私政策绑定状态 | 本地 / 可选在线 |
| **应用与商店资料** | `app` | 列出应用（`list`）、包名查 App ID（`resolve`）、快捷建应用（`create`）、**内置华为官方分类 ID 查询**（`categories`）、基础资料与文案截图、**免浏览器创建并绑定托管隐私政策**（`privacy-create`）、**一步上传并绑定受限权限使用场景视频**（`permission-video`）、**`pac.json5` 隐私清单生成与离线校验**（`pac-init` / `pac-check`）、**免浏览器年龄分级**（`age-rating`，内置 41 题中文应用问卷）、按标签查资质（`required-qualifications --tag-id`）、**审拒问题工单**（`issues`）、预约/分阶段、撤审、下架 | Service Account / API Client（年龄分级仅 API Client） |
| **版本状态与提审** | `release` | 查各版本状态（`status`）、**只读提审前检查**（`check`）、校验后安全提交商用审核（`submit`，支持预约与分阶段） | Service Account / API Client |
| **传包与素材上传** | `upload` | 上传商用 `.app` 包/测试包/商店素材；`upload file` 预传自动暂存记录（`upload list` / `upload prune`）；`upload bind` 与 `upload file --bind-package`（支持 `--reuse-staged` 防重传）复用 `objectId` 关联版本并轮询编译结果 | Service Account / API Client |
| **[鸿蒙 PC 本地安装（侧载）](skills/harmony-ops/references/sideload.md)** | `sideload` | 检查 `2in1`、`installerMode` 和 Developer ID 证书与 Profile（`check`），调用 Hvigor 打包并验签（`build`），验签后可复制到共享目录并引导用户在 PC 确认安装（`install`） | 本地签名材料与 DevEco SDK，无需 AGC 接口凭证 |
| **证书管理** | `cert` | 查询发布证书 / **Developer ID 证书**（`list --type release|developer-id`）、**防重复创建与公钥复用**（`ensure --type release|developer-id`）、设置项目/全局默认生产证书（`set-default`） | Service Account / API Client |
| **Profile 与设备/ACL** | `provision` | 查询/快捷申请/删除 Profile（含 **Developer ID 发布 Profile `provisionType=9`**）、**验签下载并校验工程包名生成构建清单**（`profile-fetch`，透出 `distributionType`）、调试设备管理、受限 ACL 申请与跟踪、证书指纹管理 | Service Account / API Client |
| **报表与运行质量** | `reports` | **下载/用户/安装失败/元服务分发报表**（`read`，UTC 自动分窗、支持 `--compare` 同比与 CSV/Excel 导出）；崩溃/冻屏/内存泄漏趋势；**APMS 符号表上传与断点续通知**（`upload-symbols` / `resume-symbols`） | 分发报表：SA / API Client；质量与符号表：API Client |

### 商店、测试、元服务与游戏专项

| 功能模块 | 命令组 | 核心能力 | 鉴权凭证 |
|---|---|---|---|
| **内测 / 公测分发** | `testing` | 测试版本全生命周期、上架自检（`self-check`）、测试群组与成员、邀请通知、邀请码、公开测试链接、测试反馈（27 个子命令） | Service Account / API Client |
| **评论与评分运营** | `comments` | 查询用户评论/评分（支持 `--days`/`--from`/`--to`/`--country`，自动转 13 位毫秒时间戳与超 90 天分段合并）、单条评论详情、快捷回复用户评论（`--review-id`/`--content`/`--country`/`--lang`，自动归一化 `zh-CN`→`zh`） | API Client |
| **元服务域名配置** | `domain` | 查配额与现状、下载域名校验文件、预检查业务域名、新增/更新服务器与业务域名 | Service Account / API Client |
| **内购商品与促销** | `products` | 商品图片上传、单条/批量创建与更新、提交审核、激活/去激活、订阅分组与等级、促销活动上下线（22 个子命令） | API Client / OAuth Client |
| **后台资源包** | `assets` | 资源包版本管理、**申请/上传/确认一体化传包**（`upload-file`）、文件列表与发布 | API Client |
| **游戏在玩与商城** | `game` | 同步游戏图片/视频资源（`sync-resources`）；启动本地验签回调网关（`serve`）对接华为在玩查询与道具商城下单 | API Client + 游戏签名私钥 |

### 鸿蒙 PC 本地打包与安装

在支持本地安装的 PC 产品上配置 Developer ID 签名和 `buildOption.packOptions.installerMode: true`，确保入口模块的 `deviceTypes` 包含 `2in1`。下面以名为 `pc` 的产品为例。参考[开发、签名与安装指南](skills/harmony-ops/references/sideload.md)准备 Hvigor、Java 和 SDK。

> 现阶段华为对 **Developer ID 证书（`certType: 6`）** 与 **Developer ID 发布 Profile（`provisionType: 9`）** 实行白名单准入，请先按[华为官方文档](https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/hdc-developerid-cert-0000002794640291)向 `agconnect@huawei.com` 发送邮件申请白名单。开通后可直接通过 CLI 申请与拉取：

```sh
# 1. 申请或复用 Developer ID 证书与 Profile（已开通白名单后）
harmony-ops cert ensure --type developer-id --csr devid.csr --name "MyPC_DevID"
harmony-ops provision profile-create --name "MyPC_DevID_Profile" --type developer-id --cert-id <CERT_ID>
harmony-ops provision profile-fetch --profile-id <PROFILE_ID> --product pc

# 2. 本地验签打包与侧载安装检查
harmony-ops sideload check --product pc
harmony-ops sideload build --product pc
# 将 --file 替换为上一步 JSON 中的 file，也可直接检查已有的本地安装包
harmony-ops sideload install --file "/path/to/demo.app"
```

可以加 `--to <已有目录>` 将验签后的包复制到移动存储或共享目录。`awaiting_user_install` 表示待用户在鸿蒙 PC 双击安装包并确认。若希望将开源应用收录到 [hmapp.atomgit.com](https://hmapp.atomgit.com)，可在[投稿命令](skills/harmony-ops/references/hmapp.md)中加 `--sideload`，从验签后的安装包读取包名和版本。

### 第三方社区渠道（非华为官方 AppGallery）

| 功能模块 | 命令组 | 核心能力 | 鉴权凭证 |
|---|---|---|---|
| **鸿蒙 PC 开源软件索引** | `hmapp` | 对接社区站点 [hmapp.atomgit.com](https://hmapp.atomgit.com) OpenAPI v1：浏览器设备码免密登录（`login`/`logout`/`whoami`）、应用与许可证查询（`apps`/`app`/`licenses`）、站内传 `.app`/图标/截图并自动判定新建或更新投稿（`submit`，支持 `--dry-run`）、查审核结果与撤回（`submissions`/`status`/`withdraw`）、社区评论查询与回复（`comments`） | 独立 AtomGit 设备码 OAuth Token（存于 `.harmony-ops/channels/hmapp/`，与华为官方凭证完全隔离） |

### 本地配置与维护

| 功能模块 | 命令组 | 核心能力 |
|---|---|---|
| **凭证与项目配置** | `config` | 私有目录存储（`0700`/`0600` + 自动 `.gitignore`）、导入/解析凭证与签名材料、绑定项目默认 `app-id` / `project-id` / `harmony-dir` |
| **AI Skill 管理** | `skill` | 将内置 Skill 软链接入 **53 个 AI Agent**（`install` / `sync` / `status` / `uninstall` / `agents`），支持全局、项目级 `--project` 与自定义 `--path` |
| **版本自升级** | `upgrade` | 检查并原子升级稳定版 CLI，自动同步已注册的 AI Skill |
| **官方文档 AI 检索** | `knowledge` | 无需凭证，一站式检索华为官方鸿蒙文档：`knowledge search` 走[开发者知识 MCP](https://developer.huawei.com/consumer/cn/doc/start/hosknowledgemcp-0000002664603963)（searchDocuments/getDocumentsById，与官网同步 ≤30 分钟）、`knowledge doc` 按标识取全文（单次 ≤10 篇）、`knowledge llms` 列出 [llms.txt 文档索引](https://developer.huawei.com/consumer/cn/doc/start/llms-0000002670606713)二级索引、`knowledge mcp-config` 输出各 AI 客户端可直接粘贴的 MCP 配置（JSON/TOML） |

## 快速开始

### 1. 安装 CLI 与内置 AI Skill

#### 方式一：直接让 AI Agent 帮你安装（推荐）

复制下面这段提示词发给你的 AI Agent（Claude Code、Codex、Cursor、Trae、OpenCode、Antigravity 等均可）：

```text
请帮我安装 harmony-ops（华为 AppGallery Connect 鸿蒙应用上架运营 CLI 与 AI Skill）：
1. 根据当前操作系统执行官方一键安装脚本（优先国内 AtomGit 节点，不可用时改用 GitHub 主站）：
   - macOS / Linux：curl -fsSL https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.sh | sh
     （备用：curl -fsSL https://raw.githubusercontent.com/anhao/harmony-ops/main/install.sh | sh）
   - Windows PowerShell：irm https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.ps1 | iex
     （备用：irm https://raw.githubusercontent.com/anhao/harmony-ops/main/install.ps1 | iex）
2. 检查安装目录是否已在 PATH 中，然后执行 `harmony-ops --version` 和 `harmony-ops skill status` 确认 CLI 与 Skill 均已就绪。
3. 在当前目录运行一次只读的 `harmony-ops doctor`，告诉我当前工程的识别结果、还缺哪些华为凭证，以及下一步操作建议。
```

#### 方式二：终端手动安装

安装脚本默认按 `auto` 策略优先从 [AtomGit 国内节点](https://atomgit.com/qq_15502821/harmony-ops/releases) 下载，失败自动回退 [GitHub 主站](https://github.com/anhao/harmony-ops/releases)，并校验 `SHA256SUMS`。

**macOS / Linux（推荐）**

```sh
# 国内优先（AtomGit）
curl -fsSL https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.sh | sh

# GitHub
curl -fsSL https://raw.githubusercontent.com/anhao/harmony-ops/main/install.sh | sh
```

或使用 Homebrew：

```sh
brew install anhao/tap/harmony-ops
harmony-ops skill install
```

**Windows（PowerShell）**

```powershell
# 国内优先（AtomGit）
irm https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.ps1 | iex

# GitHub
irm https://raw.githubusercontent.com/anhao/harmony-ops/main/install.ps1 | iex
```

Windows 脚本会自动安装到 `%LOCALAPPDATA%\harmony-ops\bin`、写入用户 `PATH` 并注册内置 Skill。

**鸿蒙 PC（HiShell）**

与 macOS / Linux 使用同一安装脚本：脚本会识别 `HarmonyOS` 并下载自签名的 `ohos-arm64` 产物（HiShell 只执行带 `.codesign` 签名的 ELF）。详见 [鸿蒙 PC 兼容说明](docs/harmonyos-pc.md)。

```sh
curl -fsSL https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.sh | sh
```

### 2. 导入华为开发者凭证

登录 [HarmonyOS 开发者中心](https://developer.huawei.com/consumer/cn/) 后，在控制台进入 **开发者管理 → 凭证 → 开发者级凭证**（无需选择项目），按业务下载「服务账号凭证」（`…private.json`）或「API 客户端凭证」（`agc-apiclient-….json`），然后导入本机私有目录（或直接把本地文件路径告诉 AI）：

```sh
# 全局共享（写入 ~/.harmony-ops/）或项目独立（默认写入 ./.harmony-ops/）
harmony-ops config import service-account /path/to/private.json --scope global
harmony-ops config import api-client /path/to/agc-apiclient.json --scope project
```

### 3. 一键体检并绑定当前工程

进入应用工程根目录执行 `doctor`，一次性检查工程类型、包名、凭证、证书/Profile 有效期与 Skill 状态：

```sh
harmony-ops doctor
harmony-ops doctor --verify             # 追加只读在线连通性验证
harmony-ops app list                    # 查看账号下的应用与 App ID
harmony-ops config set app-id APP_ID    # 绑定当前工程默认 App ID
```

绑定默认 `app-id` 后，当前工程内执行 `release`、`reports read`、`upload file`、`provision profile-fetch` 等命令均可免传 `--app-id`（显式传参优先）。若自定义多仓库把鸿蒙代码放在非标准子目录，可用 `harmony-ops config set harmony-dir <subdir>` 指定。

## 常用工作流示例

### 提交前审核风险预检

```sh
# 离线只读，无需凭证
harmony-ops precheck

# 明确指定本次准备上传的发布包
harmony-ops precheck --package build/outputs/release/app-release-signed.app

# 可选：要求本地真机验收证据，关键场景全部状态为 pass
harmony-ops precheck --require-evidence \
  --scenario login-flow \
  --scenario core-create-flow

# 补充只读 AGC 状态和商店更新文案；警告也作为非零退出
harmony-ops precheck --online --strict
```

默认仅 `fail` 返回非零退出码，`--strict` 也拦截 `warn`。`info` 是建议，不扣分，在任何模式下都不阻断。`pass` 和 `skip` 分别表示检查通过和跳过。JSON 报告包含证据位置、处理建议、分项计数和 0–100 分的参考评分。

未指定目标包时仅提示候选，历史包不能证明本次发布包已签名。缺少 PAC、疑似特殊 API 漏声明或同一调用链重复绑定弹层需要人工复核。签名凭证只有在 Git 暂存区或 HEAD 中确认存在固定值才阻断。设备验收证据默认跳过。详见[预检指南、逐项等级变更及官方依据](docs/review-precheck.md)。

### 查询状态、审拒排查与运营报表

```sh
harmony-ops release status
harmony-ops app issues
harmony-ops reports read --kind downloads --days 7 --compare
harmony-ops reports read --kind users --dimension account --format EXCEL --out-dir ./exports
```

- `reports read` 按 UTC 统计（默认到昨天），支持 `--filter appVersion=1.0.0` 等条件过滤；超出单次窗口自动分窗拉取，对比结果保留原始行，日活与累计用户保留逐日值。

### 准备发布证书与签名 Profile

```sh
# 1. 查看已有发布证书并设为默认，或按本地证书/CSR 安全复用（避免重复创建）
harmony-ops cert list
harmony-ops cert set-default --cert-id CERT_ID --scope global
harmony-ops cert ensure --certificate release.cer
harmony-ops cert ensure --csr release.csr --name "团队发布证书" --scope global

# 2. 查询并校验下载 Profile，生成供构建方使用的 bindingPath 清单
harmony-ops provision profiles --app-id APP_ID
harmony-ops provision profile-fetch --profile-id PROFILE_ID --certificate production.cer
```

- `cert ensure` 仅复用公钥匹配的已有发布证书，仅在列表明确为空时才会用 CSR 申请首张，并使用文件锁与持久化标记防止超时重试导致重复申请。
- `provision profile-fetch` 自动兼容原生、Flutter、RN、uni-app 工程，按已验签 Profile 类型自动匹配产品（发布选 `release`、调试选 `default`，可传 `--product` 覆盖），校验包名、应用 ID、签名、有效期与证书绑定后，在 `.harmony-ops/profiles/<PROFILE_ID>.json` 生成相对路径清单供构建侧使用。私钥和密码始终留在本地构建环境。

### 传包编译、提审检查与正式提交

```sh
# 常规方式：上传已签名的商用 .app，关联版本并轮询编译结果（自动复用近期同 sha256 暂存包，防重复上传）
harmony-ops upload file --file ./release.app --bind-package

# 上一版本仍在审核中：先预上传到 OBS（自动写入 .harmony-ops/staged-uploads.json 并解析 pack.info）
harmony-ops upload file --file ./release.app
harmony-ops upload list

# 上一版本过审后：优先复用已预上传的 objectId 绑定并等待编译（无需重传）
harmony-ops upload bind --version 1.0.2
# 若 objectId 已过期，可显式开启回退重传并绑定：
harmony-ops upload bind --latest --fallback-reupload
# 清理已绑定或过期暂存记录（加 --clear 清空全部）
harmony-ops upload prune

# 只读检查是否满足提审条件
harmony-ops release check --version-id VERSION_ID --package-id PACKAGE_ID

# 确认无误后正式提交审核
harmony-ops release submit --version-id VERSION_ID --package-id PACKAGE_ID --uploaded-at 2026-12-06T08:00:00Z
```

### 通用接口调用规则

所有 140+ 命令的 `--help` 均展示所需参数、鉴权类型、JSON 请求体字段与华为官方文档链接：
- 路径/请求头/查询参数使用可重复的 `-p key=value`；
- JSON 请求体使用 `--body @request.json`；
- 需要保存原始回执或下载校验文件时使用 `--out <新文件>`；
- 凭证优先级：`--credentials` / `--api-client` / `--oauth-client` > 环境变量（`HARMONY_OPS_*`）> 项目 `.harmony-ops/` > 全局 `~/.harmony-ops/`。

更多业务路径（内测分发、商店封面/视频海报顺序、元服务域名、APMS 符号表断点续传、内购商品与游戏后端回调）见 [专项操作](skills/harmony-ops/references/operations.md) · [接口分析](docs/connect-api.md) · [验证范围](docs/verification.md)。

## Skill 管理与版本升级

### 管理 AI Skill（支持 53 个 Agent）

`harmony-ops` 将内置 Skill 写入共享目录 `~/.harmony-ops/skill-store/harmony-ops`，各 Agent 目录优先以软链接接入（Windows 无软链权限时自动回退为复制）；已存在非托管目录或外部软链时默认跳过保护，传 `-f` 可覆盖或转换为软链：

```sh
harmony-ops skill install                              # 自动检测本机已安装的 AI Agent 并接入
harmony-ops skill install --agent claude-code,trae-cn  # 指定一个或多个 Agent
harmony-ops skill install --project ./MyApp            # 安装到单个项目目录
harmony-ops skill install --path /custom/dir -f        # 安装到任意自定义路径
harmony-ops skill agents                               # 查看全部 53 个支持的 Agent 及检测状态
harmony-ops skill status
```

### 升级 CLI 和 Skill

```sh
harmony-ops upgrade --check
harmony-ops upgrade
harmony-ops upgrade --source github   # 默认 auto（AtomGit 优先并自动回退 GitHub）
```

离线升级可将对应平台的发行压缩包与 `SHA256SUMS` 放在同目录，运行 `harmony-ops upgrade --file <压缩包路径>`。升级完成会自动调用新版 `harmony-ops skill sync` 同步所有已注册的 Skill 目录。通过 Homebrew 安装的版本请执行：

```sh
brew upgrade harmony-ops && harmony-ops skill sync
```

---

## 维护者参考：源码构建与打包

```sh
go build -o bin/harmony-ops ./cmd/harmony-ops
go test -race ./...
python3 scripts/package.py v0.1.0
```

打包命令在 `dist/v0.1.0/` 下生成 7 个平台单文件包（`darwin`/`linux`/`ohos` `.tar.gz`、`windows` `.zip`），通过内置纯 Python 自签名脚本 `scripts/ohos_selfsign.py`（也可通过 `BINARY_SIGN_TOOL` / `--sign-tool` 指定官方 `binary-sign-tool`）跨平台自动产出带 `.codesign` 签名的 `harmony-ops-<tag>-ohos-arm64.tar.gz`，同时生成 `SHA256SUMS` 与 Homebrew Formula `harmony-ops.rb`。发布时在 GitHub 与 AtomGit 上传相同标签的全部平台包（含 `ohos-arm64`）和 `SHA256SUMS`，并将 `harmony-ops.rb` 同步到 `anhao/homebrew-tap` 仓库。鸿蒙 PC 签名说明见 [docs/harmonyos-pc.md](docs/harmonyos-pc.md)。

[Skill 入口](skills/harmony-ops/SKILL.md) · [新手配置指南](docs/first-use.md) · [鸿蒙 PC 兼容说明](docs/harmonyos-pc.md) · [贡献指南](CONTRIBUTING.md) · [变更日志](CHANGELOG.md) · [接口分析](docs/connect-api.md) · [验证范围](docs/verification.md)
