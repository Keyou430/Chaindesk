# OmniProxy — 全能双核融合代理客户端（Desktop & Android / Android TV）

## 下载安装

- [Windows x64 便携版 2.5.10（ZIP）](https://github.com/Keyou430/Chaindesk/releases/download/android-v0.1.0-dev.2/OmniProxy-2.5.10-windows-x64-portable.zip) · 完整解压到本机固定磁盘上可写的 NTFS 目录，运行 `OmniProxy.exe`。升级前请退出旧版并备份 `data` 目录。
- [Android 8.0 及以上 ARM64 开发版 0.1.0-dev.2（APK）](https://github.com/Keyou430/Chaindesk/releases/download/android-v0.1.0-dev.2/OmniProxy-0.1.0-dev.2-arm64-v8a-debug.apk) · 版本号 13，使用调试证书签名，可覆盖安装同签名的开发版 12。

[查看两个平台的发布说明、校验文件及对应源码](https://github.com/Keyou430/Chaindesk/releases/tag/android-v0.1.0-dev.2)

`OmniProxy` 是融合 **Clash Verge Rev（Mihomo `v1.19.33` 规则路由与策略组生态）**、**v2rayNG（Xray-core `v26.11.9` 顶级抗审查传输 + `hev-socks5-tunnel v2.20.0` 原生双 TUN 栈 + Android 系统级能力）** 以及 **代数隔离会话、预检放行与防泄漏状态机** 的全平台代理工程。

## 核心架构与目录结构

- `core/`（`github.com/omniproxy/core`）：**跨端 Go 统一核心层**
  - `subscription/`：全格式订阅解析、远程 `Subscription-Userinfo` 流量/到期元数据提取、`proxy-providers` 展平与 15+ 协议 URI 导入导出。
  - `qrcode/`：纯 Go 离线 ISO/IEC 18004 二维码 PNG 编码与图像解码器。
  - `xray/`：纯函数化 Xray 抗 DPI 出站构建器（`XHTTP`、`XDrive + Mux.Cool`、`FinalMask` TLS/REALITY `Fragment` + UDP `Noise` + `UDPHop`、`MASQUE`、`mldsa65Verify`）及受控回环 SOCKS5 协处理器监管器。
  - `chain/`：支持 `single`、`chain`（`1..N` 跳 + 可选固定出口）与 `hybrid_xray_mihomo` 自动双核级联编译器，以及 `guard.go` 增强后置不变量守卫与受控 `EnableUDP` 策略。
  - `engine/`：端到端双核连接/断开状态机（`omni_runtime.go`）、无入站批量真连接测速（`delay.go`）与流媒体/AI 解锁预检。
  - `sync/`：`OMNISYNC1`（`Argon2id + AES-256-GCM`）跨端同步信封、HTTPS WebDAV 推送/拉取及带 `.bak` 快照回滚的 V1–V3 -> V4 配置迁移器（`migrate.go`）。
  - `cmd/omnicore-cli/` & `cmd/omnisign/`：无命令行明文泄露的跨平台 JSON-over-stdin 桥接程序（支持 Windows/macOS/Linux `amd64`/`arm64`）与 Minisign 兼容的 Ed25519 发布清单签名校验工具。
- `desktop/`：**Tauri 2 + Rust + React 19 全能双模桌面端**
  - 双核会话控制（`omni_session.rs` + Windows `JobObject` 防孤儿进程绑定）、受控 `sing-tun` + `wintun.dll` 哈希校验与非管理员优雅降级（`omni_tun.rs`）、Merge/JS 脚本增强管线（`omni_enhance.rs`）、独立沙盒候选链路解锁预检（`omni_precheck.rs`）及跨平台凭据保护（Windows DPAPI / macOS & Linux AES-256-GCM）。
- `android/`：**Kotlin + Jetpack Compose + C-JNI 安卓手机与 Android TV 客户端**（`dev.omniproxy.android`）
  - 独立 `:core` 守护进程（`CoreDaemonService` + `DaemonClient` 跨进程状态同步）、`sing-tun` / `hev-socks5-tunnel` 真双栈切换、完整 `BrowserDialer` 控制 WebSocket 与 XHTTP `packet-up` 循环、可视化分应用选择器（`AppPickerDialog`）、纯代理模式（`OmniProxyOnlyService`）、Root TProxy、桌面微件/快捷方式/Tasker 广播自动化及 Android TV D-Pad 横屏大屏 + 局域网配对同步（`TvMainScreen` + `LanPairingServer`）。

## 桌面连接适配

- Go 编译器输出 `xrayHopCount`，桌面会话与预检只将对应的前缀节点交给 Xray，后续节点保留在 Mihomo。更新时先构建 Go CLI，再构建桌面端；旧 CLI 缺失该字段时会明确拒绝启动混合链路。
- Windows Simple 与 Pro 共用运行内核，通过已提交配置的身份判断当前归属；成功切换或断开会撤销旧会话的恢复资格，切换失败则恢复并复检原配置。
- 系统代理开关有独立的意图版本，回滚和网络恢复不会用旧连接参数覆盖操作期间的新选择。记录意图不会授予未验证链路系统代理权限。
- Pro 状态由共享 store 管理，窗口可见时每 2 秒刷新，重新聚焦时立即读取；过期轮询和命令响应不能覆盖新状态。
- 网络自愈的两次预探测及等待共用连接取消信号和 40 秒总截止时间；超时或取消会释放操作锁，不再继续重建。
- 工作台连接快照包含出口密码、出口 IP 基准、Fragment 参数及 Merge/JS；单独修改这些字段也能应用或撤销。密码和完整快照只保留在内存，不写入浏览器偏好存储。
- 环境体检保留有效 IP 来源数量；仅有一个来源时显示“尚未完成多源核验”，两份有效结果一致后才判定通过。
- 发布工作流先下载固定 Go 模块并应用 `core/patches/android-a0.json`，通过 `GOFLAGS` 将同一绝对路径补丁模块配置用于后续测试、vet 和交叉构建。

连接逻辑的历史回归结果见[连接集成记录](docs/superpowers/plans/2026-12-02-chain-session-integration.md)。各版本的验证范围见对应发布说明。

## 一键构建、验证与合规打包脚本

在 Windows PowerShell 5.1 中按需执行：

```powershell
# 1. 下载/暂存并按 SHA-256 校验全部固定版本运行时产物（Mihomo / Xray / Wintun / hev-socks5-tunnel / 规则集）
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\stage-runtime-assets.ps1

# 2. Go 统一核心层全量测试、go vet 与 omnicore-cli 构建
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\test-omnicore.ps1

# 3. 交叉编译五平台（Windows / macOS / Linux amd64 & arm64）omnicore-cli
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-cross-platform.ps1

# 4. 桌面端前端构建、架构门禁与 Rust 二进制集成测试
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\test-desktop.ps1

# 5. Android 多架构（arm64-v8a & x86_64）单元测试、Lint、AndroidTest 编译与 16KiB ELF 对齐校验
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\verify-android-matrix.ps1

# 6. 组装 Windows x64 干净便携包、执行 PE 静态导入表审计与双核回环零残留冒烟验证
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\package-desktop-portable.ps1

# 7. 生成 Ed25519 / Minisign 发布清单签名并打包 GPL-3.0 合规源码归档包
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\sign-release-manifest.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\create-compliance-bundle.ps1
```

## 文档与许可说明

- 源码复现构建说明：[docs/SOURCE.md](./docs/SOURCE.md)
- 17 项工程验收状态矩阵：[docs/ACCEPTANCE_STATUS.md](./docs/ACCEPTANCE_STATUS.md)
- 开源许可证：**GPL-3.0-only**（见 [LICENSE](./LICENSE) 与 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)）
