# 审核风险预检

在应用工程根目录运行 `harmony-ops precheck`。默认只读、离线，无需账号，不执行应用、编译、签名、上传、提交或发布。收到报告后先处理 `fail`，再按证据核实 `warn`。最终提交仍由 `release check` 和 `release submit` 校验目标版本、发布状态、包关联及编译结果。

## 使用方式

```sh
# 只看本地工程
harmony-ops precheck

# 检查实际准备交付的 .app，路径相对工程根目录，也接受绝对路径
harmony-ops precheck --package build/outputs/release/app-release-signed.app

# 团队选择对真机证据和关键场景设门槛
harmony-ops precheck --require-evidence --scenario login-flow --scenario core-create-flow

# 只读查询 AGC，合并线上状态。已选包时可比较在架版本
harmony-ops precheck --package artifacts/client.app --online --strict
```

| 结果 | 默认退出码 | `--strict` 退出码 | 计分 |
|---|---|---|---|
| `fail` 明确错误或未满足显式要求 | 非零 | 非零 | 每项减 25 |
| `warn` 需要复核 | 0 | 非零 | 每项减 4，所有警告共减至多 20 |
| `info` 优化建议 | 0 | 0 | 不扣分 |
| `pass` 通过、`skip` 跳过 | 0 | 0 | 不扣分 |

报告沿用 `schema=1`。新增 `checks[].status=info`、`summary.info`，在指定包且可读取元数据时提供 `package`，其中 `versionCode` 为字符串。原有 `project` 仍描述工程默认值。总体 `status` 按 `fail`、`warn`、`pass` 的优先级汇总。只有建议或跳过项时总体为 `pass`。`--strict` 只改变退出码，不改报告等级。下游若穷举状态，需接受新值。旧版每条警告扣 8 分且无上限，现评分为 `max(0, 100 - 25 × fail - min(20, 4 × warn))`。分数仅便于排序，不能代表审核通过率或覆盖率。

完成检查后，stdout 始终是 JSON 报告。若被阻断，stderr 另有结构化错误。解析时将两条流分开。无效命令参数、鉴权或在线请求失败属于执行错误，可能没有完整报告。

## 逐项审计和等级变化

以下对照以改动前的 `105ff71` 为基准。条件未触发时保留通过、跳过或不输出该项的语义。表中的本地判断、团队验收条件和建议均由工具定义，华为政策依据单列在下文。

