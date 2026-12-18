# YouYu 桌面版构建与交付

2.0 起只有一个仓库、一条 main、一个 package.json 版本和一个 vX.Y.Z 标签。Windows x64 和 Apple Silicon 使用相同功能和默认值。每份应用自带一份启用 gVisor 并保留完整客户端出站的离线 Mihomo，云服务默认关闭，安装包不含订阅。Windows 1.x 流程仅在[历史标签](https://github.com/fishknowsss/YouYu/blob/v1.8.7/docs/release-packaging.md)查阅。不要执行旧打包命令。

## 日常开发

- 先按 README 准备工具。Windows 图标与版本资源需要 MinGW-w64 windres。日常用 npm run build 和与改动有关的测试，开发包不向外部查询更新。不要为中间步骤打包、改稳定版号或重建旧资产。
- 下载 Mihomo 源码或缓存、上传 Release、核验远端前运行 npm run release:network:preflight。build:core 与 release:verify:remote 会自行预检。保持通过的代理环境。遇到失败先核对环境、监听、WinINET 和当前运行端口，仅记录脱敏信息、字节数与速度。禁止写死本地端口，禁止打印令牌、含凭据地址或进程参数。
- Validate 和 Build Desktop 均须执行 npm run build:core 与 npm run validate:mihomo。核验上游出站解析器、构建标签、仅服务端的裁剪范围、WireGuard 回环收发和混合配置。Validate 另用随应用打包的内核验证订阅加载、刷新与转发。
- 只使用临时用户目录、临时注册项和本机回环服务做自动化。涉及接管代理、TUN、真实登录项、休眠或已安装应用的操作在获准的测试机进行。测试记录和未验项目统一写入 LOG.md。

## Mac TUN 单独验收

仅在用户授权真实提权验收后，由仓库所有者从 main 手动运行 Check Mac TUN，输入本次已通过主线 Validate 的完整提交号。它只允许一次性 GitHub 托管 Mac。使用本次构建的服务和内核，将主程序替换为隔离的测试调用端。临时加载系统服务，检测 XPC 和隧道接口，通过本机 SOCKS5 验证数据往返，停止服务并核对路由恢复。代码只编进带 youyuhosted 标签的测试程序。该任务不测试个人电脑的授权弹窗，不签署更新，不生成发布附件。其余工作流不会触发该任务。

## 正式构建

只有在明确授权后才可推送、打标签、发布、切换更新源和部署。生产 Worker 单独审批。预先确认两个平台实际安装、备份、回退、界面、网络和性能记录，核对 package.json 与锁文件、更新说明和双端交付目标。官网与 README 的已发布信息由 site/published.json 生成，未发布版本不得提前指向线上。

1. 更新发布说明，运行 npm run site:build 和 npm run validate:repo。经授权合入 main 后在干净 runner 等待同一提交的 Validate 全绿，包括双端原生及 Windows PowerShell 5.1 进程边界测试。失败使用 gh run view RUN_ID --log-failed 排查，修正后从新提交重新验证。
2. 确认 main、当前提交和 vX.Y.Z 精确对应。只推这一枚新标签，禁止批量推送、移动旧标签或使用本地重建的副本。Build Desktop 会检查 main 和精确提交的 Validate 结果。
3. 两个临时 runner 各执行一次 npm run dist:desktop。成品输出到全新的 out/desktop/平台 目录，拒绝覆盖旧交付。Windows 不使用 Authenticode，核实内核、应用与安装器均为未签名，校验嵌入文件的原始摘要并用实际安装器完成安装、替换、失败回退与卸载。Mac 使用 ad hoc 签名与强化运行时，不使用开发者账号、商业证书、时间戳或公证。严格校验应用和 DMG，挂载后隔离启动、验证更新归档和失败回退。Validate 也在打标签前构建并测试双端实际分发格式。托管机直接启动不能证明从浏览器下载后的首次系统放行。
4. 汇总步骤只收同次运行、同一尝试的双端结果。核对版本、平台及同一份 Mihomo 对应源码，使用现有 Ed25519 更新密钥签署两个独立描述。同一遍读取生成摘要和签名。公钥保存在 native/mygo/product/update-channel.json。Mac 更新描述同时保留旧版用的原始摘要签名。签名文件绝不来自本地团队包。任何失败重新运行整个构建，禁止跨尝试拼接。
5. 等待 Build Desktop 全部通过。保存该次唯一的 desktop-vX.Y.Z-提交SHA-尝试号 构建产物。下载到全新空的 release 目录，保留原始名称和字节，执行 npm run release:verify 和 npm run release:archive。校验清单不能重写。release-archive 按 2.x 起的当前版本与前两版保留，1.x 回退档案另外保留。遇到更高版本须停止复核。不得读取、覆盖或上传 team-builds、local-subscription-builds、私人订阅及本地用户档案。

## 受保护的环境

- windows-x64 与 mac-arm64 只限制构建来源，不读取任何签名材料。平台签名不能替代项目的更新验签。下载说明须明示 Windows 未知发布者、macOS 未公证提示与官方校验清单，不要求用户关闭系统安全保护。
- Mac 保留 1.8.21 的独立特权服务和 XPC。主动开启 TUN 或手动连接时按需授权，仅在当前启动周期按本次应用的 CDHash 加载服务。没有跨重启的系统登录项，唤醒和后台修复不得申请新授权。主程序核对服务摘要、服务与主程序双向校验标识及 CDHash，服务还检查控制台用户，并仅运行固定大小、SHA256 与签名匹配的隔离内核。验证错误身份、内核替换、取消与服务退出清理，分别记录隔离验收与真实提权结果。
- desktop-update 只给签署步骤提供 YOUYU_UPDATE_PRIVATE_KEY 的 Ed25519 PEM。desktop-release 仅用于人工授权的发布。配置环境审批、限定标签与 main 和密钥权限，禁止把签名材料留在仓库、日志、Actions 附件或安装包。缺少更新私钥或签名不匹配时禁止交付。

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
