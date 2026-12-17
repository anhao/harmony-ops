# 第一次用 AI 运营鸿蒙应用

可以直接对 AI 说：“我第一次用，想看我的应用上周有多少下载。” 已经装好 Skill 和 CLI 时，你只需告诉 AI 应用名称或包名，以及下载的凭证文件放在哪里。AI 负责选命令、导入文件、计算日期和解读结果。

## 先确定要下载哪个文件

| 你想做什么 | 华为控制台中的凭证 | 下载后常见文件名 |
|---|---|---|
| 查上架状态、证书、Profile、用户和下载报表 | 服务账号凭证（Service Account） | 以 `private.json` 结尾 |
| 查评论、评分、崩溃趋势、商品，上传符号表 | 开发者级 API 客户端凭证（API Client） | `agc-apiclient-….json` |

已有对应文件可以直接导入。已有开发者级 API Client 且角色允许访问该应用时，也可以用它查上架状态和做提审前检查，无需为这两项查询另建服务账号。第一次只做一种任务时，准备对应的那一份就够了。两个文件都是服务器调用凭证，应用打包签名使用的证书和 Profile 另行管理。

## 在华为控制台创建

登录 [HarmonyOS 开发者中心](https://developer.huawei.com/consumer/cn/) 后，在[控制台](https://developer.huawei.com/consumer/cn/console)进入 **开发者管理 → 凭证 → 开发者级凭证**。左侧的「凭证」在「ID、证书和Profile」分组下。创建开发者级凭证无需选择项目；同一页上方是「服务账号凭证」，下方是「API客户端凭证」。[华为凭证管理指南](https://developer.huawei.com/consumer/cn/doc/app/hdc-credential-0000002723016406/)

**要 Service Account 时**

1. 在「服务账号凭证」一栏点「创建」。名称可以用 `harmony-ops-service`，角色按要做的业务选择。
2. 点 **生成公私钥**，让页面填入公钥，再点「确认」。这一步生成的私钥供 CLI 在本机签名。
3. 保存浏览器下载的 `…private.json`。将本地文件路径告诉 AI。若导入时提示缺少私钥，回到该服务账号，使用「添加」生成新的密钥对并保存新下载的 JSON。[华为 Service Account 创建说明](https://developer.huawei.com/consumer/cn/doc/App/agc-help-connect-api-obtain-server-auth-0000002271134661/)

**要 API Client 时**

1. 在「API客户端凭证」一栏点「创建」，名称可以用 `harmony-ops`。
2. 选择角色后点「确认」。角色决定可访问的业务，由账号持有人按任务授权。查评论还需要在应用推广引擎登录过，并具备查看或管理评论权限。
3. 在新客户端所在行点 **下载**，保存 `agc-apiclient-….json`。CLI 会用其中的客户端 ID 和密钥自动换取 Token。界面另有「API 密钥」和「OAuth 客户端 ID」，这次选「API客户端凭证」。[华为客户端创建说明](https://developer.huawei.com/consumer/cn/doc/games-guides/games-appendix-api-client-0000002304729552/) · [评论权限说明](https://developer.huawei.com/consumer/cn/doc/App/agc-help-comapi-getreviews-0000002750049650/)

## 下载后交给 AI

在要运营的应用工程目录打开 AI，把下载文件的**本地路径**告诉它。例如：“这是刚下载的凭证，文件在……。帮我配置好，查一下上周的中国区评论。” 密钥和文件内容留在本机，原文件名可以保留。

AI 会导入文件，并实际查询一次来验证授权。如果它需要辨认应用，可以提供包名或 App ID。在开发者中心进入「应用管理」，选中应用，即可在基础信息里找到 App ID。

看到“查询成功，共 0 条”也表示连接成功，只是选定时段没有匹配记录。若华为拒绝请求，AI 会说明哪一步失败，以及是否需要账号持有人调整权限。
