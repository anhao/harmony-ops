# Harmony Ops

第一次使用可以直接对 AI 说：“带我配置华为凭证，先看一下我的应用。” [新手配置指南](docs/first-use.md) 包含两个创建入口、文件导入和首次只读验证。

面向 AI Agent 的鸿蒙运营 CLI。使用 Go 和 Cobra 查询上架状态、分析运营报表、管理签名与测试、上传及提交版本，并对接商品和游戏运营接口。

## 安装 Windows 或 macOS 软件包

下载与你的电脑匹配的 ZIP。每个包都含可执行文件和 AI Skill，无需安装 Go。[GitHub 主站](https://github.com/anhao/harmony-ops-skill/releases) · [AtomGit 国内节点](https://atomgit.com/qq_15502821/harmony-ops-skill/releases)

| 电脑 | 文件名结尾 |
|---|---|
| Mac，Apple 芯片 | `darwin-arm64.zip` |
| Mac，Intel 芯片 | `darwin-amd64.zip` |
| Windows，Intel 或 AMD 64 位处理器 | `windows-amd64.zip` |
| Windows，ARM64 处理器 | `windows-arm64.zip` |

1. 解压 ZIP，将完整的 `harmony-ops` 文件夹放进 AI 工具的 Skills 目录。Codex 用户在 macOS 上放入 `~/.agents/skills/`，Windows 上放入 `%USERPROFILE%\.agents\skills\`。已有便携版请用下方升级命令。
2. 在要运营的应用工程里打开新的 AI 会话，说“用 harmony-ops 查上周下载量”。AI 可直接调用 Skill 目录里的程序。
3. 想在终端直接输入 `harmony-ops`，把解压后的 `harmony-ops` 目录加入用户 PATH。也可以按下面的完整路径查看版本。

macOS 终端：

```sh
"$HOME/.agents/skills/harmony-ops/harmony-ops" --version
```

Windows PowerShell：

```powershell
& "$env:USERPROFILE\.agents\skills\harmony-ops\harmony-ops.exe" --version
```

## 升级 CLI 和 Skill

```sh
harmony-ops upgrade --check
harmony-ops upgrade
harmony-ops upgrade --source atomgit
```

默认从 GitHub 获取最新稳定版。国内节点使用 `--source atomgit`，也可与 `--check` 共用。离线升级时，把对应平台的 ZIP 与同一发行版的 `SHA256SUMS` 放在同一目录，执行 `harmony-ops upgrade --file <ZIP路径>`。升级校验 SHA-256，在新目录准备好 CLI 和 Skill 后切换 `CURRENT`。下次调用使用新版本，业务凭证仍从应用工程和用户配置目录读取。

## 从源码开发与打包

```sh
go build -o bin/harmony-ops ./cmd/harmony-ops
go test ./...
python3 scripts/package.py v0.1.0
```

打包命令生成 `dist/v0.1.0/` 下的四个 ZIP 和 `SHA256SUMS`。维护者发布时，在两个仓库使用相同标签并上传同一次构建的五个文件，GitHub 与 AtomGit 都将该版本标记为最新稳定版。源码开发使用 `skills/harmony-ops` 和 `bin/harmony-ops`，发布包使用顶层启动程序。

## 准备发布证书

可用 `cert list` 查看已有发布证书，再用 `cert set-default --cert-id ID --scope global` 把选中的证书保存为全局生产默认值。应用需要独立证书时使用 `--scope project`。运行 `config resolve certificate` 可查看当前生效的文件，`cert ensure` 会按证书指纹核对并复用。

先确认构建环境使用的签名身份。已有签名证书可按配置文件名精确复用，也可以提供该签名密钥的 CSR。

```sh
harmony-ops cert ensure --certificate release.cer
harmony-ops cert ensure --csr release.csr --name "团队发布证书" --scope global
```

`--certificate` 使用项目或全局已导入的证书，只复用相同证书。`--csr` 验证 CSR 签名，并与账号有效发布证书的公钥匹配。仅当列表明确为空时才提交创建请求。已有记录但证书过期、密钥不匹配或下载失败时会返回错误。多个候选可用 `--cert-id` 指定，该参数也会禁止创建。证书和 CSR 都是公开材料，签包仍需构建环境持有对应私钥。

成功返回 `action`（`reused` 或 `created`）、证书 ID、SHA-256 指纹和本地路径。证书默认保存在项目的 `certificates/<id>.cer`，`--scope global` 可改为全局。重复保存同一证书可直接复用。

同一全局配置目录、同一 Service Account 的创建操作使用文件锁。提交前持久化请求标记；遇到超时或响应异常，可安全地用原命令再查一次。列表仍为空时保留标记并返回错误，匹配的证书出现在列表后自动恢复。只有在平台确认该申请未签发且不会继续处理后，才可移除错误中指出的单个 `.pending` 文件并重新申请。跨机器或不同 Service Account 在同一开发者账号下操作时应协调创建。

## 给应用构建准备 Profile

在含 `AppScope/app.json5` 的应用工程根目录执行。CLI 根据已验签的 Profile 类型选择产品：发布选 `release`，调试选 `default`。工程使用其他名称时传 `--product 产品名`，实际选中的产品会写入构建清单。CLI 读取该产品在 `build-profile.json5` 中覆盖的包名，未覆盖时使用 AppScope 的包名。

```sh
harmony-ops provision profile-fetch --app-id APP_ID --profile-id PROFILE_ID --certificate production.cer
```

包名、应用 ID、签名、有效期和所选证书通过校验后，命令返回 `bindingPath`。它默认指向 `.harmony-ops/profiles/<PROFILE_ID>.json`，保存应用 ID、包名、Profile ID、类型、到期时间、Profile 与证书指纹。构建工具以清单所在目录为基准解析 `profile` 和 `certpath`，即可获取配套的原始 .p7b 和固定版本的 .cer。更改默认生产证书不影响已保存的文件。若未指定证书，发布 Profile 优先匹配已配置的生产证书；没有适用配置时保存 Profile 自带的证书。已有单独 .p7b 可以重新执行上述命令补齐清单。私钥和密码由构建环境管理。

## 全局和项目配置

全局配置位于 `~/.harmony-ops/`，项目配置位于执行命令时的 `./.harmony-ops/`。每个目录可以各存一份 `service-account.json` 和 `api-client.json`，多份证书存入 `certificates/`，签名 Profile 存入 `profiles/`。

在 HarmonyOS 开发者中心进入 **开发者管理 → 凭证 → 开发者级凭证**，按需要在「服务账号凭证」或「API客户端凭证」栏创建。创建开发者级凭证无需选择项目。已有可用的开发者级客户端可以复用。在应用工程目录导入后，CLI 从本地项目配置加载这份凭证。

```sh
harmony-ops config import service-account /path/to/private.json --scope global
harmony-ops config import api-client /path/to/developer-api-client.json --scope project
harmony-ops config resolve api-client
harmony-ops config import certificate /path/to/release.cer --scope global
harmony-ops config import keystore /path/to/release.p12 --scope global
harmony-ops config resolve keystore release.p12
harmony-ops config import profile /path/to/app-release.p7b
harmony-ops config resolve service-account
harmony-ops config resolve certificate release.cer
harmony-ops cert list
```

示例中的 `harmony-ops` 表示已构建的可执行文件。导入默认写入项目目录，自动初始化存储，也可以显式运行 `config init --scope global` 或 `config init --scope project`。同名文件需要 `--replace` 才会被替换。证书和 Profile 默认保留原文件名，可通过 `--name` 指定名称。

凭证解析顺序为 `--credentials`、`HARMONY_OPS_CREDENTIALS`、项目、全局。证书和 Profile 分别按文件名先查项目、再查全局。项目查找只看当前目录。凭证或材料已存在但不可用时会报错。初始化时创建内部 `.gitignore`。在 macOS/Linux，CLI 创建的目录权限为 0700、导入文件为 0600。

业务命令成功时向 stdout 输出 JSON，错误写入 stderr 并以非零状态退出。`config resolve` 返回来源和路径，`cert list` 的 `expireTime` 是毫秒时间戳。

`internal/cli` 负责 Cobra 参数和输出，`internal/provisioning` 负责签名材料业务，`internal/connect` 负责 Service Account 签名和 HTTP 传输。

[Skill 入口](skills/harmony-ops/SKILL.md) · [接口分析](docs/connect-api.md)

## 应用、报表与上架 API

```sh
harmony-ops app list
harmony-ops app list --project-id PROJECT_ID
harmony-ops app show --app-id APP_ID
harmony-ops app versions --app-id APP_ID --body '{}'
harmony-ops reports read --app-id APP_ID --kind downloads --days 7 --compare
harmony-ops reports read --app-id APP_ID --kind users --dimension account --format EXCEL --out-dir ./exports
harmony-ops upload file --app-id APP_ID --file ./signed.app --bind-package
```

命令分组包括 `app`、`testing`、`provision`、`upload`、`domain`、`reports`、`comments`、`products` 和 `assets`。各操作的 `--help` 列出 HTTP 方法、路径、参数、鉴权和对应官方参考页。使用重复的 `-p 字段=值` 传递相应路径、请求头或查询参数。请求体支持 `--body @request.json`。需要原始回执或下载签名时用 `--out <新文件>` 写到本地私有文件。

每项业务按其支持的凭证类型选择。显式凭证参数优先，其次为环境变量、项目目录、全局目录。同层支持多种凭证时，依次选择 Service Account、API Client、OAuth Client。传入的凭证类型与接口不符时，CLI 会在发送请求前报错。

API Client 凭证由 `--api-client <JSON>` 或 `HARMONY_OPS_API_CLIENT` 指定，字段为 `client_id` 和 `client_secret`。支持 OAuth 的商品接口还可通过 `--oauth-client` 或 `HARMONY_OPS_OAUTH_CLIENT` 指定含 `access_token` 的本地文件。

`reports read` 按 UTC 统计，默认到昨天，支持按应用版本等条件过滤，例如 `--filter appVersion=1.0.0`。比较结果保留两个周期的原始行。中文表头下可加总的次数字段会附总数和差额，日活与累计用户数保留逐日值。超过单次允许范围的查询会分窗，文件按时间窗口保存。[验证范围](docs/verification.md)


查询线上版本使用 `release status --app-id APP_ID`。下载指定 Profile 使用 `provision profile-fetch --app-id APP_ID --profile-id PROFILE_ID`。项目和全局配置也支持 `config import api-client FILE` 和 `config import oauth-client FILE`。商品图片、质量符号和游戏资源包分别使用 `products upload-image`、`reports upload-symbols`、`assets upload-file`。在玩及商城包括服务端回调，需要配置相应游戏密钥和业务后端。[专项操作](skills/harmony-ops/references/operations.md)
