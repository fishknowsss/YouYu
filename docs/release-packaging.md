# YouYu 构建与发布

## 产物与版本契约
- 单版本号（`package.json`）、单标签（`vX.Y.Z`）、单 Release，仅分发 Windows x64 与 macOS Apple Silicon 两个无内置订阅版本。
- 每次 Release 固定 7 项公开文件（`K` 为 `resources/mihomo/manifest.json` 版本）：
  1. `YouYu-X.Y.Z-x64.exe`（Windows 安装与更新）
  2. `YouYu-X.Y.Z-arm64.dmg`（Mac 安装包）
  3. `YouYu-X.Y.Z-arm64-update.tar.gz`（Mac 自动更新载荷）
  4. `latest-windows-x64.json`、`latest-mac-arm64.json`（Ed25519 签名更新描述，Mac 同时保留旧版兼容签名）
  5. `YouYu-X.Y.Z-Mihomo-vK-source.tar.gz`（内核源码与构建说明）
  6. `SHA256SUMS.txt`（其余 6 项按名称排序的 SHA256）

## CI 与环境
- `Validate`（`checks` + `windows-cleanup` + `desktop` 双端原生验证）：`ubuntu-latest` 跑静态检查/Vitest/官网/Worker；双端分别校验内核、跑竞态测试、实窗检查与分发形态打包验证。
- 仅 Validate 复用内核。缓存按系统、架构、Go 版本、依赖、清单、补丁、构建脚本及源码归档工具精确匹配。命中后仍执行网络预检、`validate:mihomo` 和对应源码的回环测试。实窗与模拟分发在同一任务内复用已验收的前端资源，Mac 还复用平台工具和图标。验收程序和带更新公钥的分发程序分别链接、验包。
- 正式构建和签名任务关闭 Actions 的 Go 与 npm 缓存，不读取 Validate 产物。双端从标签源码独立构建内核，安装与回退检查通过后才上传。
- `Build Desktop`（push `v*.*.*` 触发）：核对 tag 与已通过 `Validate` 的 `main` 提交一致 → 双端打包并验证安装/挂载回退 → `assemble` 用 `desktop-update` 环境的 `YOUYU_UPDATE_PRIVATE_KEY` 签署更新描述并封存 `release/`。
- `Publish GitHub Release`（手动 dispatch）：下载同次签名产物 → `release:verify` → 创建并公开 Release → `release:verify:remote`。
- GitHub Environment 策略：`mac-arm64`、`windows-x64`、`desktop-update` 匹配 `v2.*` 标签；`desktop-release` 匹配 `main` 与 `v2.*` 标签。
- `Check Mac TUN`：仅在需要真实提权验证 macOS XPC/TUN 路由时从 `main` 手动触发一次性托管 Mac。

## 发版步骤
1. 更新 `package.json`、`package-lock.json`、`site/published.json`、`CHANGELOG.md`、`LOG.md`，执行 `npm run site:build`（界面有视觉变更时再执行 `npm run site:screenshots` 刷新 14 张明/暗截图与社交封面）与本地检查后推送 `main`。
2. 等 `Validate` 在该提交通过，推送对应 `vX.Y.Z` 标签触发 `Build Desktop`。
3. `Build Desktop` 通过后触发 `Publish GitHub Release` 公开 7 项资产。
4. 本地下载 7 项已发布资产到 `release/`，运行：
   - `npm run release:verify`
   - `npm run release:archive`（保留当前及前两版 2.x 与历史 1.x 档案，同时默认同步 `docs/mac/latest-mac-arm64.json`）
   - `npm run release:verify:remote`
5. 提交同步后的 `docs/mac/latest-mac-arm64.json` 与 `LOG.md` 并推送，运行 `npm run site:deploy:cf` 同步 `https://youyu.fishknowsss.com/`。
6. 下载加速源 `https://dl.fishknowsss.com/` 由 `cloudflare/youyu-download` 边缘缓存代理按白名单映射 GitHub Release 与 `/latest/` 更新描述，发版后自动生效。

## 兼容边界
- `2.0.x` 支持应用内直接升级；macOS `1.8.21` 通过 `docs/mac/latest-mac-arm64.json` 直接升级；Windows `1.x` 首次升级通过新 EXE 安装器完成并自动备份旧目录。
- 下载说明须保留 Windows 未知发布者与 macOS 首次放行指引；Windows 1.x 历史发布资产按原样只读保护。

## 双机开发与同步约定
- **随仓自动同步（单一事实源）**：仓库规则 `AGENTS.md`、发版文档 `docs/release-packaging.md`、跨端换行策略 `.gitattributes` 与自动化脚本 `scripts/` 均提交在 `main`，双机每次开工前先 `git pull --ff-only origin main` 即可同步。
- **提交前必填检查**：任一机器只要修改 `src/renderer/**`、`src/shared/**` 或 `site/**`，推送前须运行 `npm run site:build && npm run validate:repo && npm run format:check`，避免触发 CI `Check generated files against commit` 失败。
- **发布主机收尾**：单平台实机验证完成后优先推送 `fix/*` 或 `feature/*` 分支交由发布主机统一审查、合并、执行 `npm run site:screenshots`（如需更新截图版本号或视觉画面）并走完上方第 1–6 步发版与官网部署闭环。
