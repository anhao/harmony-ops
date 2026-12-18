# 鸿蒙 PC 本地打包与安装（侧载）

本地安装适用于 API 26.0.1 及以上的 PC / 2in1。已有可信来源的本地安装包时，直接看[安装](#安装)。`sideload` 不登录 AGC、不投稿、不修改系统设置。安装和上架是两个独立动作。

## 准备 Developer ID 签名

> **白名单前置条件（现阶段必看）**：华为目前对 Developer ID 证书与 Profile 实行**受限白名单开放**（证书为账号级白名单、上限 5 张；Profile 按**具体 APP ID** 单独加白名单，且该应用须未曾上架华为应用市场）。通过 API 或控制台申请前，请先按[申请 Developer ID 证书](https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/hdc-developerid-cert-0000002794640291)中的格式发送邮件至 `agconnect@huawei.com` 申请开通白名单。

1. 按[本地安装开发指导](https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/local-app-install)为目标包名创建或确认 APP ID（可用 `harmony-ops app create --name ... --package ... --save-default`）。在本地生成密钥库和 CSR，保管好私钥与密码。
2. **申请/复用 Developer ID 证书（`certType: 6`）**：开通白名单后可直接通过 CLI/API 完成（无需打开浏览器；若不登录 AGC 也可在控制台手动操作）：
   ```sh
   # 查询已有 Developer ID 证书（只读）
   harmony-ops cert list --type developer-id
   # 按 CSR 公钥自动复用或安全申请新证书（防重入锁保护，上限 5 张）
   harmony-ops cert ensure --type developer-id --csr devid.csr --name "MyPC_DevID"
   ```
   - 控制台手动路径：「开发者管理 → ID、证书和 Profile → 证书 → 新增证书 → DeveloperID 证书」。
3. **申请并验签下载 Developer ID 发布 Profile（`provisionType: 9`）**：
   ```sh
   # 为已开通 Developer ID 白名单的 APP ID 申请 Profile（自动绑定 certType=6 证书）
   harmony-ops provision profile-create --name "MyPC_DevID_Profile" --type developer-id --cert-id <CERT_ID> [--app-id <APP_ID>]
   # 验签下载 .p7b 并核对工程包名生成构建清单（输出 distributionType: "developer_id"）
   harmony-ops provision profile-fetch --profile-id <PROFILE_ID> --product pc
   ```
   - 若返回 `204144803`（提示非企业内部开发者），表示当前 `APP ID` 尚未在华为侧开通 Developer ID 白名单，需按上方邮件指引为该 `APP ID` 补充申请。
   - 控制台手动路径：「Profile → 添加 → 类型选择 Developer ID」，详见[申请 Developer ID 发布 Profile](https://developer.huawei.com/consumer/cn/doc/doccenter-getting-started/hdc-developerid-profile-0000002765044148)。调试或应用市场发布材料不能替代这组材料，使用 Developer ID 签名的包也不可提交上架华为应用市场。
4. 在 DevEco Studio 的 Signing Configs 配好证书、Profile、密钥库和别名。建议给侧载单独设一个 product，如 `pc`，通过 `signingConfig` 引用这组材料。避免把私钥、口令或本地签名文件提交到仓库。

## 配置工程并打包

在入口模块的 `src/main/module.json5` 中将 `module.deviceTypes` 设为 `["2in1"]`。在工程级 `build-profile.json5` 的 `app.products` 中给目标产品开启安装模式。以下字段应合并到原有配置，保留 SDK 等项目设置。

```json5
{
  name: "pc",
  signingConfig: "developerID",
  buildOption: { packOptions: { installerMode: true } }
}
```

在可信工程根目录执行。多框架工程需先生成可用的鸿蒙原生子工程。若布局特殊，可用 `harmony-ops config set harmony-dir <子目录>` 指定。

```sh
harmony-ops sideload check --product pc
harmony-ops sideload build --product pc
```

- 未指定产品时选用 `default`。`check` 检查模块和产品配置、密钥库文件是否存在、Profile 的 CMS 签名、分发类型、有效期、包名与绑定证书。密钥和口令由 Hvigor 在打包时验证。
- `build` 调用 PATH 中的 `hvigorw` 执行 release 模式的 `assembleApp`，可用 `--hvigorw` 指定可信工具路径。请使用支持 `installerMode` 的 DevEco Studio 和 SDK。打包失败时可在 IDE 中执行「构建 → 编译 Hap(s)/App(s) → 编译 APP(s)」查看诊断。
- 默认查找 `build/outputs/<product>/` 下本次生成的安装包。自定义产物位置时用 `--file` 指定预期文件路径，相对路径从命令调用目录解析。增量构建未产出新文件时，可对已有文件执行下面的安装前检查。
- 验签需要 PATH 中的 `java` 及 `DEVECO_SDK_HOME/default/openharmony/toolchains/lib/hap-sign-tool.jar`，也可传 `--sign-tool` 指向可信 SDK 中的 JAR。成功后读取 JSON 中的 `file`、`bundleName`、`versionName` 和 `sha256`。

## 安装

```sh
harmony-ops sideload install --file "/path/to/demo.app"
# 也可直接复制到已挂载的共享目录或移动存储，不覆盖同名文件
harmony-ops sideload install --file "/path/to/demo.app" --to "/Volumes/USB"
```

命令独立于工程运行。它读取本地安装清单和主应用信息，用 SDK 校验整包签名，并核对包内 Developer ID Profile 与签名证书。输出 `awaiting_user_install` 表示等待用户操作，最终信任判断和安装结果以鸿蒙 PC 系统安装器为准。

1. 将已核对的 `.app` 传到目标 PC，首次安装时由用户在「设置 → 隐私和安全 → 高级」允许来自非应用市场的应用。
2. 双击 `.app`，核对开发者、包名及版本，按系统提示确认。安装后从应用列表启动并验证。不要用调试安装代替系统安装器，也不要自动卸载同包名应用。
3. 如需分发，可参考[发布本地安装应用](https://developer.huawei.com/consumer/cn/doc/doccenter-submission/agc-help-local-installation-0000002825891543)。仅在用户指定 [hmapp.atomgit.com](https://hmapp.atomgit.com) 时，按[社区投稿流程](hmapp.md)使用 `hmapp submit --sideload --file ...`。
