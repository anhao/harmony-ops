---
name: harmony-ops
description: 华为应用市场（AppGallery/AGC）鸿蒙应用与元服务的上架运营，以及鸿蒙 PC 本地打包、Developer ID 签名检查与侧载安装。用户要配置华为开发者凭证、做提交前审核风险预检、查上架版本与审核状态、发版传包、提审、撤审、下架或处理审核被拒、看下载量与日活报表、准备签名证书与 Profile、做内测分发、改商店文案封面与资质隐私政策、配置元服务域名、查评论评分与崩溃卡顿指标、管理内购商品或游戏资源包时使用，提到 AGC、HarmonyOS 应用市场运营也适用。不负责编写鸿蒙应用代码与界面开发。
---

在目标应用的工程目录执行 `harmony-ops`。从用户的请求确定应用、动作和范围。首次进入工程或环境不明时，先跑只读的 `harmony-ops doctor` 一次摸清工程框架（支持原生 ArkTS、Flutter `ohos/`、React Native `harmony/`、uni-app `manifest.json`/`harmony-configs/`，自定义子目录可用 `config set harmony-dir <subdir>`）、包名、默认 `app-id`、凭证及证书/Profile 有效期；拿到应用 ID 后可用 `harmony-ops config set app-id <ID>` 绑定当前工程，后续命令可免传 `--app-id`。能从工程、现有配置或只读查询取得的包名、App ID、版本和包 ID，自行取得；多个目标都符合时，再请用户选择。标识符保留原始字符串精度。

若本机未安装 `harmony-ops`，不要改用其他途径直接调 AGC 接口，先引导用户安装 CLI：
- macOS / Linux / 鸿蒙 PC：`curl -fsSL https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.sh | sh`（macOS 也支持 `brew install anhao/tap/harmony-ops && harmony-ops skill install`）
- Windows PowerShell：`irm https://raw.atomgit.com/qq_15502821/harmony-ops/raw/main/install.ps1 | iex`（备用：`irm https://raw.githubusercontent.com/anhao/harmony-ops/main/install.ps1 | iex`）
- 升级 CLI 与 Skill：先 `harmony-ops upgrade --check`，再 `harmony-ops upgrade`（默认 `auto` 优先 AtomGit 并自动回退 GitHub，升级后自动同步已注册的 Skill；Homebrew 安装的执行 `brew upgrade harmony-ops && harmony-ops skill sync`）。

## 能力路由（优先用高层工作流，参数以 `<cmd> --help` 为准）

| 需求 | 优先入口（避免手拼底层分片/原始导出接口） |
|---|---|
| 环境/凭证/证书过期体检 | `doctor`（加 `--verify` 做只读连通性校验）、`config`、`skill` |
| 提交前审核风险预检 | `precheck`（默认离线只读；可选 `--evidence`、`--require-evidence`、`--scenario` 校验团队自有的真机验收证据；`--online` 只读合并 AGC 版本与商店更新文案；`--strict` 把警告作为阻断） |
| 找应用、建应用、查状态、提审与审拒 | `app list|resolve|create|categories`、`release status|check|submit`、`app issues` |
| 查看上架文案（应用名/简介/更新说明） | `app store-copy [--lang zh-CN]`（只读、精简输出；`--app-desc` 才带长描述）；`release check` 的 `storeCopy`/`storeCopySummary` |
| 下载、用户、安装失败、元服务报表 | `reports read --kind downloads|users|failures|fa` |
| 生产证书、Developer ID 证书与签名 Profile | `cert list|ensure [--type release|developer-id]`、`cert set-default`、`provision profiles|profile-create|profile-fetch|acl-eligible|acl-apply|acl-status|acl-approved` |
| 传包编译、预传复用、商店文案/封面/资质/隐私/权限视频/年龄分级 | `upload file [--bind-package] [--reuse-staged]`、`upload list|bind|prune`、`app update|language-update|file-update|permission-video|privacy-create|pac-init|pac-check|age-rating|required-qualifications` |
| 评论质量、内测、域名、商品、游戏 | `comments list|ratings|show|reply`、`reports crash-trend|upload-symbols`、`testing`、`domain`、`products`、`assets`、`game`（见[专项操作](references/operations.md)） |
| 鸿蒙官方开发/上架文档检索（免凭证） | `knowledge search <关键词>`、`knowledge doc <parent>`、`knowledge llms`、`knowledge mcp-config`（直连华为官方 Knowledge MCP 与 `llms.txt`） |
| 安装配套开发 CLI（deveco-cli / matrix-cli） | 由 AI 直接替用户执行 npm 安装；遇网络（registry 超时/404）或权限（EACCES/sudo）问题时按[配套 CLI 安装指南](references/tools-install.md)处理，安装后用 `--version` 验证 |
| 鸿蒙 PC 本地打包与安装（侧载） | [`sideload check → build → install`](references/sideload.md)，已有包直接验签并引导安装。使用 Developer ID，用户在 PC 确认前保持待安装状态，不自动提审或投稿。 |
| 第三方社区：鸿蒙 PC 开源站（`hmapp.atomgit.com`） | **仅在用户明确指定 `hmapp`/鸿蒙 PC 开源侧载站时使用**（非华为官方 AGC）：`hmapp login|whoami|apps|licenses|submit|submissions|status|withdraw|comments`（见[hmapp 社区渠道](references/hmapp.md)） |

