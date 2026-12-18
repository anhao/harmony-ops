# 第三方社区渠道：HMPC Sideload（`hmapp.atomgit.com`）

> **渠道边界**：`hmapp.atomgit.com` 是第三方社区维护的 **鸿蒙 PC 开源软件侧载索引站**，**不是**华为官方应用市场（AppGallery Connect / AGC）。仅当用户明确提到 `hmapp`、鸿蒙 PC 开源软件索引或社区侧载站时才使用本渠道；普通“上架应用 / 提审 / 查下载量”默认一律走华为官方 AGC。

## 鉴权与存储

- 登录方式：OAuth 2.0 设备码浏览器授权（复用 AtomGit 账号，无需证书或手填密钥）：
  - `harmony-ops hmapp login`（默认全局存 `~/.harmony-ops/channels/hmapp/token.json`，权限 `0600`，可选 `--scope project` 落到当前项目 `./.harmony-ops/channels/hmapp/token.json`，项目优先于全局；默认申请 `submission:read submission:write comments:write`，可用 `--oauth-scope` 收窄权限，无图形界面加 `--no-browser`）。
- 身份验活：`harmony-ops hmapp whoami`
- 退出并撤销设备授权：`harmony-ops hmapp logout`
- 令牌刷新由 CLI 在本地加跨进程文件锁自动轮换完成，避免并发刷新触发服务端重放保护。

## 投稿与更新工作流

`hmapp` 只收录具备**公开代码仓库**与**开源许可证**的**鸿蒙 PC `.app` 应用**，安装包/图标/截图统一走站内直传，不接受外部下载地址。若缺安装包，先按[本地安装指南](sideload.md)用 `sideload check` 和 `sideload build` 准备 Developer ID 安装包。运行截图可用 [devecocli](https://atomgit.com/openharmony-sig/deveco-cli) 的 `ui screenshot` 或 DevEco Studio 获取。

投稿时建议加 `--sideload` 配合本地 `--file`，在联网前验签并从主应用读取包名和版本。显式提供的 `--package` 或 `--version` 必须与包内一致。多产品工程查询时使用 `--package` 指定安装包内的包名。复用站内文件 ID 或仅更新文案时省略 `--sideload`。

1. **查询现状与模式**：`harmony-ops hmapp apps --from-project`（或 `--package com.example.app`），接口返回 `submission_mode`（`create` 新收录 或 `update` 更新已收录应用）。
2. **查合法许可证 ID**：`harmony-ops hmapp licenses`（或离线 `harmony-ops hmapp licenses --offline`）。
3. **预检（强烈建议先跑）**：
   ```sh
   harmony-ops hmapp submit --sideload \
     --name "应用名" --developer "开发者" \
     --description "10~2000字应用介绍..." \
     --repo-url "https://atomgit.com/owner/repo" --license "Apache-2.0" \
     --file build/release.app --icon icon.png --screenshot shot1.png \
     --confirm-rights --dry-run
   ```
   - `version` 须以数字开头（不带前缀 `v`）；
   - `mode=create` 必须提供 `.app`、图标（≤2MB）与 1~5 张鸿蒙 PC 运行截图（单张 ≤5MB）；`mode=update` 省略未变更的文件会自动沿用线上版本；
   - **`--confirm-rights` 必须在用户明确确认开源仓库、许可证与分发权属后再传入**。
4. **提交并追踪审核**：去掉 `--dry-run` 提交，拿到 `submission_id` 后用 `harmony-ops hmapp status <submissionId>` 或 `harmony-ops hmapp submissions` 查询审核结果（通过后返回 `app_id`/`app_url`，驳回时返回 `reject_reason`）。
5. **撤回待审投稿**：`harmony-ops hmapp withdraw <submissionId>`（不可逆操作，执行前先复述目标并确认）。
6. **社区评论**：只读查询 `harmony-ops hmapp comments list <appId>`；回复或发表公开评论用 `harmony-ops hmapp comments reply <appId> --content "..." [--reply-to <commentId>]`（公开展示，按用户确认内容发送）。
