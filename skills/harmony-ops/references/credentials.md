# 凭证配置与验证

1. 用目标业务命令的 `--help` 确认支持的凭证。状态、证书和分发报表优先复用已有的兼容凭证；评论和质量指标选开发者级 API Client。用 `config resolve <类型>` 核对当前来源。用户只问“如何创建”时解释对应入口；用户要查数据且已有可用凭证时直接查询。
2. 缺少凭证时，先判断用户是否已经下载了对应文件。已有文件就取其本地路径。确需创建时，登录 [HarmonyOS 开发者中心](https://developer.huawei.com/consumer/cn/)，在控制台进入「开发者管理 → 凭证 → 开发者级凭证」，无需选择项目。按本次任务只处理对应的一栏。
   - **Service Account**：在「服务账号凭证」点「创建」，设置名称及已授权角色，点「生成公私钥」后确认。使用下载的 `…private.json`。若原文件缺少私钥，在该账号的「添加」入口生成并保存新密钥对。
   - **API Client**：在「API客户端凭证」点「创建」，设置名称及已授权角色，确认后在该行下载 `agc-apiclient-….json`。查询评论还需应用推广引擎的登录记录及查看或管理评论权限。
3. 用户已授权操作控制台且会话可用时，代为完成相应步骤。遇到本人登录、账号持有人授权或需要用户提供本地文件时，只说明当前需要的动作。使用文件路径传递凭证，密钥留在本机。
4. 在目标工程运行 `harmony-ops config import service-account "文件路径"` 或 `harmony-ops config import api-client "文件路径"`。项目默认文件分别为 `.harmony-ops/service-account.json` 和 `.harmony-ops/api-client.json`。用户指定跨项目共享时使用 `--scope global`；获准替换现有默认文件时使用 `--replace`。
5. 用只读业务请求验证刚导入的文件，并显式传入实际保存路径，避免环境变量指向另一份凭证。服务账号可用 `cert list --credentials 路径`；验证评论权限用 `comments list --api-client 路径 --app-id APP_ID --days 7 --country CN`（也可使用 `--from YYYY-MM-DD --to YYYY-MM-DD`）。读取业务成功码和记录数；空列表可以是成功回执。
6. 401 时核对凭证类型、实际路径和文件是否有效；403 时核对角色、开发者授权范围和目标应用权限。向用户报告通过验证的操作，或需要补齐的具体权限。

控制台字段和授权方式见[华为服务端授权](https://developer.huawei.com/consumer/cn/doc/App/agc-help-connect-api-obtain-server-auth-0000002271134661/)。
