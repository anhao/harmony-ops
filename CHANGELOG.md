# Changelog

本文件记录 `harmony-ops` 的重要版本变更，格式遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 与 [语义化版本（SemVer）](https://semver.org/lang/zh-CN/)。

## [Unreleased]

---

## [v0.4.5] - 2026-12-29

### Added
- `precheck --package <path.app>` 只检查指定成品的包结构、校验和、外层签名标记和应用信息。未指定时仅提示候选包，避免历史签名包或未签名中间产物干扰判断。
- 配合 `--online` 可只读核对目标包与在架版本。确认应用一致后，版本号低于在架版本时阻断，相同时提醒。

### Changed
- `precheck` 默认仅 `fail` 返回非零退出码，`--strict` 另拦截 `warn`。新增的 `info` 始终放行且不扣分，所有警告合计最多扣 20 分。
- JSON 保留 `schema=1`，新增 `summary.info` 和可选的 `package`。按状态枚举处理报告的脚本需兼容 `checks[].status` 的新值 `info`。
- 缺少隐私清单或特殊 API 声明不全时提示复核，清单格式错误仍阻断。仅声明联网权限、缺少设备测试源码或产品差异化说明不足时给出建议。

### Fixed
- 分别检查 Git 索引、HEAD 和工作区的签名配置。仅有配置名称、路径或明确占位符不再误报，工作区改动也不会掩盖已暂存的敏感值。
- 特殊 API 扫描识别系统导入、别名及实际访问的字段，区分文件大小与时间戳。排除测试缓存和构建产物，单独标注已安装的直接生产依赖。
- 离线声明检查考虑否定语义、局部功能和可选联网。连续 `bindSheet` 检查排除注释、字符串及不同组件的独立调用。
- 改进多框架工程识别和真机证据校验，避免配置期 uni-app 工程因尚未生成原生文件而误报，重复场景 ID 也无法覆盖失败记录。

---

## [v0.4.4] - 2026-12-26

### Fixed
- `skill uninstall --project` 会保留安装时跳过的手工 Skill 目录，避免删除用户自定义的说明和参考文件。
- `app age-rating` 遇到未启用的子题答案时会停止并提示所需的父题选项。预览和提交共用这一校验。
- `precheck` 识别设置默认 App ID 时自动生成的 Git 忽略规则，仍会报告已被跟踪或未被忽略的配置文件。
- `precheck --online` 根据商用版本状态判断是否可提审。已上架、待上架和审核中的版本显示 `skip`，并说明原因。
- `precheck` 复用 `app pac-check` 的清单解析结果，修复带 UTF-8 BOM 的 `pac.json5` 被误报缺少特殊 API 声明的问题。
- uni-app 工程尚未生成原生 `app.json5` 时，`doctor` 和 `precheck` 也能识别 `harmony-configs/AppScope/pac.json5`。依赖缺失原生文件的检查会标记为 `skip`。

---

## [v0.4.3] - 2026-12-25

### Added
- **受限权限使用场景视频一步上传与绑定（`app permission-video`）**：新增 `harmony-ops app permission-video`，支持 `--list` 只读查看当前版本检测到的隐私/受限 ACL 权限及设备范围、一步完成本地 MP4/MOV（≤500MB）格式校验 + OBS 上传 + `packagePermissionIntroVideoList` 绑定（支持 `--device phone,tablet,pc`、`--object-id` 复用与 `--dry-run` 预演），并在 Skill 文档中补充实测工作流与 `app show` 缓存坑说明。
- **提交前审核风险预检（`precheck`）**：新增离线优先、只读的 `harmony-ops precheck` 命令及[审核预检指南](docs/review-precheck.md)，支持检测工程清单与权限/离线声明冲突、`pac.json5` 与特殊 API 词法扫描、Git 追踪的签名配置风险、`.app` 外层签名块（流式 ZIP/ZIP64 EOCD 校验，防 AGC 编译 `errorCode=991`）、ArkUI 链式 `.bindSheet` 交互反模式、`ohosTest` 设备测试源，以及可选的真机验收证据（`--evidence` / `--require-evidence` / `--scenario`）、只读在线 AGC 版本状态/更新文案/隐私政策绑定核查（`--online`）与严格模式阻断（`--strict`）（GitHub PR #1，感谢 `@hu-qi`）。

### Changed
- 脱敏 `internal/cli/ai_friendly_test.go` 中的测试夹具数据。

### Docs
- 新增贡献指南 [CONTRIBUTING.md](CONTRIBUTING.md) 与版本变更日志 [CHANGELOG.md](CHANGELOG.md)。

---

## [v0.4.2] - 2026-12-21

### Added
- **WorkBuddy Agent 支持**：内置 AI Skill 注册表新增 `workbuddy`（全局 `~/.workbuddy/skills`、项目 `.workbuddy/skills`），支持总数提升至 53 个 AI Agent。
- **上架文案只读查看与提审防误提**：新增只读命令 `app store-copy`（精简输出 `appName` / `briefInfo` / `newFeatures`，`--app-desc` 可选输出长描述）；`release check` 自动附带 `storeCopy`、`storeCopySummary`、`currentVersionName` 与 `onlineVersionName`，避免漏改更新说明导致旧文案提审（PR #10，感谢 `@JaneConan`）。

### Docs
- 新增 [AGC API 响应判定与常见陷阱](skills/harmony-ops/references/agc-pitfalls.md) 参考文档，涵盖空列表判定、13 位毫秒与北京时间换算、Windows 无 BOM UTF-8、`hvigor` 大小写坑等实战经验并对齐 `harmony-ops` 护栏（PR #9，感谢 `@jianguoxu`）。

---

## [v0.4.1] - 2026-12-20

### Added
- **鸿蒙 PC（`ohos-arm64`）原生支持与自签名发布**（PR #8）：
  - 新增运行时平台识别 `distribution.OS()`（识别 `HarmonyOS` / `OpenHarmony` 为 `ohos`）与 ELF `.codesign` 段检测，`doctor` 输出 `cli.platform` 与 `cli.code_signature`；
  - 新增 `internal/fsutil`，兼容鸿蒙 PC `hmdfs` 不支持硬链接（`EPERM`）与合成权限位限制；
  - `install.sh` 原生识别鸿蒙 PC 并下载 `ohos-arm64` 签名包；`upgrade` 自动下载 `ohos-arm64` 并在当前安装带签名时拒绝用未签名包替换；
  - 新增纯 Python 零二进制依赖的 `scripts/ohos_selfsign.py`（基于 `ohos-bst-light` `0BSD` 算法），`scripts/package.py` 与 CI/Release 流水线在标准 `ubuntu-latest` 上即可跨平台自动产出并验证 7 平台发布产物（含 `ohos-arm64`）；
  - 新增 [鸿蒙 PC 兼容说明](docs/harmonyos-pc.md)。

### Fixed
- 修复 `.github/workflows/release.yml` 同步 AtomGit 时对已存在 tag 重复推送报错的问题，改为幂等检查后推送。

---

## [v0.4.0] - 2026-12-19

### Added
- **Developer ID 证书与 Profile API 全链路支持**：
  - `cert list` 与 `cert ensure` 新增 `--type release|developer-id`（支持 `certType=6`，上限 5 张、公钥匹配复用与独立防重入锁）；
  - `provision profile-create` 升级为一等工作流（支持 `--name` / `--type` / `--cert-id` / `--device-id` / `--acl` 快捷参数并兼容 `--body`），放行 Developer ID 发布 Profile（`provisionType=9`）；
  - `provision profile-fetch` 透出 `distributionType` 字段，并避免 Developer ID Profile 误匹配 AppGallery 默认 `production.cer`；
  - 遇到未开通白名单错误码（`204144856` / `204144803`）自动附带邮件申请指引。
- **鸿蒙 PC 本地打包、侧载验签与安装引导**：新增 `sideload check|build|install` 工作流与 `hmapp submit --sideload`，内置 [sideload.md](skills/harmony-ops/references/sideload.md)（PR #3，感谢 `@jianguoxu`）。
- **第三方社区渠道 `hmapp`（`hmapp.atomgit.com`）**：新增独立隔离的 `hmapp` 命令组（设备码免密登录、应用/许可证查询、站内上传与投稿、`--dry-run` 预检、审核追踪、撤回与社区评论）。
- **受限 ACL 权限一等工作流**：将 `provision acl-eligible|acl-apply|acl-status|acl-approved` 升级为 `Recommended Workflows`，支持 `--acl NAME[=REASON]` / `--reason` / `--attachment` 与 `acl-status --wait` 轮询，并对齐华为最新 Connect API 字段规范（PR #5，感谢 `@jianguoxu`）。
- **华为官方知识文档检索（免凭证）**：新增 `knowledge search|doc|llms|mcp-config`，直连华为官方 Knowledge MCP 与 `llms.txt`（PR #6，感谢 `@jianguoxu`）。

### Docs
- 补充 HarmonyOS 开发者中心链接（PR #2，感谢 `@jianguoxu`）。
- 新增面向 AI Agent 的配套 CLI（`deveco-cli` / `matrix-cli`）安装与排障指南 [tools-install.md](skills/harmony-ops/references/tools-install.md)（PR #7，感谢 `@jianguoxu`）。

---

## [v0.3.1] - 2026-12-17

### Fixed
- 修正 `README.md` 与内置 `SKILL.md` 中 `install.sh` / `install.ps1` 的 AtomGit 直链为 `raw.atomgit.com`（PR #1，感谢 `@huqi`）。
- 发布流水线配置 AtomGit HK 代理节点 `/etc/hosts` 并为 `scripts/sync_atomgit_release.py` 增加幂等跳过与指数退避重试，提升 AtomGit Release 同步稳定性。

---

## [v0.3.0] - 2026-12-17

### Added
- **免浏览器上架核心能力**：
  - `app categories`：离线查询内置华为官方应用/游戏/元服务分类与标签数字 ID；
  - `app create`：快捷参数（`--name` / `--package` / `--type` / `--atomic` / `--save-default`）创建应用与元服务 APP ID；
  - `app privacy-create`：免浏览器创建、生效并绑定华为托管隐私政策；
  - `app pac-init` / `app pac-check`：内置华为官方隐私标签字典，`AppScope/pac.json5` 生成与离线校验（`doctor` 同步支持检测）；
  - `app age-rating`：内置中文应用 41 题问卷与依赖校验，支持轻量扫描预设免浏览器完成年龄分级；
  - `app required-qualifications --tag-id [--required-only]`：按分类标签精准查询必传资质。

---

## [v0.2.1] - 2026-12-17

### Changed
- 升级 `comments list` / `comments ratings`（支持 `--days` / `--from` / `--to` / `--country`，自动转 13 位毫秒时间戳并超 90 天自动分段合并）与 `comments reply`（支持 `--review-id` / `--content` / `--country` / `--lang`，自动归一化 `zh-CN`→`zh`）。

### Fixed
- 改进全局响应错误解析：兼容 `rtnCode/rtnDesc`、`code/msg`、`ret.code/ret.msg`，未知结构时向 `stderr` 输出截断摘要，避免吞掉真实报错。

---

## [v0.2.0] - 2026-12-14

### Added
- **预传软件包本地暂存与防重复上传**：
  - `upload file` 上传未绑定包时自动在 `.harmony-ops/staged-uploads.json`（`0600`）记录 `objectId`、`sha256`、`uploadedAt` 及 `pack.info` 版本信息；
  - 新增 `upload list`、`upload bind`（复用已上传 `objectId` 关联并轮询编译，支持过期回退提示）与 `upload prune`；
  - `upload file --bind-package` 默认开启 `--reuse-staged` 自动防重传。

---

## [v0.1.0] - 2026-12-06

### Added
- 首个 CLI-First 单文件正式版发布：
  - 内置 140+ 华为 Connect API 数据驱动目录与高层工作流（`doctor`、`release`、`cert`、`provision`、`upload`、`reports`、`testing`、`comments`、`domain`、`products`、`assets`、`game`）；
  - 通过 `//go:embed` 内嵌 AI Skill 并支持软链优先分发至 50+ AI Agent；
  - 自动识别原生 ArkTS、Flutter、React Native、uni-app 多框架鸿蒙工程；
  - 支持 AtomGit 优先 / GitHub 回退的一键安装脚本（`install.sh` / `install.ps1`）、单文件原子自升级（`upgrade`）与 Homebrew Formula 自动发布。

---

[Unreleased]: https://atomgit.com/qq_15502821/harmony-ops/compare/v0.4.5...main
[v0.4.5]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.4.5
[v0.4.4]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.4.4
[v0.4.3]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.4.3
[v0.4.2]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.4.2
[v0.4.1]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.4.1
[v0.4.0]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.4.0
[v0.3.1]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.3.1
[v0.3.0]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.3.0
[v0.2.1]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.2.1
[v0.2.0]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.2.0
[v0.1.0]: https://atomgit.com/qq_15502821/harmony-ops/releases/tag/v0.1.0
