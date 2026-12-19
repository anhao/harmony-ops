# 配套开发 CLI 安装指南（AI 执行）

在 HarmonyOS 开发工作流中，以下两个配套 CLI 与本工具互补，构成一站式开发体验：

| 工具 | npm 包 | 命令 | 用途 |
| --- | --- | --- | --- |
| DevEco CLI | `@deveco/deveco-cli` | `devecocli` | DevEco Studio 工具链封装：编译、运行、日志、工程管理 |
| Matrix CLI | `@matrixopenharmony/matrix-cli` | `matrix` | Matrix 技能市场客户端：搜索、安装、更新鸿蒙开发技能 |

**建议由 AI 直接替用户执行安装**，并按本文档的顺序处理网络与权限问题。安装前先检查是否已安装：

```bash
devecocli --version 2>/dev/null || echo "deveco-cli 未安装"
matrix --version 2>/dev/null || echo "matrix-cli 未安装"
```

## 安装步骤（按顺序执行，遇错跳到对应问题处理）

### 1. 基础安装

```bash
npm install -g @deveco/deveco-cli@latest
npm install -g @matrixopenharmony/matrix-cli@latest
```

### 2. 网络问题：npm registry 超时或 404

国内网络环境下默认 registry 超时时，改用国内镜像：

```bash
npm install -g @deveco/deveco-cli@latest --registry=https://registry.npmmirror.com
```

- `--registry` 参数只对本次安装生效，不修改用户全局配置
- 企业内网代理环境：改用 `npm config get proxy` 确认代理配置，或让用户确认是否需要配置镜像
- 若提示 404，先 `npm view <包名> version` 确认 registry 上是否存在该版本

### 3. 权限问题：EACCES / 需要 sudo

**不要直接使用 sudo**。报错 `EACCES: permission denied` 时，说明 npm 全局前缀目录不可写。按以下顺序处理：

1. 查看当前全局前缀：`npm config get prefix`
2. 若前缀指向 `/usr/local` 等系统目录，推荐改用用户目录（无需 sudo）：

```bash
mkdir -p ~/.npm-global
npm config set prefix ~/.npm-global
npm install -g @deveco/deveco-cli@latest
```

3. 将 `~/.npm-global/bin` 追加到 PATH（写入 `~/.zshrc` 或 `~/.bashrc`）：

```bash
export PATH="$HOME/.npm-global/bin:$PATH"
```

4. 若用户明确允许使用 sudo（macOS 会额外要求输入密码），才执行 `sudo npm install -g ...`

### 4. PATH 问题：安装成功但命令找不到

- 先 `npm config get prefix` 获取前缀，直接用绝对路径验证：`$(npm config get prefix)/bin/<命令名> --version`
- 找到后按第 3 步的说明把 `bin` 目录加入 PATH
- 告知用户重开终端或 `source ~/.zshrc` 生效

### 5. Node 版本问题

两个工具均要求 Node.js >= 16。`node -v` 版本过低时建议引导用户升级 Node LTS 版本，而非使用 `--force` 强装。

## 安装后验证

```bash
devecocli --version
matrix --version
```

两个命令都输出版本号即安装完成。随后即可：

- `devecocli` 配合 DevEco Studio 完成构建与运行（macOS 需要 DevEco Studio，Linux 需 Command Line Tools）
- `matrix skill search <关键词>` / `matrix skill install <技能名>` 管理鸿蒙开发技能

## 相关链接

- DevEco CLI 仓库：https://atomgit.com/openharmony-sig/deveco-cli
- Matrix 技能市场：https://matrix.openharmony.cn/
- Matrix CLI 文档：https://matrix.openharmony.cn/#/docs/main