| 检查 ID 与场景 | 原等级 | 现等级 | 依据与处置 |
|---|---|---|---|
| `project.detected` 无可识别工程、必要清单损坏 | Fail | Fail | 无法完成工程检查。配置期 uni-app 另走 manifest 路径。可定位原生根目录时仍独立查 Git |
| `project.identity` 包名、版本缺失或格式错误 | Fail | Fail | 原生 versionCode 接受 0 至 2147483647，区分 0 和缺失。配置期 uni-app 缺版本跳过，缺鸿蒙包名仍阻断 |
| `project.modules` 原生主模块清单缺失 | Fail | Fail | 限定构建模块及 `src/main/module.json5`，无原生模块的配置期 uni-app 跳过 |
| `privacy.permissions` 未命中本地敏感权限列表 | Pass | Pass / Skip | 只描述实际扫描范围。已声明的权限条目缺名称按必要清单错误阻断 |
| `privacy.sensitive_permissions` 命中 | Warn | Warn | 补充媒体、后台定位、运动健康等线索。对照目标 SDK、授权方式、用途、拒绝路径和披露 |
| `privacy.network_permission` 仅有 INTERNET | Warn | Info | 权限表明具备联网能力，无法证明实际传输 |
| `privacy.offline_claim_conflict` 疑似全应用离线或否认申请网络权限 | Fail | Warn | 仅列文档相对路径、行号和短语。明确否定、局部功能和可选联网改为普通网络提示 |
| `privacy.pac_manifest` 缺文件且无特殊 API 证据 | Warn | Warn | 提醒核对 AGC 录入和数据处理情况。命中特殊 API 时由下一项合并提示，避免重复扣分 |
| `privacy.special_api_manifest` 缺清单或缺少命中的类型 | Fail / Warn | Warn | 真实系统调用、待核实上下文和依赖分别列证据。普通业务对象不产生特殊 API 提示 |
| `privacy.pac_manifest` 语法、结构、枚举或原因不匹配 | Fail | Fail | 沿用 `app pac-check` 内置规范及 BOM 支持。文件读取受限时 Warn |
| `privacy.pac_duplicates`、`privacy.source_coverage` | 无 | Info / Warn | 重复项建议合并。已发现但无法读取的源码或越界依赖提示覆盖不足 |
| `security.signing_material` 构建配置 | 跟踪即 Fail，本地 Warn | Fail / Warn / Pass | Git 索引或 HEAD 中有固定敏感值才阻断。仅工作区有值或无法核查为 Warn。名称、别名、路径和明确占位符可通过 |
| `security.harmony_ops_ignore` 私有配置目录 | 暴露即 Fail | Fail / Warn / Pass | 索引或 HEAD 中已识别的敏感字段、PEM 私钥阻断。普通配置已跟踪、忽略不完整或检查不确定时 Warn |
| `package.app_outer_signature` 未选目标 | 任一签名即 Pass，全未签或不可读 Fail | Warn / Skip | 只列常见输出位置的候选，未发现则跳过。不会打开历史包证明当前包可用 |
| `package.app_outer_signature` 明确 `--package` | 无选包能力 | Fail / Warn / Pass | 目标缺失、非 .app、损坏、缺非空 HAP 或外签标记阻断。不能完整检查时提示原因 |
| `package.identity` 元数据 | 无 | Pass / Warn | 产品配置可覆盖包名或版本，元数据缺失或与默认值不同仅提示 |
| `interaction.chained_bind_sheet` 同链多次绑定 | Fail | Warn | 仅检查完整调用及同一修饰链。是否影响交互取决于组件、状态和 SDK，需真机验证 |
| `testing.device_source` 缺少 ohosTest | Warn | Info | 属工程建议。存在测试源也不能证明已执行 |
| `evidence.device_acceptance` 显式证据 | Skip / Fail / Warn | 保留 | 默认跳过。输入缺失、不可解析、schema 或时间无效时 Fail。过期 Warn，要求完整证据时 Fail |
| `evidence.scenarios` 设备场景 | 非 pass 一律 Fail，重复 ID 可覆盖 | Fail / Warn | 明确失败始终阻断。空列表、空或重复 ID、未确定结果 Warn，要求完整证据时 Fail |
| `evidence.required_scenarios` 必验场景 | Fail | Fail | `--scenario` 指定的场景必须存在且唯一通过 |
| `evidence.scenario_details`、`evidence.device_context` | Warn / Fail | 保留 | 缺少预期、实际结果或设备环境时 Warn，要求完整证据时 Fail |
| `product.differentiation` 少于两项不同能力说明 | Warn / Fail | Info | 两项只是文档建议，`--require-evidence` 和 `--strict` 均不拦截 |
| `online.version_state` 商用版本状态 | Pass / Warn / Skip | 保留 | 草稿等可编辑状态通过，拒审或未知提醒，已上架、待上架、审核中跳过 |
| `store.copy` 更新文案 | Warn | Warn | 没有语言、内容为空或明确只引用旧在架版本时复核。无需写入版本号 |
| `online.privacy_policy` 绑定信息 | 缺值 Fail | Fail / Warn / Pass | 目标可提交且网址和托管 ID 明确均为空才阻断。字段省略且无法确认绑定、版本不一致等情况提醒 |
| `online.version_code` 目标包与在架版本 | 无 | Fail / Warn / Pass / Skip | 确认同一应用后，低于在架值阻断，相同提醒，高于通过。应用身份不确定提醒，缺少可比版本跳过 |

## 官方依据与判断边界

核对日期为 2026-12-29。版本、地区、应用类型和实际合包结果会影响适用范围，不能用静态扫描代替 AGC 反馈。

### 工程、构建与版本

