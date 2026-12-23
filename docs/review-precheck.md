# 审核风险智能预检

`harmony-ops precheck` 是提交 AppGallery 前的只读早期预警。它把本地工程结构、隐私清单、签名材料、常见 ArkUI 交互反模式、设备测试源、真机验收证据和产品差异化说明汇总为一个 JSON 报告，帮助团队在传包前发现可复现问题。

它**不能替代华为审核**，也不能证明应用已通过真机测试。静态扫描无法判断界面是否美观、业务是否完整或所有运行时分支是否正常；功能类拒审仍必须在目标设备和目标系统上执行真实场景。

## 使用方式

在应用工程根目录执行：

```sh
# 默认离线、只读
harmony-ops precheck

# 功能类整改后要求指定真机场景与差异化能力证据
harmony-ops precheck --require-evidence \
  --scenario add-subscription-empty \
  --scenario add-subscription-after-demo

# 合并只读 AGC 版本状态与商店更新文案，并把警告作为阻断
harmony-ops precheck --online --strict
```

常用参数：

| 参数 | 作用 |
|---|---|
| `--evidence <file>` | 指定验收证据 JSON；默认读取 `docs/review-evidence.json` |
| `--require-evidence` | 要求新鲜、完整的设备证据和至少两项差异化能力 |
| `--scenario <id>` | 要求指定场景存在且 `status=pass`，可重复 |
| `--max-evidence-age 720h` | 设置证据最长时效，默认 30 天 |
| `--strict` | 将 `warn` 也转为非零退出 |
| `--online` | 只读补充当前商用版本状态和 `newFeatures`，不调用提交或更新接口 |
| `--app-id <id>` | 指定在线检查使用的应用 ID；默认读取项目配置 |

成功时向 stdout 输出 JSON。报告包含 `status`、0–100 `score`、`summary`、`project` 和逐项 `checks`。`fail` 会返回非零退出；`--strict` 下 `warn` 也会返回非零。

## 检查项

| 检查 ID | 目的 |
|---|---|
| `project.identity` / `project.modules` | 确认包名、版本和主模块清单可读 |
| `privacy.permissions` / `privacy.sensitive_permissions` | 提示需要解释和隐私披露的敏感权限 |
| `privacy.offline_claim_conflict` | 发现文档宣称零联网但清单声明 `INTERNET` 的矛盾 |
| `privacy.pac_manifest` / `privacy.special_api_manifest` | 校验 `pac.json5`，发现特殊 API 缺少声明 |
| `security.signing_material` | 阻止提交到仓库的签名配置或密码字段 |
| `security.harmony_ops_ignore` | 检查本地 `.harmony-ops` 是否已忽略 |
| `package.app_outer_signature` | 发现缺少官方外层签名块的 `.app`，避免只签内层 HAP 后 AGC 编译 `991` |
| `interaction.chained_bind_sheet` | 发现同一组件链绑定多个 `bindSheet`，避免前一个入口看似无响应 |
| `testing.device_source` | 检查是否至少保留一份 `ohosTest` 真机 UI 回归源 |
| `evidence.device_acceptance` / `evidence.scenarios` | 检查证据时效、场景结果和预期/实际记录 |
| `evidence.required_scenarios` | 强制覆盖本次拒审涉及的关键场景 |
| `evidence.device_context` | 检查设备型号、HarmonyOS 版本和 API 级别 |
| `product.differentiation` | 要求记录至少两项超出简单记录列表的用户可见能力 |
| `online.version_state` / `store.copy` / `online.privacy_policy` | 只读核对版本状态、商店更新说明以及 AGC 是否已绑定隐私政策 URL |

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
    "oneLine": "一句话说明产品定位",
    "uniqueCapabilities": [
      "端侧识单与本地隐私边界",
      "按次成本、续费时间轴与离线退订指南"
    ]
  },
  "scenarios": [
    {
      "id": "add-subscription-empty",
      "status": "pass",
      "expected": "空态点击添加订阅后打开新增表单",
      "actual": "点击后新增表单出现，关闭按钮可返回首页",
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
- 权限、PAC 和签名检查只能发现清单层风险，不能替代法务、隐私和账号权限评审。
- 在线检查只读，不保证 AGC 状态实时覆盖全部审核问题工单；仍应使用 `release status`、`app issues` 和 `release check` 交叉核对。
- 华为最终审核标准可能变化；报告应作为整改清单，而不是上架保证。
