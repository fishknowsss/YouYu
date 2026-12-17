# YouYu 桌面版构建与交付

2.0 起只有一个仓库、一条 main、一个 package.json 版本和一个 vX.Y.Z 标签。Windows x64 和 Apple Silicon 使用相同功能和默认值。每份应用自带一份启用 gVisor 并保留完整客户端出站的离线 Mihomo，云服务默认关闭，安装包不含订阅。Windows 1.x 流程仅在[历史标签](https://github.com/fishknowsss/YouYu/blob/v1.8.7/docs/release-packaging.md)查阅。不要执行旧打包命令。

## 日常开发

- 先按 README 准备工具。Windows 图标与版本资源需要 MinGW-w64 windres。日常用 npm run build 和与改动有关的测试，开发包不向外部查询更新。不要为中间步骤打包、改稳定版号或重建旧资产。
- 下载 Mihomo 源码或缓存、上传 Release、核验远端前运行 npm run release:network:preflight。build:core 与 release:verify:remote 会自行预检。保持通过的代理环境。遇到失败先核对环境、监听、WinINET 和当前运行端口，仅记录脱敏信息、字节数与速度。禁止写死本地端口，禁止打印令牌、含凭据地址或进程参数。
- Validate 和 Build Desktop 均须执行 npm run build:core 与 npm run validate:mihomo。核验上游出站解析器、构建标签、仅服务端的裁剪范围、WireGuard 回环收发和混合配置。Validate 另用随应用打包的内核验证订阅加载、刷新与转发。
- 只使用临时用户目录、临时注册项和本机回环服务做自动化。涉及接管代理、TUN、真实登录项、休眠或已安装应用的操作在获准的测试机进行。测试记录和未验项目统一写入 LOG.md。

## 正式构建

只有在明确授权后才可推送、打标签、发布、切换更新源和部署。生产 Worker 单独审批。预先确认两个平台实际安装、备份、回退、界面、网络和性能记录，核对 package.json 与锁文件、更新说明和双端交付目标。官网与 README 的已发布信息由 site/published.json 生成，未发布版本不得提前指向线上。

1. 更新发布说明，运行 npm run site:build 和 npm run validate:repo。经授权合入 main 后在干净 runner 等待同一提交的 Validate 全绿，包括双端原生及 Windows PowerShell 5.1 进程边界测试。失败使用 gh run view RUN_ID --log-failed 排查，修正后从新提交重新验证。
2. 确认 main、当前提交和 vX.Y.Z 精确对应。只推这一枚新标签，禁止批量推送、移动旧标签或使用本地重建的副本。Build Desktop 会检查 main 和精确提交的 Validate 结果。
3. 两个临时 runner 各执行一次 npm run dist:desktop。成品输出到全新的 out/desktop/平台 目录，拒绝覆盖旧交付。Windows 用相同证书依次签内核、应用、安装器，嵌入已签内核的摘要，核对发布者、指纹和时间戳，隔离验证已封装内容。Mac 使用 Developer ID、强化运行时及时间戳，提交签名磁盘映像，校验公证票据和 Gatekeeper，再从同一应用生成更新包。参见 [Apple 公证流程](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow)。
4. 汇总步骤只收同次运行、同一尝试的双端结果。核对版本、平台及同一份 Mihomo 对应源码，使用现有 Ed25519 更新密钥签署两个独立描述。同一遍读取生成摘要和签名。公钥保存在 native/mygo/product/update-channel.json。Mac 更新描述同时保留旧版用的原始摘要签名。签名文件绝不来自本地团队包。任何失败重新运行整个构建，禁止跨尝试拼接。
5. 等待 Build Desktop 全部通过。保存该次唯一的 desktop-vX.Y.Z-提交SHA-尝试号 构建产物。下载到全新空的 release 目录，保留原始名称和字节，执行 npm run release:verify 和 npm run release:archive。校验清单不能重写。release-archive 按 2.x 起的当前版本与前两版保留，1.x 回退档案另外保留。遇到更高版本须停止复核。不得读取、覆盖或上传 team-builds、local-subscription-builds、私人订阅及本地用户档案。

## 受保护的环境

- Windows 环境 windows-x64 使用 YOUYU_WINDOWS_PFX_BASE64、YOUYU_WINDOWS_PFX_PASSWORD 机密及 YOUYU_WINDOWS_PUBLISHER_NAME 变量。证书仅导入一次性 runner 的当前用户证书库。正式签名从证书库按指纹选择。
- Mac 环境 mac-arm64 使用 YOUYU_MAC_SIGN_ID 变量及 YOUYU_MAC_P12_BASE64、YOUYU_MAC_P12_PASSWORD、YOUYU_NOTARY_P8_BASE64、YOUYU_NOTARY_ID、YOUYU_NOTARY_ISSUER 机密。临时钥匙串只存在本次 runner。
- desktop-update 只给签署步骤提供 YOUYU_UPDATE_PRIVATE_KEY 的 Ed25519 PEM。desktop-release 仅用于人工授权的发布。配置环境审批、限定标签与 main 和密钥权限，禁止把签名材料留在仓库、日志、Actions 附件或安装包。缺少签名身份时只能开发测试。

## 交付与回退

一次 Release 只提供两个产品下载。以下七个文件必须齐全且不能混入其余文件。X.Y.Z 为统一的应用版本，K 为 resources/mihomo/manifest.json 中的内核版本。

| 文件 | 用途 |
| --- | --- |
| YouYu-X.Y.Z-x64.exe | Windows 安装及应用内更新 |
| YouYu-X.Y.Z-arm64.dmg | Mac 拖入应用程序文件夹 |
| YouYu-X.Y.Z-arm64-update.tar.gz | 同一份 Mac 应用供自动更新 |
| latest-windows-x64.json、latest-mac-arm64.json | 签名绑定版本、目标、地址、大小和 SHA256 |
| YouYu-X.Y.Z-Mihomo-vK-source.tar.gz | 对应的内核源码、修改说明和构建脚本 |
| SHA256SUMS.txt | 其余六个文件按名称排序的 SHA256 |

1. 取得明确发布授权后，从未漂移的 main 手动启动 Publish GitHub Release，指定精确标签、成功的 Build Desktop 运行 ID 及发布说明。工作流核对标签提交和构建来源，只从已核验的附件创建草稿及发布。如遇已有草稿或同名资产，停止检查，禁止直接覆盖。
2. 执行 npm run release:verify:remote。它核对 GitHub 返回的标签、七个资产名、来源与大小，重新计算远端内容的 SHA256，核验两份更新描述及本地和远端清单逐字节一致。旧 Windows 档案可用 npm run release:verify:remote -- --archive --version 1.8.7 只读核对原有 11 个资产、三份 YAML 和 SHA512。禁用临时命令替代正式核验。
3. 确认稳定后，经授权将 site/published.json 更新为单字段 version，更新 README 和 CHANGELOG，执行 npm run site:build、npm run validate:repo，同步官网并核对线上版本、说明和两个下载。旧 Mac 客户端依赖 docs/mac/latest-mac-arm64.json，须在旧版真实升级和回退验证后另获授权，按字节复制已发布的兼容描述。不得生成虚假的旧 Windows YAML 或将新安装器伪装成 NSIS 更新。
4. 从 1.x 迁移先退出原版、关闭旧登录项并备份用户目录及原程序。Windows 保留旧整机安装，2.x 独立安装到当前用户目录。Mac 替换前保留原应用。若失败，恢复原程序，确认系统代理和路由恢复后再启动原版。不得同时运行两代客户端，除非明确确认迁移范围，避免覆盖原始档案。2.x 更新在应用同盘暂存，主窗可用后提交，失败回滚。遇到中断时保护旧版和备份，禁止强制删除未知文件。
