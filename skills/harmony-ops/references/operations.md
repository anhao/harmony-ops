# 专项操作

| 业务目标 | CLI 工作流 |
|---|---|
| 测试分发 | `testing create` 返回版本，`upload file` 取得文件对象，`testing add-package` 关联测试包。使用 `group-list` 或 `group-create` 管理测试范围。根据此次任务使用 `member-add`、`code-create` 或 `link-create`。提交前核对 versionId 和 groupId；`self-check` 查自检，`app versions` 查测试状态。先查 `feedback-dimensions` 再按相同版本用 `feedback-list` 读取反馈。 |
| 商店资料与资质 | 全新应用先用 `app create --name 名称 --package 包名 --type app|game --save-default` 创建 APP ID（元服务加 `--atomic` 且不传包名，`parentType` 自动映射为 `13` 应用 / `2` 游戏）。查现有资料用 `app show`。设置分类前先用只读离线命令 `app categories --query 关键词`（或 `--summary`、`--type game|atomic`）查华为官方 `harmonyChildType`、`kindMainTag` 与 `kindSubTags` 数字 ID，严禁编造分类 ID。更新描述、截图或电子版权/代理证书（`elecCertificate`/`certificateList`）见下方「安装包、描述与封面」。用 `app required-qualifications --tag-id 标签ID`（可加 `--required-only`）按分类标签筛出必传/可选资质，再按任务创建及查询资质审核。隐私政策分两种：① **华为托管隐私协议**（推荐，免浏览器自动托管且免在应用代码里处理隐私弹窗）：先用 `app privacy-list` 查询已有协议；需要新建时直接执行 `app privacy-create --app-name 应用名 --company 主体名称 --brief 一句话简介 --email 联系邮箱 --bind`（内部自动以 `type=1` 建草稿 → `privacy-submit` 传入 `requireConfirm=1` 生效并生成托管 URL → `privacy-list` 回查托管链接 → `app update` 绑定 `privacyAgreementId`）。默认「不收集个人信息（`--collect-mode none`）」「最短必要保存期限（`--storage-period -1`）」「中国境内存储（`--country 中国境内`）」「不涉及跨境（`--cross-border=false`）」，按需支持 `--collect-mode necessary`、`--permission`、`--sdk`、`--cross-border`、`--draft`、`--dry-run` 或 `--body @privacy.json` 深度定制；已有协议可用 `privacy-update`/`privacy-submit` 维护；② **自托管外链**：直接通过 `app update` 的 `privacyPolicy` 填入 HTTPS 链接。**隐私标签**按应用与第三方 SDK 实际处理的数据和用途填写。华为[建议创建 PAC](https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/agc-pac/) 辅助生成标签，`app pac-init` / `app pac-check` 可生成或检查。缺文件不能推断无收集，已有清单的 `dataProcess` 和 `specialAPIs` 不得同时为空。对照实际场景、合并后的 HAR/HSP 声明和 AGC 标签复核特殊 API。另按[隐私声明要求](https://developer.huawei.com/consumer/cn/doc/App/agc-help-privacy-policy-overview-0000002316881805/)检查政策网址或托管协议及元服务适用条件。年龄分级使用 API Client 执行 `app age-rating`（须先完成应用分类设置）：内置中文应用 41 题问卷与依赖校验，默认 `--preset standard` 13 道根题全选「否」（3+），轻量检查工程配置后仅对明确存在的功能开启 `--collect-info`（Q37 账号/个人信息）、`--location`（Q38 地理定位）、`--iap`（Q39 应用内支付）、`--unrestricted-web`（Q40 无限制网页访问 16+）、`--finance-only`（Q41 仅金融理财 16+），无明显特征一律选「否」且不重度扫库；含 UGC 等特殊项用 `--answer Q31=1,...` 覆盖，可用 `--dry-run` 预览或 `--questions` 查看全部 41 题；游戏或自定义问卷仍支持 `--body`。 |
| 元服务域名 | 先 `domain limits`、`domain show` 获取配额和现状。服务器域名使用 category=server，对应 httpRequest、upload、download、webSocket。业务域名使用 category=business，类型 webView。通过 `domain verification-file --app-id ID --out 新文件` 获取华为提供的文件，放到所管理域名的指定位置后用 `domain check` 预检查，再 `domain update` 并查询实际配置。已有配置应保留用户需要的条目。 |
| 评论与质量 | `comments list`、`ratings` 和 `show` 是只读查询：查询评论/评分优先使用 `--days N` 或 `--from YYYY-MM-DD --to YYYY-MM-DD` 与 `--country CN`（默认 7 天、中国区 `CN`），CLI 自动转为 13 位 UTC 毫秒时间戳并在超过 90 天上限时自动分段合并；手传 `-p beginTime`/`endTime` 须为 13 位毫秒时间戳（禁止传 `YYYY-MM-DD`/`YYYYMMDD`），单次跨度超限会返回 `rtnCode=50010034`。回复评论优先使用 `comments reply --review-id ID --content "回复内容" --country CN --lang zh`（`lang` 枚举仅支持 `zh|en|bo|ug`，CLI 会自动将 `zh-CN`/`zh_CN` 归一化为 `zh`，并按用户确认内容发送）。查质量趋势用 `reports crash-trend`、`freeze-trend` 或 `leak-trend`，传入应用 ID、包名和项目 ID（请求头 `productId`）。`reports crash` 和 `freeze` 查询 v1 指标。各接口独立鉴权，遇到 403 时报告该接口拒绝访问；缺失的日期不能按零次事件补齐。上传映射使用 `reports upload-symbols`，保存 APMS recordId。若 OBS 成功后通知失败，使用报错给出的私有回执路径执行 `harmony-ops reports resume-symbols --receipt 路径`。恢复只发送通知，已成功的回执直接返回原 recordId。结果不确定时先到 APMS 配置管理的符号表核对版本、构建号与文件；确认缺失后才加 `--confirmed-absent`。 |
| 商品、订阅、促销 | 用 `products upload-image` 拿到 resourceId，再创建商品、编辑草稿、提交审核和查询详情。订阅分组和等级单独管理。按授权使用 activate、deactivate、促销上线和下线命令。批量操作保存原始回执，逐项核对成功与失败数量。注意：应用首次接入 IAP 或首次新增商品类型时，华为要求商品随应用版本一起在控制台版本页勾选关联提审（Publish API v3 未开放版本级 `productIdList` 关联字段）。 |
| 游戏资源包 | 用 `assets versions` 定位资源包版本或 `assets create` 创建。用 `assets upload-file` 申请、上传、确认，传两个独立 requestId。用 `assets files` 回查文件与版本，授权后 `assets publish` 并查回结果。 |
| 游戏在玩与道具商城 | 用 `game sync-resources` 同步指定图片或视频。七个在玩查询和两个商城请求由华为调用开发者服务器。用 `game serve --help` 配置监听地址、验签公钥、业务签名私钥和实际游戏后端。 |

## 安装包、描述与封面

- 上传商用安装包用 `harmony-ops upload file --app-id APP_ID --file release.app --bind-package`。使用已签名的发布包。命令会关联软件包并检查编译结果；提审是独立操作。
- **上一版本审核中预传 + 过审后复用绑定**：华为 Publish API v3 无服务端“未绑定包列表”，可先执行 `harmony-ops upload file --file release.app`（不加 `--bind-package`）把 `.app`/`.hap` 预传到 OBS，CLI 会自动把 `objectId`、`sha256`、`uploadedAt` 及 `pack.info` 中的版本信息记入 `.harmony-ops/staged-uploads.json`（`0600` 私有文件）。待上一版过审后：
  - 先运行 `harmony-ops upload list` 查看当前项目待绑定包、版本与已上传时长；
  - 优先用 `harmony-ops upload bind` 复用 `objectId` 完成绑定与编译轮询（支持唯一匹配自动选中、`--version`、`--sha256`、`--latest` 或显式 `--object-id` + `--file-name`；存在多条候选时会列出候选并报错，不猜测）；
  - 也可继续执行 `harmony-ops upload file --file release.app --bind-package`（默认开启 `--reuse-staged`，命中同 `appId` + `sha256` 的近期暂存记录会先直接绑定，仅当华为返回对象已过期/不存在时才自动回退重传；需强制重传可传 `--reuse-staged=false`）；
  - 若 `upload bind` 提示 `objectId` 已过期/不存在，仅在用户确认后通过 `--fallback-reupload`（校验原路径 `sha256` 一致）或 `--fallback-file <路径>` 回退重传并绑定；不再需要时用 `harmony-ops upload prune`（默认清理已绑定项，`--clear` 清空全部）维护暂存列表。
- 更新已有语言的商店描述用 `harmony-ops app language-update --app-id APP_ID --body @language.json`。正文中 `lang` 指定语言（如 `zh-CN`），`appDesc` 是详细描述，`briefInfo` 是一句话简介，`newFeatures` 是版本更新说明。升级版本时填写 `newFeatures`。
- 上传图片用 `harmony-ops upload file --app-id APP_ID --file 图片路径`，从回执取 `file.objectId`。用 `app file-update` 按目标语言和设备关联素材。用户说“封面”时先看用途：商店首图按截图顺序放在 `screenShotList`，应用图标用 `appIconList`，推荐图用 `rcmdPicList`。更换首图时保留其他要展示的截图及其顺序。
- 视频封面在华为称“海报”。介绍视频使用 `introVideoList`，推荐视频使用 `rcmdVideoList`，在相应 `fileInfoList` 的 `objectIdList` 中按“视频、对应海报”的顺序成对传入。仅替换海报时先确认对应的视频对象。实际用途不明确时，先确认用户要改哪个展示位置。[更新应用文件信息](https://developer.huawei.com/consumer/cn/doc/app/agc-help-publish-api-app-file-info-update-0000002236041430/) · [文件顺序与设备字段](https://developer.huawei.com/consumer/cn/doc/app/agc-help-publish-api-data-fileinfo-0000002236041466/)
- **受限权限使用场景视频（版本提审页「应用隐私说明 → 使用场景视频」）**：优先使用一步工作流 `harmony-ops app permission-video`。先用 `app permission-video --list` 查看当前版本检测到的受限 ACL 权限（`restricted=true`）与设备范围；再执行 `app permission-video --permission <权限名> --file <demo.mp4> [--device phone,tablet,pc] [--lang zh-CN]` 一次完成 OBS 上传（MP4/MOV，≤500MB）与 `PUT /api/publish/v3/app-file-info`（`packagePermissionIntroVideoList`）绑定，已有 `objectId` 可用 `--object-id` 复用，预演可加 `--dry-run`。权限描述、设备范围与普通权限使用理由由 AGC 从已上传 `.app` 包的 `module.json5` 自动解析，不通过 API 改写；绑定成功后 `app show` 的 `aclPermission[].videoObjectId` 可能仍显示旧值，但 AGC 网页端已即时生效。

## 游戏后端接口

`game serve` 默认监听回环地址。对接方通过 HTTPS 网关提供华为已登记的九个 URL，映射至对应路径。服务验签并把业务请求 POST 至配置的后端同名路径。游戏数据、角色归属、商品资格、库存、价格和订单 payload 由游戏后端确认。响应带有数值 result 和该接口约定的数据字段。

| 路径 | 后端职责 |
|---|---|
| /players、/player-roles | 批量玩家资料及玩家角色 |
| /overview、/match-tags、/matches | 游戏概要、战绩筛选标签及分页战绩 |
| /asset-summary、/asset-detail | 玩家资产概要及明细 |
| /store-roles | 按用户返回真实 roleList，服务为每个角色签名 |
| /store-order | 用 requestId 作为数据库唯一业务键。核对用户、区服、商品、币种、分价与数量，返回同一次下单的 payload。服务签名并在项目目录保存成功回执 |

重试相同订单时复用原 requestId 和业务字段。处理超时后，游戏后端需按该键恢复之前结果。运行多个实例时，订单唯一约束放在共享业务数据库。将游戏后端接口置于可信服务网络，入口 TLS 在网关终止。
