# 审核风险智能预检

`harmony-ops precheck` 是提交 AppGallery 前的只读早期预警。它把本地工程结构、隐私清单、签名配置风险、常见 ArkUI 交互反模式和设备测试源汇总为一个 JSON 报告；如团队已有真机验收记录，也可选择合并证据与差异化能力说明。

它**不能替代华为审核**，也不能证明应用已通过真机测试。静态扫描无法判断界面是否美观、业务是否完整或所有运行时分支是否正常；功能类拒审仍必须在目标设备和目标系统上执行真实场景。

## 使用方式

在应用工程根目录执行：

```sh
# 默认离线、只读
harmony-ops precheck

# 可选：要求指定真机场景与差异化能力证据
harmony-ops precheck --require-evidence \
  --scenario login-flow \
  --scenario core-create-flow

# 合并只读 AGC 版本状态与商店更新文案，并把警告作为阻断
harmony-ops precheck --online --strict
```

常用参数：

| 参数 | 作用 |
|---|---|
| `--evidence <file>` | 指定验收证据 JSON；证据模式下未指定时尝试读取 `docs/review-evidence.json` |
| `--require-evidence` | 要求新鲜、完整的设备证据和至少两项差异化能力 |
| `--scenario <id>` | 要求指定场景存在且 `status=pass`，可重复 |
| `--max-evidence-age 720h` | 设置证据最长时效，默认 30 天 |
| `--strict` | 将 `warn` 也转为非零退出 |
| `--online` | 只读补充当前商用版本状态和 `newFeatures`，不调用提交或更新接口 |
| `--app-id <id>` | 指定在线检查使用的应用 ID；默认读取项目配置 |

未传 `--evidence`、`--require-evidence` 或 `--scenario` 时，证据检查保持 `skip`，不扣分，也不会把团队私有的 `docs/review-evidence.json` 自动纳入默认或 `--strict` 门禁。

成功时向 stdout 输出 JSON。报告包含 `status`、0–100 `score`、`summary`、`project` 和逐项 `checks`。`fail` 会返回非零退出；`--strict` 下 `warn` 也会返回非零。失败时 stdout 仍保留完整报告，stderr 另写一段 `{"error":"..."}`；解析 JSON 时不要把 `2>&1` 合并到同一输出流。

## 检查项

| 检查 ID | 目的 |
|---|---|
| `project.identity` / `project.modules` | 确认包名、版本和主模块清单可读 |
| `privacy.permissions` / `privacy.sensitive_permissions` | 提示需要解释和隐私披露的敏感权限 |
| `privacy.offline_claim_conflict` | 发现文档宣称零联网但清单声明 `INTERNET` 的矛盾 |
| `privacy.pac_manifest` / `privacy.special_api_manifest` | 校验 `pac.json5`；按词法与成员访问检测特殊 API，注释、字符串和普通标识不会误报；依赖导入上下文的模糊命中降级为 `warn` |
| `security.signing_material` | 入库的签名配置或密码字段判 `fail`；仅本地未跟踪的常规签名配置判 `warn` |
| `security.harmony_ops_ignore` | 检查本地 `.harmony-ops` 是否已忽略 |
| `package.app_outer_signature` | 流式读取 ZIP EOCD 与中央目录偏移，只检查 `.app` 外层签名块，避免大包整文件读入内存，也避免被内层已签 HAP 误导 |
| `interaction.chained_bind_sheet` | 发现同一组件链绑定多个 `bindSheet`，避免前一个入口看似无响应 |
| `testing.device_source` | 检查是否至少保留一份本工程 `ohosTest` 真机 UI 回归源；跳过 `build`、`oh_modules`、`node_modules` 等目录 |
| `evidence.device_acceptance` / `evidence.scenarios` | 检查证据时效、场景结果和预期/实际记录 |
| `evidence.required_scenarios` | 强制覆盖本次拒审涉及的关键场景 |
| `evidence.device_context` | 检查设备型号、HarmonyOS 版本和 API 级别 |
| `product.differentiation` | 要求记录至少两项超出简单记录列表的用户可见能力 |
| `online.version_state` / `store.copy` / `online.privacy_policy` | 只读核对版本状态、商店更新说明以及 AGC 是否已绑定隐私政策 URL；更新说明为空或明确只停留在旧在架版本时提示 `warn`，不强制正文包含版本号 |

## 如何判断预检结果

- **项目配置**　`config set app-id` 自动写入的 `.harmony-ops/.gitignore` 可以直接生效。在 Git 工程中，预检还会核对实际跟踪状态。已经纳入版本控制的配置文件，补写忽略规则后仍会触发检查。
- **隐私清单**　`app pac-check` 和预检使用同一份解析结果，支持带或不带 BOM 的 UTF-8 清单。格式有效时，预检仍会核对源码中使用的特殊 API 是否已声明。
- **uni-app**　有 `harmony-configs/`、尚未生成原生 `AppScope/app.json5` 时，可从根目录运行预检。工具读取 `manifest.json` 或 `src/manifest.json` 以及已有的隐私清单。缺少原生模块或源码时，依赖这些文件的检查显示 `skip`。生成原生工程后应重新运行预检。
- **商用版本**　已上架、待上架或审核中的版本显示 `skip`，无需重复提审。状态未知或此前被拒时显示 `warn`。提交更新前，仍需用 `release check` 核对目标版本、关联包和编译状态。

## 真机证据格式

证据只能在真实执行后填写，不得把模板构建、静态扫描或模拟器猜测写成真机通过：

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

`--require-evidence` 会要求：

- `testedAt` 是有效 RFC3339 时间且未超过 `--max-evidence-age`；
- 设备型号、OS 与 API 均已填写；
- 每个记录场景为 `pass`，并同时提供 `expected` 与 `actual`；
- 通过 `--scenario` 指定的场景全部存在；
- `uniqueCapabilities` 至少包含两项非空能力。

证据文件可以放在本地但不提交敏感内容；不要把账号、令牌、签名材料或未脱敏的用户数据写入证据。

## 边界

- 预检不修改工程、不签名、不上传、不提审。
- 静态交互规则是模式检测，不是完整 ArkUI 运行时分析；出现 `pass` 仍要执行 `ohosTest` 或人工真机回归。
- 权限、PAC 和签名检查只能发现清单或静态层风险，不能替代法务、隐私和账号权限评审。
- 特殊 API 扫描不解析 ArkTS 类型系统；模糊成员访问只会提示复核，不会直接阻断。
- `.app` 外层签名检查只校验容器签名块位置与 magic，不验证证书链、签名有效性或 AGC 编译结果。
- 在线检查只读，不保证 AGC 状态实时覆盖全部审核问题工单；仍应使用 `release status`、`app issues` 和 `release check` 交叉核对。
- 华为最终审核标准可能变化；报告应作为整改清单，而不是上架保证。