- [app.json5 配置](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/app-configuration-file/)说明版本字段与数值范围。[工程级构建配置](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/ide-hvigor-build-profile-app/)允许按产品设置。工具不强制统一的版本名称段数或从目录名推断发布产品。
- [构建和发布应用](https://developer.huawei.com/consumer/cn/doc/HarmonyOS-Guides/ide-publish-app/)要求上架通过签名校验，部分新版工具链支持上传时签名。[App Pack 结构](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/application-package-structure-stage/)说明 HAP 与包元数据。传入 `--package` 表示该文件已经准备好直接交付。工具检查 ZIP/ZIP64、外层条目 CRC、非空 HAP 和中央目录前的已知签名标记，不验证签名数学有效性、证书链、Profile 或内部 HAP 签名。展开检查超出 4 GiB、权限不足或不支持的压缩算法仅提醒。4 GiB 是工具的资源预算。
- [华为版本 FAQ](https://developer.huawei.com/consumer/cn/doc/doccenter-dev-faq/appgallery-kit-faq-0031/)说明版本倒退和相同版本对升级的影响。[下架再上架](https://developer.huawei.com/consumer/cn/doc/app/agc-help-release-app-choose-pkg-0000002278981434/)还有历史全网版本限制，工具不从本地历史包推断。仅 `--online` 配合明确成品、可比在架 ID 与版本号时，通过[单包名查询 App ID](https://developer.huawei.com/consumer/cn/doc/app/agc-help-publish-api-appid-list-0000002271000617/)确认归属，核对 [AppInfo](https://developer.huawei.com/consumer/cn/doc/app/agc-help-publish-api-data-appinfo-0000002236041454/) 的 `onShelfVersionCode`。仅发送查询参数，不上传文件。

### 隐私、权限和交互

- **隐私标签**由开发者按实际数据处理方式填写或核实，涉及应用及第三方 SDK。[应用发布指南](https://developer.huawei.com/consumer/cn/doc/app/agc-help-release-app-guide-0000002287176372/)分别列出权限说明、隐私声明及标签。缺少某个本地文件不能推断应选“否”。
- **隐私政策**面向用户说明如何处理数据。[隐私声明托管概述](https://developer.huawei.com/consumer/cn/doc/App/agc-help-privacy-policy-overview-0000002316881805/)与[适用范围](https://developer.huawei.com/consumer/cn/doc/App/agc-help-privacy-policy-faq-0000002342315628/)区分应用和元服务。应用可用自定义网址或适用的托管服务，符合范围的元服务需核对托管要求。预检仅检查绑定信号，不能证明政策内容、网址可达性或适用性。
- **隐私清单**是华为[建议创建的 pac.json5](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/agc-pac/)，可帮助生成标签。文档标明 DevEco Studio 6.0.0 Beta2 起支持，并未给出 SDK 达到某版本后缺 PAC 一律拒审的依据。应用清单位于 AppScope，HAR/HSP 的模块清单可能在构建时合并。若创建文件，`dataProcess` 和 `specialAPIs` 不可同时为空，特殊 API 要填写类型与相应原因。重复项仅建议整理。
- 官方 PAC 表 7–9 将 `fs.stat` 列入文件时间戳类，同时允许读取大小等元数据。`size` 证据不等于读取时间戳。`preferences.getPreferences` 有应用内偏好设置的用途。复核访问对象、用途和合并结果，无需因 API 名称推断个人数据收集。
- [声明权限](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/declare-permissions/)区分权限及授权场景。预检按本地关注列表提示，不依赖某一代 SDK 的完整权限表，也不会仅凭 INTERNET 认定存在网络请求。[ArkUI 半模态页面](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/arkts-sheet-page/)说明交互行为，未找到同链多次绑定必然导致拒审的依据。

### 本地扫描范围

- 通过 `project.Detect` 定位原生、Flutter、React Native、uni-app 或 `harmony-dir` 工程。优先看 `build-profile.json5` 的模块路径，无法确定时按常规布局发现。uni-app 可从根目录或 `src/manifest.json` 开始，原生文件未生成时相关项跳过。生成原生工程后需重跑。
- 检查 `src/main` 下的 ArkTS、TS、JS、JSX、TSX。跳过 `.test`、构建产物、临时目录和测试文件。特殊 API 还检查已安装的直接 OHPM 生产依赖的主源码及入口，标记为 `dependency`。不会遍历整个缓存或把 devDependencies 当发布依赖。静态判断覆盖常见 Kit、旧模块、别名、成员、简单作用域和文件结果使用，证据按类别与模式去重。动态加载、跨文件封装、传递依赖、编译后二进制、原生代码以外的跨端实现以及最终可达性仍需人工确认。
- 离线声明在根目录 README.md、根目录及 docs 下文件名含 privacy、policy 或“隐私”的 Markdown 和文本中逐行判断。每份最多读取 1 MiB，最多列出八处证据。跨段限定、截图和远端政策需人工核实。
- 凭证保护是本地安全规则。用 [git ls-files](https://git-scm.com/docs/git-ls-files)、[git ls-tree](https://git-scm.com/docs/git-ls-tree) 和 [git cat-file](https://git-scm.com/docs/git-cat-file) 分别读取索引与 HEAD，检查鸿蒙根目录的 build-profile.json5 和项目根的 .harmony-ops。报告只标明快照来源，索引与 HEAD 相同不表示发生了新暂存。凭证字段中的固定值即使经过编码也应核实。检查不解密、不验证有效性、不扫描更早历史或所有二进制密钥。清掉工作区或补写忽略规则不能消除已经入库的风险。
- 交互、设备测试源码、团队证据、差异化说明和评分属于本地工程风险管理。没有依据把缺少测试源码、少于两条差异化说明等同于官方拒审。

## 真机证据格式

证据只能在真实执行后填写，不得把模板构建、静态扫描或模拟器猜测写成真机通过。

```json
{
  "schema": 1,
  "testedAt": "2026-12-23T08:00:00Z",
  "device": {
    "model": "设备型号",
    "os": "HarmonyOS 7.0.0",
    "api": "26"
  },
  "positioning": {
    "oneLine": "面向离线场景的现场巡检记录工具",
    "uniqueCapabilities": [
      "桌面卡片直接进入最近任务",
      "离线冲突合并与可恢复撤销"
    ]
  },
  "scenarios": [
    {
      "id": "login-flow",
      "status": "pass",
      "expected": "完成登录后进入首页",
      "actual": "登录完成后首页出现，返回键行为正常",
      "evidence": "执行日志或脱敏截图位置"
    }
  ]
}
```

未指定证据选项时跳过，不读取团队私有证据文件。可用 `--evidence <file>` 指定，或在 `--require-evidence`、`--scenario <id>` 模式下自动查找 `docs/review-evidence.json`。`--scenario` 可重复。默认时效 720 小时，可用 `--max-evidence-age` 传入正时长。

`--require-evidence` 要求时间有效且未过期，设备型号、OS、API 齐全，场景 ID 唯一、结果为 pass，预期和实际均有记录。`positioning` 为可选说明。证据仅记录真实执行情况，避免写入账号、令牌、签名材料或未脱敏用户数据。