## 按请求选择操作

- “上周下载了多少，有没有变好？” 查询下载报表并解释时间范围和指标；“上周”用上一个完整自然周，比较等长周期。
- “应用审核被拒了，看看原因。” 只读。先查 `release status` 确认目标版本状态，再查 `app issues` 拉取未处理问题工单，归纳驳回项并给出修改建议；随后在工程根目录运行 `precheck`。如团队已有功能类真机验收记录，可选用 `--evidence` 或 `--require-evidence --scenario <ID>` 核对；没有该私有记录时不要求新建证据文件。若需修改商店资料、资质或重新传包，说明变更范围后再执行，改完用 `precheck --strict` 和 `release check` 校验。
- “提交前预检/降低审拒风险。” 先跑离线 `harmony-ops precheck`，按 `fail` 整改；需要核对团队既有的真机回归证据时，可选用 `--require-evidence --scenario ID` 检查场景是否覆盖且 `pass`，需要核对当前版本与商店更新说明时再加 `--online`（只读）。预检结果只能作为早期预警，不能代替华为审核，也不能证明未执行的真机测试；不得补造设备证据、签名、上传或提审。
- “看看能不能提审。” 只读。先 `release status` 取当前版本、类型和关联包。能唯一确定时，用 `release check --version-id VERSION --package-id PACKAGE`（企业发布传对应 `--release-type`）。多个候选包时列给用户选择。说明版本状态、包绑定及编译检查结果，审核结论由华为给出。**`release check` 的 `storeCopy` / `storeCopySummary` 是当前商店文案（重点是 `newFeatures`）；若 `newFeatures` 仍是旧版本号，必须明确提示需先 `app language-update` 更新后再提审。**
- “帮我上架这个应用。” 端到端顺序：① `doctor` + `app resolve`/`app list` 定位 `appId`（全新应用先 `app create --save-default`），`release status` 看当前版本状态；② 若缺发布包或运行截图，按下方准备证书/Profile，**推荐**（非强制）交由 [`devecocli`](https://atomgit.com/openharmony-sig/deveco-cli) 完成本地构建与自检（`devecocli build` 打 release `.app`、`devecocli verify appanalyzer` 做包体预检、`devecocli ui screenshot` 截真机/模拟器运行图），也可直接使用 DevEco Studio、Flutter/RN/uni-app 构建工具或用户已有的 `.app`/素材；③ 传包编译（上一版审核中先 `upload file` 预传，可编辑时 `upload file --bind-package` 或 `upload bind`）；④ `app show` 查现状，发新版通常只需 `app language-update` 更新 `newFeatures`，首次上架先 `app categories --query` 查准确分类 ID 再按序执行：托管隐私政策先查 `app privacy-list`，无现成协议时直接 `app privacy-create --app-name ... --company ... --brief ... --email ... --bind` 免浏览器创建、生成托管链接并绑定（或改用自托管外链 `privacyPolicy`）→ `app update`（含分类/国家/AI 声明/备案等）→ `app age-rating`（轻量扫工程，无特征默认填否）→ `language-update`/`file-update`（含截图与电子版权/代理证书）/`required-qualifications --tag-id`（无 `pac.json5` 时仅首次上架需在 AGC 版本页确认一次「隐私标签信息录入 → 否」；缺少主体/邮箱、外部素材或资质时一次性提示用户）；⑤ `release check` 通过后再 `release submit`，最后回查 `release status` 汇总结果。
- “替我提交这个版本审核。” 目标明确后走下方提交流程。“帮我看看”“检查一下”只授权查询。

## 查应用状态与运营数据

列出账号下的应用，或只有应用名称时，用 `app list`（Service Account）读取各项目的 `appList`，按应用名或包名定位 App ID；已知项目 ID 可用 `--project-id ID`。列表包含不同发布状态的应用。

1. 已知 appId（或已通过 `config set app-id` 绑定）时执行 `release status`。只有包名时用 `app resolve --help` 核对查询参数。报告已上架版本、当前编辑版本和目标版本审核状态。把 API 受理、审核中、已上架分别记录。
2. 按用户要求选择 `reports read --kind users|downloads|failures|fa`。指定 `--from YYYYMMDD --to YYYYMMDD` 或 `--days 7`，使用 `--compare` 对比前一个等长周期。用户分析区分账号和设备维度。按 UTC 报告日期范围，保留分组、原始表头及单位。累计用户、日活和比例不能跨日相加。只有表头时报告该条件下无数据行。
3. 用户、下载安装、安装失败及元服务分发报表支持 Service Account。评论评分、运行质量、商品按接口使用 API Client 或明确支持的商品 OAuth Client。仅在调用的接口确实需要时索取相应文件路径。

## 准备及提交版本

1. 准备生产签名时，先用 `config resolve certificate` 查默认生产证书，有配置就用 `cert ensure` 核对并复用。用户指定设置默认值时用 `cert list` 找到唯一匹配的发布证书，再用 `cert set-default --cert-id ID --scope global|project`。已有签名材料用 `cert ensure --certificate release.cer` 精确匹配。只有在需申请首张时才传 `cert ensure --csr release.csr`。**鸿蒙 PC 本地安装（侧载）的 Developer ID 签名**可通过 `cert list --type developer-id`、`cert ensure --type developer-id --csr devid.csr`（`certType: 6`，上限 5 张）和 `provision profile-create --type developer-id --name ... --cert-id ...`（`provisionType: 9`）直接 API 申请，但现阶段华为按账号/APP ID 实行白名单准入，未开通前需先按[官方文档](https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/hdc-developerid-cert-0000002794640291)发邮件至 `agconnect@huawei.com` 申请（详见[鸿蒙 PC 本地安装指南](references/sideload.md)）；Developer ID 签名包不可提审上架应用市场。成功返回指纹及路径。查询失败、身份不匹配或回执不确定时按错误信息回查。
2. 用 `provision profiles --app-id APP_ID` 定位 Profile，用 `provision profile-fetch --profile-id ID [--certificate release.cer]` 下载、校验签名、有效期、应用及证书绑定（返回含 `distributionType`，如 `app_gallery` 或 `developer_id`），再写入当前项目。支持在原生工程根目录及 Flutter/RN/uni-app 根目录执行。发布 Profile 自动选择 `release` 产品，调试 Profile 自动选择 `default` 产品；工程使用其他名称（如 `pc`）时按构建目标显式传 `--product 产品名`。核对输出的 `product` 和包名。成功后将 `bindingPath` 交给构建方（不由 `harmony-ops` 执行编译；**推荐**优先使用 `devecocli build` / `devecocli verify appanalyzer` / `devecocli ui screenshot`，非强制，也完全兼容 DevEco Studio 或 Flutter/RN/uni-app 原生构建工具），其中 `certpath`、`profile` 均相对于清单目录。首次上架若收集数据或用到 `preferences` 等特殊 API，打包前可用 `app pac-init` / `app pac-check` 维护 `AppScope/pac.json5` 让 AGC 自动生成隐私标签。需要全局保存时传 `--scope global`。核对默认生产证书时传 `--certificate production.cer`。申请新 Profile 时优先用 `provision profile-create --name ... --type release|debug|developer-id --cert-id <ID>`（或 `--body @profile.json`），证书 ID 来自上一步。受限 ACL 先查 `provision acl-eligible`，按真实场景用 `provision acl-apply --acl NAME --reason "..." [--attachment OBJECT_ID]` 提交申请，再用 `provision acl-status --wait 30m` 或 `acl-approved` 跟踪审批，通过后用 `provision profile-create --acl NAME` 绑定进 Profile。
3. 备齐目标版本、签名包与用户指定的商店资料。**提审前先用 `app store-copy` 只读查看当前 `newFeatures`，把它展示给用户确认是否对应本次版本；文案不符时先 `app language-update` 更新，避免用户看到旧版更新说明。** 按操作需要用 `app update`、`language-update`、`file-update` 和资质、隐私协议等命令。需要设置或更新年龄分级时（须先完成应用分类设置，且使用 API Client），做**轻量扫描**（仅看 `module.json5` 权限、IAP/支付、账号登录与明显功能，**不要重度扫全库**），未明显检测到的项目一律按「否」处理，直接执行 `app age-rating`（默认 `--preset standard` 全部根题选「否」得 3+，仅按需加 `--collect-info`/`--location`/`--iap`/`--unrestricted-web`/`--finance-only` 或 `--answer`），上架流程中无需逐题打断用户，提交后在结果中一并汇报；仅遇 `-1` 禁上架红线或复杂敏感内容确实无法判断时再确认。若上一版本仍在审核中，可先用 `upload file --file FILE`（不加 `--bind-package`）预上传，CLI 会自动记录到 `.harmony-ops/staged-uploads.json`；待过审后先 `upload list` 核对暂存包，优先用 `upload bind`（或 `upload file --file FILE --bind-package --reuse-staged`）复用已有 `objectId` 关联并等待编译，仅当华为返回对象过期/不存在时再重传（可显式加 `--fallback-reupload` 或 `--fallback-file`）。常规发版直接 `upload file --file FILE --bind-package`。留存 objectId、packageId、上传时间和变更后的版本状态。
4. 仅当用户的任务包含提交时，使用 `release submit --version-id VERSION --package-id PACKAGE --uploaded-at RFC3339`，按用户指定传预约和分阶段范围。出现超时，先查目标版本状态和回执。下架接口仅向华为允许清单内账号开放。撤审、下架、删除商品和关闭促销会立即对外生效或不可撤销，执行前复述目标对象、影响范围并取得明确确认；发布测试、邀请测试员、回复评论和激活商品按用户指定的对象及操作执行。

## 凭证与回执

先按命令支持的鉴权方式复用现有凭证。CLI 依次检查显式路径、环境变量、当前工程的 `.harmony-ops/` 和全局 `~/.harmony-ops/`。需要配置、替换或排查凭证时，执行[凭证配置与验证](references/credentials.md)。只向用户索取任务缺少的授权或本地文件路径。

接口命令的 `--help` 显示可用参数、鉴权和官方参考页；含已整理的 JSON 请求体时也列出字段。支持 `--app-id` 的命令会按接口协议传入相应位置（必填且未传时自动读取项目默认 `app-id`）。使用重复的 `-p key=value` 设置路径、请求头和查询字段，JSON 请求体使用 `--body @file.json`。成功从 stdout 读取 JSON，错误以非零退出码返回。通用接口可用 `--out 新文件` 保存成功响应和收到的业务失败回执。HTTP 错误从 stderr 读取请求步骤、状态码及可识别的脱敏原因。只报告必要业务字段。

其余业务路径与游戏对接见 [专项操作](references/operations.md)。上架包编译/签名/上传链路遇到响应判定、时间戳换算、证书与构建模式问题时，按 [AGC API 响应判定与常见陷阱](references/agc-pitfalls.md) 处理。
