# AGC API 响应判定与常见陷阱

面向通过 Connect API 与本地 `hvigor`/签名链路上架鸿蒙应用的 AI 与脚本。本文提炼自 [HarmonyOS_Skills/harmonyos-agent-skills](https://atomgit.com/HarmonyOS_Skills/harmonyos-agent-skills)（release 分支 `hmos-connect-api-cli-skill`）沉淀的实战经验，并按 `harmony-ops` 实际工作流与安全护栏校准。

## 1. 响应判定规则

| 事实 | 判定方式 |
| --- | --- |
| 原始 Connect API 命令的业务成功 | 退出码为 `0` 且 `ret.code == 0`（或对应接口约定的成功码）才算成功 |
| `ret.code == 0` 但列表为空 | **定位资源类不等于成功**。`app resolve` 空 `appids`、`cert list` 空 `certList`、`provision profiles` 空列表通常说明包名写错、应用未建、类型选错或凭证无权限，应停下核对，不要带着空值继续或贸然新建证书 |
| 个别接口使用 `rtnCode` / `code` | 评论、测试反馈、部分统计类接口使用 `rtnCode`（或 `code`）；这类查询在 `rtnCode == 0` 且返回空列表时，表示该条件下确实无数据，属正常 |
| 高层工作流命令没有 `ret` 包装 | 如 `doctor`、`cert ensure`、`upload file/bind`、`release check/submit`、`provision profile-fetch` 等，以退出码 `0` 及结构化 JSON 字段为准，失败时错误输出到 `stderr` |
| 上传后版本页无记录 | 可能只执行了 `upload file`（仅传到 OBS、未加 `--bind-package`）。核对回执中的 `package.packageId` 与 `package.compileState`，或用 `upload list` 查看本地暂存并通过 `upload bind` 复用 `objectId` 关联版本与轮询编译（华为 `compile-status` 中 `0` = 编译成功、`1` = 解析/编译中、其余 = 失败） |
| 批量接口单条带独立错误码 | 外层 `ret.code == 0` 时仍须逐条检查子项（如域名配置 `domain update`、商品批量操作单条带 `errorCode`/`errorMsg`），不要只看总码 |
| `permission-video` / `file-update` 绑定权限视频后 `app show` 仍显旧值 | 华为实测行为：通过 `app permission-video` 或 `app file-update`（`packagePermissionIntroVideoList`）绑定受限权限使用场景视频返回 `ret.code == 0` 后，AGC 网页版本页已立即生效，但 `app show` 的 `appInfo.aclPermission[].videoObjectId` 不会同步刷新；勿误判为绑定失败而反复重传 |

## 2. 时间戳换算

| 来源 | 单位 | 注意 |
| --- | --- | --- |
| Profile / 证书 / 版本接口的 `expireTime`、`updateTime` | 毫秒（13 位） | 展示给用户时换算为北京时间（`Asia/Shanghai`），判断过期用 `expireTime > 当前毫秒` |
| OAuth / 部分会话或 JWT 的 `exp` / `expireTime` | 秒（10 位） | 与 13 位毫秒**不是同一套**，不要混用 |

- 禁止把毫秒当秒、禁止二次换算、禁止用 `toISOString()` 直接截取日期展示（UTC 与北京差 8 小时，UTC 16:00 后日历日会差一天）。
- 向用户展示时间前先按 `Asia/Shanghai` 换算为可读格式（如 `YYYY-MM-DD HH:mm:ss`）。

## 3. 请求体编码与 `--body` 传参

- `harmony-ops` 的 `--body` 同时支持内联 JSON 字符串（`--body '{"k":"v"}'`）和文件路径（**文件路径必须带 `@` 前缀**，如 `--body @payload.json`）；不带 `@` 直接传路径会被当作非法 JSON 解析。
- `--body @file.json` 引用的 JSON 文件必须是**无 BOM 的 UTF-8**。Windows PowerShell 的 `Set-Content -Encoding utf8` 会写入 UTF-8 BOM 导致解析失败，应使用 `UTF8Encoding($false)`、Python 或 Node 写出文件。

## 4. 证书与签名材料

- **云侧证书不含私钥**：AGC `cert list` 里的 `.cer` 只有公钥，同名证书也不能硬配不匹配的本地 `.p12`。在 `harmony-ops` 中，发布证书（`certType=2`）禁止直接走 `provision cert-create`，统一使用 `cert ensure` 按本地证书或 CSR 公钥安全复用（仅在账号无发布证书时创建首张）；鸿蒙 PC 本地安装的 Developer ID 证书（`certType=6`）使用 `cert ensure --type developer-id --csr ...`。不要在整盘或其他工程里乱找旧 `.p12` 拼凑。
- **DevEco / `hvigor` 加密口令依赖同级 `material` 目录**：若 `build-profile.json5` 中填的是 DevEco Studio 生成的加密 hex 口令，`.p12` 同级目录下必须存在对应的 `material` 目录，否则 `hvigor` 会报密码错误或 `ENOENT .../material`。
- **下载地址有有效期**：`.cer` / `.p7b` 的预签名下载 URL 有效期短，出现空文件或 403 时重新拉取列表刷新（`cert ensure` 与 `provision profile-fetch` 会自动处理并验签）。
- **证书与 Profile 类型对照（勿混用）**：
  - 调试：证书 `certType=1` + Profile `provisionType=1`（必须绑定设备 UDID）
  - 应用市场上架 / 测试分发：发布证书 `certType=2` + Profile `provisionType=2`（不绑设备）
  - 鸿蒙 PC 本地安装（侧载，不可提审应用市场）：Developer ID 证书 `certType=6` + Profile `provisionType=9`（现阶段需先邮件申请白名单，见 [鸿蒙 PC 本地安装指南](sideload.md)）

## 5. 构建模式与签名的常见误判

| 症状 | 根因 |
| --- | --- |
| 上架包被系统判定为调试包 | 编译模式与签名类型独立：应用市场上架必须**发布证书（type 2）+ `assembleApp` + `.app`**，调试证书签出的产物仍是调试包 |
| 参数写了 release 但产物是 debug | `hvigor` 参数大小写敏感：`-p buildmode=release`（全小写）会被静默忽略并回退到 debug，必须传 `-p buildMode=release`，且上架包应跑 `assembleApp` 而非 `assembleHap` |
| 真机安装报签名验证失败 | 装了应用市场发布 Profile 签出的包（Profile 无设备 UDID 绑定）。解包检查 `.p7b` 的 `"type"` 与 `"app-distribution-type"` 即可确认，不要反复重试安装 |
| 真机安装/运行其他失败 | 依次核对：`AppScope/app.json5` 的 `bundleName` 与 AGC 包名及 `.p7b` 一致、设备 UDID 已注册且在该调试 Profile 的设备列表内、`hdc list targets` 可见设备 |

## 6. 编排与安全注意事项

- **确定性错误不要盲目重试**：凭证 403 无权限、证书/域名配额耗尽、包名不一致、下载地址过期、ACL 未获批等错误，重试同一命令无法恢复，必须先修正前置条件。
- **换凭证后持续 401/403**：`harmony-ops` 调华为 AGC 接口不保存本地登录态（每次按当前凭证动态鉴权），应先执行 `harmony-ops doctor` 核对显式参数、环境变量、项目 `.harmony-ops/` 与全局 `~/.harmony-ops/` 哪一份凭证实际生效；仅第三方社区渠道 `hmapp` 存在 `hmapp logout` / `hmapp login` 会话缓存。
- **敏感材料隔离**：不要把签名 `.p12`/私钥或凭证拷贝到仓库根目录，不要在日志或对话中回显密钥、口令、Token 或预签名下载 URL；`harmony-ops` 私有文件统一存放在带 `.gitignore` 的 `.harmony-ops/`（权限 `0700`/`0600`）中。

## 来源与致谢

以上经验提炼自 [HarmonyOS_Skills/harmonyos-agent-skills](https://atomgit.com/HarmonyOS_Skills/harmonyos-agent-skills) 的 `hmos-connect-api-cli-skill`（Apache-2.0），感谢原作者沉淀。
