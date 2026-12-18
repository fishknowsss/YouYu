# YouYu

YouYu 是 Fishknowsss 个人开发的免费开源软件，为 Windows x64 与 macOS Apple Silicon 提供 Mihomo 桌面客户端。小白模式一键启停，专业模式可选节点、测延迟和带宽、检查连通性、管理订阅与导出诊断。请自备订阅。

[官网](https://fishknowsss.github.io/YouYu/)　[使用指南](https://fishknowsss.github.io/YouYu/guide.html)　[更新记录](CHANGELOG.md)　[反馈问题](https://github.com/fishknowsss/YouYu/issues)

## 稳定版下载

<!-- published -->
| 平台 | 安装包 | 校验 |
| --- | --- | --- |
| Windows 10 / 11 x64 | [YouYu 2.0.0](https://github.com/fishknowsss/YouYu/releases/download/v2.0.0/YouYu-2.0.0-x64.exe) | [发布记录](https://github.com/fishknowsss/YouYu/releases/tag/v2.0.0) |
| macOS 14+ Apple Silicon | [YouYu 2.0.0](https://github.com/fishknowsss/YouYu/releases/download/v2.0.0/YouYu-2.0.0-arm64.dmg) | [发布记录](https://github.com/fishknowsss/YouYu/releases/tag/v2.0.0) |
<!-- /published -->

从 1.x 升级请手动下载安装包。先停止代理、关闭旧版开机启动并退出，备份应用和数据。Windows 版安装到当前用户目录，Mac 版请将 YouYu 拖入“应用程序”。

## 使用 YouYu

Windows 和 Mac 共用 MyGo、Go 业务核心、React 界面、接口与测试。两个平台均包含桌宠、完整功能入口及一份离线 Mihomo 内核，安装包不带订阅。内核启用 gVisor，保留 WireGuard、Tailscale、SSH 等全部上游出站类型。界面以 Mac 稳定版为基准，保留各自的窗口、托盘或菜单栏、系统代理、TUN 权限和安全存储。

- 2.0 采用免费分发方式。Windows 可能提示“未知发布者”，Mac 应用使用本地签名，未经 Apple 公证。请核对官方 Release 的 SHA256 清单，保留系统安全保护。应用内更新还会核对 Ed25519 签名。
- Mac 保留独立的 TUN 服务。每次开机后首次启用 TUN 或更新应用后首次使用时，按系统提示授权。普通代理无需此授权。关闭 TUN 或退出会停止隧道。
- 首次启动直接进入本地模式。在专业模式的“设置”里保存自己的订阅，回到首页启动。桌宠使用独立透明窗口，不需要额外的浏览器进程。双击桌宠可打开主窗口，在托盘或菜单栏可关闭或重新显示桌宠。
- Windows 双击即可使用，也支持右键“以管理员身份运行”。再次打开会唤回已有窗口。开启 TUN 时，只有缺少权限才会请求系统授权。安装和更新都只作用于当前用户。
- 云服务默认关闭。仅在专业模式左下角连续点击版本号 7 次打开管理窗口。开启后可登记或切换身份、管理设备名称、编辑有权限的配置、同步订阅、上报流量和接收通知。启用时沿用旧身份，待验证的用户需重新输入口令。设备签名密钥由本机安全存储保护。关闭后使用本机设置，旧身份和未确认批次保留。软件更新独立于云服务。
- 同一次运行内，重连复用刚更新的订阅，刷新周期从上次成功获取开始计算。节点页的“启动并更新”会获取新订阅并连接。连接等待时再次点击电源键可取消。已连接时可取消订阅更新并保留现有连接。普通启动首次连接时先取新内容，失败时保留上次可用副本。
- 专业模式“测试”按需检测 15 个站点，完成后首页显示当前节点当天的可用度。停止测试会取消未完成的请求。首页直接使用节点列表已有的延迟数据。点击“自动”优先复用最近一分钟的可用结果，需要时再分批测速。手选节点会取消这次自动选择。
- 用内置规则和自动选点时，若 GitHub 发布文件持续下载缓慢，YouYu 会尝试让后续下载连接使用同组的其他可用节点。原连接会继续传输。若下载工具没有自动重试，可重新开始下载。手动选点后，下载也会跟随你的选择。
- 初次迁移在旧档案旁建立独立的 `v2` 子目录。Windows 位于 `%APPDATA%\YouYu`，Mac 位于 `~/Library/Application Support/YouYu`。先在旧版停止代理、同步用量并关闭开机启动，退出后备份整个目录再升级。Windows 首次迁移或接续旧用量时，如果旧版仍占用数据，请先退出旧版再重试。请勿同时运行两代程序或复制身份凭据给其他人。
- 本地模式只读旧档案。明确启用云服务后，如有尚未编号的旧用量，首次补报前会在原目录保留 `traffic.before-youyu2.json`，并为两版写入相同的待报编号。回退时沿用当前的 `traffic.json`，避免恢复过期副本导致重复计量。
- 回到旧版前先停止代理、确认系统网络恢复并退出 2.0。保留新旧档案，使用原版应用及原档案。备份或恢复 2.0 数据时复制整个 `v2` 目录，包括本机流量主档 `local-usage.json`、同名的 `.bak`、`.initialized` 和可能存在的 `.delta` 增量。主档损坏或丢失时会尝试用备份恢复，损坏原件以 `.damaged-*` 留存。若提示无法安全恢复，退出后先保留当前目录，再从同一次备份成套还原本机流量文件，避免混入其他日期的增量或覆盖云端待报记录。2.0 中新增的数据不会自动反写旧版。升级回退、云端补报和双端原生回归的实测范围见 [LOG.md](LOG.md)。

## 从源码运行

需要 Node.js 24 和 npm、Go 1.27.3 或更高版本。Node.js 仅用于开发和构建。Windows 需要 WebView2 和提供 windres、gcc 的 MinGW-w64。Apple Silicon Mac 需要 macOS 14 或更高版本及 Xcode 命令行工具。

```sh
npm ci
npm run build:core
npm run validate:mihomo
npm run build
```

首次构建从固定提交校验上游源码及 Go 依赖。构建后的客户端可以离线启动。`npm run dev` 启动真实应用，会使用当前用户的本机档案。日常验证优先使用下方隔离测试。

| 命令 | 用途 |
| --- | --- |
| `npm test` | React、共享接口、工具链及 Go 测试 |
| `npm run test:race` | 重建本机开发产物，带真实内核执行竞态检测 |
| `npm run test:payload` | 在本机开发构建后验证压缩和解压 |
| `npm run test:install` | Windows 开发构建后在隔离目录验证安装、卸载和回退 |
| `npm run test:window` | 验收程序的真实窗口、权限、交互和内核意外退出恢复 |
| `npm run test:hibernate` | 主窗休眠、唤回和桌宠释放 |
| `npm run test:product` | Windows 正式入口与进程树采样，Mac 业务协议、内核、临时签名更新及回退 |
| `npm run typecheck`、`npm run lint`、`npm run vet` | 类型、脚本和 Go 静态检查 |
| `npm run test:worker`、`npm run typecheck:worker` | 可选云服务的本地测试 |
| `npm run site:build`、`npm run validate:repo` | 生成官网与演示，核对已发布版本、接口清单及仓库 |

原生应用和构建脚本位于 [native/mygo](native/mygo)，业务代码位于 [internal/biz](native/mygo/internal/biz)，共享前端位于 [src](src)。[site](site) 只包含官网模板和无真实用户数据的演示。云服务在 [cloudflare/youyu-traffic](cloudflare/youyu-traffic) 独立维护。

维护时阅读 [工程约定](AGENTS.md)、[进度与交接](LOG.md) 和 [发布检查清单](docs/release-packaging.md)。请先脱敏诊断内容，不要公开订阅、身份凭据和私人数据。安全问题按 [SECURITY.md](SECURITY.md) 处理。

## 许可证与署名

Copyright (c) 2026 Fishknowsss

自 2.0 起，YouYu 自有代码和文档按 [GNU GPL 第 3 版](LICENSE)（`GPL-3.0-only`）提供。分发修改版时请标明改动，并按许可证提供对应源码。此前已按 MIT 发布的版本继续适用原许可。项目不提供任何担保。

[品牌与原创美术](BRANDING.md)另列使用说明。Mihomo 以独立进程运行，随包保留 [GPL 3.0](resources/mihomo/LICENSE-GPL-3.0.txt) 和[对应源码说明](resources/mihomo/SOURCE.md)。第三方组件保留各自的[许可与署名](THIRD-PARTY-NOTICES.txt)。
