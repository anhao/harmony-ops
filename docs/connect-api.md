# 鸿蒙运营 Skill · Connect API 接入分析

核对日期为 2026-12-06。下表覆盖华为 Connect API 的 11 个业务类别的 140 个业务接口参考页，按文档条目计数，排除指南、数据模型和错误码。每行链接指向华为接口原文。此表用于设计和实施，账号角色、业务开通状态及真实调用结果需在接入时验证。

## 上架流程

1. 以目标包名定位应用和 APP ID。首次创建应用时确定普通应用或元服务。
2. 准备普通商店发布时，先查询账号的发布证书列表（`certType=2`）。优先复用构建环境持有对应签名密钥的有效证书，已有应用优先匹配原签名配置。只有查询成功且确认发布证书列表为空，才使用应用签名密钥对应的 CSR 申请首张发布证书。有记录但证书过期或找不到对应私钥时，明确报告原因，按证书更新或密钥恢复流程处理。查询失败或无法识别返回结构时终止创建，以免额外占用证书名额。接口参数表将列表命名为 `certInfo`，示例使用 `certList`，需要兼容并用真实响应验证。取得 certId 后按 appId、发布类型、有效期和所需 ACL 核对可复用的 Profile。申请发布 Profile 使用 certId、appId 和 provisionType=2。Service Account 私钥只用于业务 API 鉴权。
3. 有受限 ACL 时按 App 查询可申请项，按实际用途提交理由和所需材料，查询状态，获批后写入 Profile。得到 .cer 和 .p7b 后由构建环境签名。
4. 上传软件包与素材，关联包并检查编译结果，按需要在测试版本验证。提审前确认内容分级，年龄分级接口另用 API 客户端，也可在控制台完成。提交版本后回读审核与上架状态。
5. 运营使用 Reports 的用户、分发和安装质量报表。按业务需要接入评论、商品与游戏专属能力。

## 接口与接入方式

“Service Account”表示参考页提供此鉴权分支。两个文件实体上传接口沿用前一步返回的专用签名头。华为发起的游戏接口需由游戏后端提供服务并验签。

