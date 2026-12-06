---
name: harmony-ops
description: 通过 Go CLI 运营华为 AppGallery Connect 上的鸿蒙应用和元服务。适用于首次配置开发者凭证、查询上架版本与审核状态、对比用户及下载报表、准备签名材料和版本、测试分发、管理商店资料、域名、评论、质量指标、内购商品和游戏资源。
---

在目标应用的工程目录执行 `harmony-ops`。从用户的请求确定应用、动作和范围。能从工程、现有配置或只读查询取得的包名、App ID、版本和包 ID，自行取得；多个目标都符合时，再请用户选择。标识符保留原始字符串精度。

## 按请求选择操作

- “上周下载了多少，有没有变好？” 查询下载报表并解释时间范围和指标；“上周”用上一个完整自然周，比较等长周期。
- “看看能不能提审。” 只读。先 `release status` 取当前版本、类型和关联包。能唯一确定时，用 `release check --app-id APP_ID --version-id VERSION --package-id PACKAGE`（企业发布传对应 `--release-type`）。多个候选包时列给用户选择。说明版本状态、包绑定及编译检查结果，审核结论由华为给出。
- “替我提交这个版本审核。” 目标明确后走下方提交流程。“帮我看看”“检查一下”只授权查询。

## 查应用状态与运营数据

列出账号下的应用，或只有应用名称时，用 `app list`（Service Account）读取各项目的 `appList`，按应用名或包名定位 App ID；已知项目 ID 可用 `--project-id ID`。列表包含不同发布状态的应用。

1. 已知 appId 时执行 `release status --app-id APP_ID`。只有包名时用 `app resolve --help` 核对查询参数。报告已上架版本、当前编辑版本和目标版本审核状态。把 API 受理、审核中、已上架分别记录。
2. 按用户要求选择 `reports read --kind users|downloads|failures|fa --app-id APP_ID`。指定 `--from YYYYMMDD --to YYYYMMDD` 或 `--days 7`，使用 `--compare` 对比前一个等长周期。用户分析区分账号和设备维度。按 UTC 报告日期范围，保留分组、原始表头及单位。累计用户、日活和比例不能跨日相加。只有表头时报告该条件下无数据行。
3. 用户、下载安装、安装失败及元服务分发报表支持 Service Account。评论评分、运行质量、商品按接口使用 API Client 或明确支持的商品 OAuth Client。仅在调用的接口确实需要时索取相应文件路径。

## 准备及提交版本

1. 准备生产签名时，先用 `config resolve certificate` 查默认生产证书，有配置就用 `cert ensure` 核对并复用。用户指定设置默认值时用 `cert list` 找到唯一匹配的发布证书，再用 `cert set-default --cert-id ID --scope global|project`。已有签名材料用 `cert ensure --certificate release.cer` 精确匹配。只有在需申请首张时才传 `cert ensure --csr release.csr`。成功返回指纹及路径。查询失败、身份不匹配或回执不确定时按错误信息回查。
2. 用 `provision profiles --app-id APP_ID` 定位 Profile。用 `provision profile-fetch --app-id APP_ID --profile-id ID --certificate release.cer` 下载、校验签名、有效期、应用及证书绑定，再写入当前项目。从含 `AppScope/app.json5` 的工程根目录执行。发布 Profile 自动选择 `release` 产品，调试 Profile 自动选择 `default` 产品；工程使用其他名称时按构建目标显式传 `--product 产品名`。核对输出的 `product` 和包名。成功后将 `bindingPath` 交给构建方，其中 `certpath`、`profile` 均相对于清单目录。需要全局保存时传 `--scope global`。核对默认生产证书时传 `--certificate production.cer`。申请新 Profile 时用 `provision profile-create --body @profile.json`，证书 ID 来自上一步。受限 ACL 先查 `acl-eligible`、`acl-status`，按真实用途申请并跟踪审批。
3. 备齐目标版本、签名包与用户指定的商店资料。按操作需要用 `app update`、`language-update`、`file-update` 和资质、隐私协议等命令。用 `upload file --app-id APP_ID --file FILE --bind-package` 上传商用包并读取编译结果。留存 objectId、packageId、上传时间和变更后的版本状态。
4. 仅当用户的任务包含提交时，使用 `release submit --app-id APP_ID --version-id VERSION --package-id PACKAGE --uploaded-at RFC3339`，按用户指定传预约和分阶段范围。出现超时，先查目标版本状态和回执。下架接口仅向华为允许清单内账号开放。撤审、下架、发布测试、邀请测试员、回复评论和激活商品分别产生实际业务效果，按用户指定的对象及操作执行。

## 凭证与回执

先按命令支持的鉴权方式复用现有凭证。CLI 依次检查显式路径、环境变量、当前工程的 `.harmony-ops/` 和全局 `~/.harmony-ops/`。需要配置、替换或排查凭证时，执行[凭证配置与验证](references/credentials.md)。只向用户索取任务缺少的授权或本地文件路径。

接口命令的 `--help` 显示可用参数、鉴权和官方参考页；含已整理的 JSON 请求体时也列出字段。支持 `--app-id` 的命令会按接口协议传入相应位置。使用重复的 `-p key=value` 设置路径、请求头和查询字段，JSON 请求体使用 `--body @file.json`。成功从 stdout 读取 JSON，错误以非零退出码返回。通用接口可用 `--out 新文件` 保存成功响应和收到的业务失败回执。HTTP 错误从 stderr 读取请求步骤、状态码及可识别的脱敏原因。只报告必要业务字段。

其余业务路径与游戏对接见 [专项操作](references/operations.md)。
