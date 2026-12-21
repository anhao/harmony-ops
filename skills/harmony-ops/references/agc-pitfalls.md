# AGC API 响应判定与常见陷阱

面向通过 Connect API 与本地 hvigor/签名链路上架鸿蒙应用的 AI 与脚本。本文提炼自 [HarmonyOS_Skills/harmonyos-agent-skills](https://atomgit.com/HarmonyOS_Skills/harmonyos-agent-skills)（release 分支 `hmos-connect-api-cli-skill`）沉淀的实战经验，聚焦与 harmony-ops 工作流相关的跨场景陷阱。

## 1. 响应判定规则

| 事实 | 判定方式 |
| --- | --- |
| API 类命令的业务成功 | `ret.code == 0` 才算成功 |
| `ret.code == 0` 但列表为空 | 不等于成功。空 `appids` / `certList` 说明资源不存在（包名写错、应用未创建、凭证无权限），应停下核对，不要带着空值继续 |
| 个别接口不是 `ret.code` 风格 | 测试反馈类接口使用 `rtnCode`，空列表且 `rtnCode == 0` 表示该时段无数据，属正常 |
| 本地生成类命令（CSR、加密口令）没有 `ret` | 以目标字段存在为准，如 `csrPath`、`keyPassword` |
| 上传后版本页无记录 | 可能只传到了对象存储、未触发上报。检查回执中的绑定字段（`bound == true` + `packageId`），必要时调用更新软件包信息接口，并用编译状态接口轮询（`0` 未发送 / `1` 解析中 / `2` 失败） |
| 单条资源带独立 errorCode | 批量结果中逐条检查（如域名配置返回 `ret.code == 0` 但单条域名带 `errorMsg`），不要只看总码 |

## 2. 时间戳换算

| 来源 | 单位 | 注意 |
| --- | --- | --- |
| Profile / 证书 / 版本接口的 `expireTime`、`updateTime` | 毫秒（13 位） | 展示时换算为北京时间（`Asia/Shanghai`），判断过期用 `expireTime > 当前毫秒` |
| OAuth / token 缓存的 `expireTime` | 秒 | 与上一行**不是同一套**，不要混用 |

- 禁止把毫秒当秒、禁止二次换算、禁止用 `toISOString()` 截取后直接展示（UTC 与北京差 8 小时，UTC 16:00 后日历日还会差一天）。
- 向用户展示日期前用解释器换算（如 `sv-SE` locale 得到 `YYYY-MM-DD HH:mm:ss`）。

## 3. 请求体编码

- `--body` 的 JSON 文件必须是**无 BOM 的 UTF-8**。Windows 上 `Set-Content -Encoding utf8` 会写入 BOM，导致服务端 JSON 解析失败；用 `node -e` 写文件或 `UTF8Encoding($false)`。
- body 传的是**文件路径**，不要把 JSON 字符串直接当参数传。

## 4. 证书与签名材料

- **云侧证书不含私钥**：AGC `cert-list` 里已有同名证书也不能与本地 `.p12` 配对。本地只有调试套或缺少 `.p12` 时，走「`csr-generate` → `cert-create`（type 2）→ `profile-create`（type 2）→ 加密口令」重新生成，禁止在整盘、其他工程或下载目录里找旧 `.p12`。
- **material 目录必须与 `.p12` 同级**（`.certs/<随机数>/material`）。hvigor 报密码错误或 `ENOENT .../material` 时先查这里；`build-profile.json5` 中应填加密后的 hex 口令，不能是明文。
- **下载地址有有效期**：`.cer` / `.p7b` 的下载 URL 拿到后立即下载，出现空文件或 403 时重新拉取列表。
- 证书类型对照：真机调试用 type 1（Profile 必须绑定设备 UDID），上架/测试分发用 type 2（不要带设备）。调试与发布各生成一套，不要混用。

## 5. 构建模式与签名的常见误判

| 症状 | 根因 |
| --- | --- |
| 上架包被系统判定为调试包 | 编译模式与签名类型独立：上架必须**发布证书（type 2）+ `assembleApp` + `.app`**，调试证书签出的 HAP 仍是调试包 |
| 参数写了 release 但产物是 debug | `hvigor` 参数大小写敏感：`-p buildmode=release`（全小写）会被静默忽略。必须 `-p buildMode=release`，且应跑 `assembleApp` 而非 `assembleHap` |
| 真机安装报签名验证失败 | 装了发布证书签的 HAP（Profile 无设备绑定）。解包 HAP 查看 `.p7b` 的 `"type"` 字段确认，不要反复重试安装 |
| 真机安装/运行其他失败 | 依次核对：`AppScope/app.json5` 的 `bundleName` 与 AGC 包名及 `.p7b` 完全一致、设备 UDID 已注册且在该 Profile 设备列表内、`hdc list targets` 可见设备 |

## 6. 编排类注意事项

- **同一命令不要盲目重试**：这里的错误几乎没有靠重试能恢复的（凭证 403、配额耗尽、包名错误、下载地址过期都需先修正前置条件）。
- 换过 Client ID / Key ID 后持续 401：缓存 token 与新凭证不匹配，先登出重新登录；403 表示 token 有效但无权限，重试无意义。
- 不要把签名文件拷贝到工程根目录；不要在日志里回显 `.p12` 口令；凭证文件与 `.certs/`、token 缓存不入版本库。

## 来源与致谢

以上经验提炼自 [HarmonyOS_Skills/harmonyos-agent-skills](https://atomgit.com/HarmonyOS_Skills/harmonyos-agent-skills) 的 `hmos-connect-api-cli-skill`（Apache-2.0），感谢原作者的沉淀。