[Connect API 总览](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-connect-api-introduction-0000002270974725) · [服务端授权](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-connect-api-obtain-server-auth-0000002271134661#section104621343151212)

### Testing API（27 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [新建测试版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-add-test-version-0000002236041526) | Service Account | `testing create` |
| [查询上架自检报告信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-get-detect-task-0000002525033189) | Service Account | `testing self-check` |
| [添加软件包](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-add-test-package-0000002236201330) | Service Account | `testing add-package` |
| [更新测试版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-modify-test-version-0000002271160657) | Service Account | `testing update` |
| [更新测试生效版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-release-test-version-0000002271000713) | Service Account | `testing promote` |
| [更新有效期内的测试版本信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-update-test-version-opentest-0000002236041530) | Service Account | `testing update-window` |
| [提交测试版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-submit-test-version-0000002236201334) | Service Account | `testing submit` |
| [新增测试群组](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-add-test-group-0000002271160661) | Service Account | `testing group-create` |
| [查询测试群组列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-get-test-grouplist-0000002271000717) | Service Account | `testing group-list` |
| [删除测试群组](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-delete-test-group-0000002236041534) | Service Account | `testing group-delete` |
| [修改测试群组](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-edit-test-group-0000002634718664) | Service Account | `testing group-update` |
| [查询测试群组成员](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-query-test-user-0000002664997773) | Service Account | `testing members` |
| [新增测试群组成员](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-add-test-group-user-0000002236201338) | Service Account | `testing member-add` |
| [删除测试群组成员](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-delete-test-group-user-0000002271000721) | Service Account | `testing member-delete` |
| [发送邀请测试通知](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-post-test-notify-0000002236041538) | Service Account | `testing invite` |
| [生成邀请码](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-add-invite-code-0000002236201342) | Service Account | `testing code-create` |
| [删除邀请码](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-delete-invite-code-0000002634878570) | Service Account | `testing code-delete` |
| [查询测试群组邀请码](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-get-invite-code-0000002271160669) | Service Account | `testing code-list` |
| [停止邀请码](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-stop-invite-code-0000002271000725) | Service Account | `testing code-stop` |
| [停止测试版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-stop-test-version-0000002236041542) | Service Account | `testing stop` |
| [删除测试版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-delete-test-version-0000002236201346) | Service Account | `testing delete` |
| [创建公开链接](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-create-open-test-link-0000002665117715) | Service Account | `testing link-create` |
| [修改公开链接](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-edit-open-test-link-0000002634718666) | Service Account | `testing link-update` |
| [查询公开链接](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-query-open-test-link-0000002664997775) | Service Account | `testing link-get` |
| [查询测试问题反馈维度](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-query-feedback-dimension-0000002634878572) | Service Account | `testing feedback-dimensions` |
| [查询测试问题反馈](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-query-feedback-0000002665117717) | Service Account | `testing feedback-list` |
| [删除测试问题反馈](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-test-api-delete-feedback-0000002634718668) | Service Account | `testing feedback-delete` |

### Upload Management API（6 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [获取文件上传地址](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-upload-api-upload-url-0000002236201294) | Service Account | `upload address` |
| [上传文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-upload-api-upload-file-0000002271160621) | 使用上传地址附带的签名头 | `upload file` |
| [分片上传初始化](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-upload-api-obbfile-init-0000002271000677) | Service Account | `upload multipart-init` |
| [获取分片上传地址](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-upload-api-obbfile-uploadurl-0000002236041490) | Service Account | `upload multipart-address` |
| [上传分片实体](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-upload-api-obbfile-upload-0000002236201298) | 使用上传地址附带的签名头 | `upload file` |
| [合并分片](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-upload-api-obbfile-compose-0000002271160625) | Service Account | `upload multipart-complete` |

### Publishing API（31 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [创建APP ID](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-create-appid-0000002526543939) | Service Account | `app create` |
| [查询应用包名对应的appid](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-appid-list-0000002271000617) | Service Account | `app resolve` |
| [查询团队账号下的成员角色列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-teamid-member-list-0000002679253743) | Service Account | `app team` |
| [查询应用信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-appinfo-query-0000002236041422) | Service Account | `app show` |
| [更新应用基本信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-appinfo-update-0000002236201246) | Service Account | `app update` |
| [更新应用语言信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-language-info-update-0000002271160569) | Service Account | `app language-update` |
| [删除应用语言信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-language-info-delete-0000002271000621) | Service Account | `app language-delete` |
| [更新应用文件信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-app-file-info-update-0000002236041430) | Service Account | `app file-update` |
| [更新应用软件包信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-app-package-info-update-0000002236201250) | Service Account | `app package-bind` |
| [更新版本上架时间](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-update-release-time-0000002271160573) | Service Account | `app release-time` |
| [更新分阶段发布](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-phased-release-0000002271000625) | Service Account | `app phased-release` |
| [查询应用软件包信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-query-package-info-0000002328848469) | Service Account | `app package-show` |
| [查询软件包编译状态](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-query-compile-status-0000002236041434) | Service Account | `app compile-status` |
| [查询应用所有版本类型的版本列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-query-brief-info-list-0000002236201254) | Service Account | `app versions` |
| [查询应用未处理的问题工单](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-post-app-version-voc-0000002495233986) | Service Account | `app issues` |
| [查询需要上传的资质文件信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-query-tag-qual-dependent-0000002271160577) | Service Account | `app required-qualifications` |
| [提交资质审核任务](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-post-qualification-review-0000002271000629) | Service Account | `app qualification-submit` |
| [查询资质审核任务详情](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-get-qualification-review-0000002236041438) | Service Account | `app qualification-show` |
| [修改资质审核任务](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-put-qualification-review-0000002422530746) | Service Account | `app qualification-update` |
| [撤销资质审核任务](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-cancel-qualification-review-0000002236201258) | Service Account | `app qualification-cancel` |
| [删除资质审核任务](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-delete-qualification-review-0000002526538788) | Service Account | `app qualification-delete` |
| [新建用户协议](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-create-user-agreement-0000002271160581) | Service Account | `app agreement-create` |
| [查询用户协议列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-query-user-agreement-0000002236041442) | Service Account | `app agreement-list` |
| [更新用户协议](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-update-user-agreement-0000002294845626) | Service Account | `app agreement-update` |
| [提交隐私政策协议](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-put-privacy-agreement-0000002271000633) | Service Account | `app privacy-submit` |
| [查询隐私政策协议列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-query-privacy-agreement-0000002328924925) | Service Account | `app privacy-list` |
| [更新隐私政策协议](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-update-privacy-agreement-0000002328805169) | Service Account | `app privacy-update` |
| [申请年龄分级](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-post-app-age-rating-0000002236201262) | API 客户端 | `app age-rating` |
| [提交发布](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-app-submit-0000002271160585) | Service Account | `release submit`（`app submit` 使用相同的目标校验和参数）；提交前只读检查用 `release check` |
| [撤销审核](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-on-shelf-cancel-0000002271000637) | Service Account | `app withdraw` |
| [下架应用](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-publish-api-app-shelf-off-0000002236041450) | Service Account，另须允许清单资格 | `app unpublish` |

### Provisioning API（17 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [申请证书](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-apply-cent-0000002236201302) | Service Account | `provision cert-create`，发布证书用 `cert ensure` |
| [查询证书](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-query-cent-0000002271160629) | Service Account | `provision cert-list` |
| [删除证书](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-delete-cent-0000002271000685) | Service Account | `provision cert-delete` |
| [批量添加设备](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-add-device-0000002236041498) | Service Account | `provision devices-add` |
| [查询设备列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-query-device-0000002236201306) | Service Account | `provision devices` |
| [删除设备](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-delete-device-0000002271160633) | Service Account | `provision devices-delete` |
| [申请Profile](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-apply-provision-0000002271000689) | Service Account | `provision profile-create` |
| [查询Profile列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-query-provision-0000002236041506) | Service Account | `provision profiles` |
| [修改Profile绑定的设备](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-update-provision-0000002469198766) | Service Account | `provision profile-devices` |
| [删除Profile](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-delete-provision-0000002236201310) | Service Account | `provision profile-delete` |
| [查询可申请的ACL权限列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-eligible-acl-0000002554975044) | Service Account | `provision acl-eligible` |
| [申请受限ACL权限](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-applyacl-0000002502198721) | Service Account | `provision acl-apply` |
| [查询受限ACL权限的申请状态](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-getaclapplystatus-0000002469246150) | Service Account | `provision acl-status` |
| [查询已申请的受限ACL权限](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-getacl-0000002465770113) | Service Account | `provision acl-approved` |
| [新增证书指纹](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-add-fingerprints-0000002431201480) | Service Account | `provision fingerprints-add` |
| [查询证书指纹](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-get-fingerprints-0000002431361316) | Service Account | `provision fingerprints` |
| [删除证书指纹](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-provision-api-delete-fingerprints-0000002464839925) | Service Account | `provision fingerprints-delete` |

### Domain Management API（5 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [查询元服务的域名配置信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-domain-api-get-domain-0000002271000701) | Service Account | `domain show` |
| [新增/更新元服务的域名配置信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-domain-api-post-domain-0000002236041522) | Service Account | `domain update` |
| [查询域名修改次数/配置上限](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-domain-api-get-domain-config-0000002236201326) | Service Account | `domain limits` |
| [下载域名配置文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-domain-api-download-domain-config-0000002271160653) | Service Account | `domain verification-file` |
| [预检查业务域名配置](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-domain-api-precheck-0000002295134522) | Service Account | `domain check` |

### Reports API（10 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [获取HarmonyOS应用或元服务用户分析的报表文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-user-analysis-export-0000002271160681) | Service Account | `reports users-export` |
| [获取HarmonyOS应用下载安装的报表文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-app-download-export-0000002271000737) | Service Account | `reports downloads-export` |
| [获取HarmonyOS应用安装失败的报表文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-app-install-failed-0000002236041554) | Service Account | `reports failures-export` |
| [获取元服务分发分析的报表文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-distribute-analysis-export-0000002236201358) | Service Account | `reports fa-export` |
| [获取AppFreeze指标](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-appfreeze-0000002309619750) | API 客户端 | `reports freeze` |
| [获取Crash指标](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-crash-0000002343738625) | API 客户端 | `reports crash` |
| [获取崩溃指标](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-crash-v2-0000002782926773) | API 客户端 | `reports crash-trend` |
| [获取冻屏指标](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-appfreeze-v2-0000002753327850) | API 客户端 | `reports freeze-trend` |
| [获取泄漏指标](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-leak-0000002782758665) | API 客户端 | `reports leak-trend` |
| [上传符号表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-report-api-upload-symbol-table-0000002753159688) | API 客户端 | `reports upload-symbols` |

### Comments API（4 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [查询应用评论列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-comapi-getreviews-0000002750049650) | API 客户端 | `comments list` |
| [查询单个评论详情](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-comapi-getreviewinfo-0000002749889768) | API 客户端 | `comments show` |
| [回复评论和回复](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-comapi-reviewreply-0000002779448837) | API 客户端 | `comments reply` |
| [查询应用评分列表](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-comapi-app-rating-list-0000002779488687) | API 客户端 | `comments ratings` |

### PMS API（22 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [上传资源](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-uploadres-0000002750009272) | API Client 或 OAuth Client | `products upload-image` |
| [创建商品](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-addproduct-0000002750169154) | API Client 或 OAuth Client | `products create` |
| [提交商品审核](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-subprodreview-0000002779608183) | API Client 或 OAuth Client | `products submit` |
| [批量创建商品](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-batchaddproduct-0000002779728333) | API Client 或 OAuth Client | `products create-batch` |
| [创建商品订阅分组信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-addproductgroup-0000002750009274) | API Client 或 OAuth Client | `products subscription-group-create` |
| [更新商品订阅分组信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-updateproductgroup-0000002750169156) | API Client 或 OAuth Client | `products subscription-group-update` |
| [查询商品订阅分组信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-getproductgroup-0000002779608185) | API Client 或 OAuth Client | `products subscription-groups` |
| [更新商品订阅分组等级信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-updateproductgrouplevel-0000002779728335) | API Client 或 OAuth Client | `products subscription-levels-update` |
| [查询商品详情](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-getproductinfo-0000002750009276) | API Client 或 OAuth Client | `products show` |
| [按条件查询商品信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-bygetproductinfo-0000002750169158) | API Client 或 OAuth Client | `products list` |
| [更新商品信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-updateproduct-0000002779608187) | API Client 或 OAuth Client | `products update` |
| [批量更新商品](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-batchupdateproduct-0000002779728337) | API Client 或 OAuth Client | `products update-batch` |
| [批量激活商品](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-batchactproduct-0000002750009278) | API Client 或 OAuth Client | `products activate` |
| [批量去激活商品](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-batchdeactproduct-0000002750169160) | API Client 或 OAuth Client | `products deactivate` |
| [查询是否有在线商品](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-isproductactive-0000002779608189) | API Client 或 OAuth Client | `products online` |
| [创建商品促销信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-addpromotion-0000002779728339) | API Client 或 OAuth Client | `products promotion-create` |
| [更新商品促销信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-updatepromotion-0000002750009280) | API Client 或 OAuth Client | `products promotion-update` |
| [查询商品促销详情](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-getpromotioninfo-0000002750169162) | API Client 或 OAuth Client | `products promotion-show` |
| [按条件查询商品促销信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-bygetpromotioninfo-0000002779608191) | API Client 或 OAuth Client | `products promotions` |
| [批量上线商品促销活动](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-batchactpromotion-0000002779728341) | API Client 或 OAuth Client | `products promotions-activate` |
| [批量下线商品促销活动](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-batchdeactpromotion-0000002750009282) | API Client 或 OAuth Client | `products promotions-deactivate` |
| [查询关联APP已有商品类型](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-pms-api-getappproducttype-0000002750169164) | API Client 或 OAuth Client | `products types` |

### 在玩服务API（8 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [批量查询玩家基本信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-batchgetplayerinfo-0000002772518036) | 华为调用游戏后端，由开发者验签 | `game serve` → `/players` |
| [批量查询玩家角色信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-batchgetplayerroleinfo-0000002801757821) | 华为调用游戏后端，由开发者验签 | `game serve` → `/player-roles` |
| [上传/下架游戏资源](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-uploadandremove-0000002772358072) | 游戏资源同步专用签名 | `game sync-resources` |
| [查询游戏概要信息](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-getgamesummaryinfo-0000002801597905) | 华为调用游戏后端，由开发者验签 | `game serve` → `/overview` |
| [查询战绩筛选标签](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-getfiltertags-0000002772518038) | 华为调用游戏后端，由开发者验签 | `game serve` → `/match-tags` |
| [分页查询玩家战绩](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-getmatchrecords-0000002801757823) | 华为调用游戏后端，由开发者验签 | `game serve` → `/matches` |
| [查询资产概要](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-getassetsoverview-0000002772358074) | 华为调用游戏后端，由开发者验签 | `game serve` → `/asset-summary` |
| [查询资产明细](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-playing-api-queryassetdetails-0000002801597907) | 华为调用游戏后端，由开发者验签 | `game serve` → `/asset-detail` |

### 游戏道具商城API（2 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [查询玩家区服角色](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-game-item-store-api-getplayerroles-0000002749806816) | 华为调用游戏后端，由开发者验签 | `game serve` → `/store-roles` |
| [下单](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-game-item-store-api-orders-0000002749646940) | 华为调用游戏后端，由开发者验签 | `game serve` → `/store-order` |

### 资源包后台下载API（8 项）

| 华为接口参考 | 接入方式 | CLI 命令或回调路径 |
|---|---|---|
| [新增资源包版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-addpkg-0000002779731969) | API 客户端 | `assets create` |
| [资源包文件上传申请](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-pkgupload-0000002779611833) | API 客户端 | `assets upload-address`，完整传输用 `assets upload-file` |
| [资源包文件上传确认](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-pkguploadconfirm-0000002750172796) | API 客户端 | `assets upload-confirm` |
| [修改资源包版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-modifypkg-0000002750012924) | API 客户端 | `assets update` |
| [发布资源包版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-publishpkg-0000002779731971) | API 客户端 | `assets publish` |
| [删除资源包文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-deletepkg-0000002779611835) | API 客户端 | `assets delete-file` |
| [查询资源包版本](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-getpkg-0000002750172798) | API 客户端 | `assets versions` |
| [查询资源包文件](https://developer.huawei.com/consumer/cn/doc/doccenter-connect-api/agc-help-res-pkg-preload-api-getpkgdocument-0000002750012926) | API 客户端 | `assets files` |
