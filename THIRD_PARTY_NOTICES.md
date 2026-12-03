# Third-Party Open Source Notices

OmniProxy is distributed as a collective work under the **GNU General Public License v3.0 only (`GPL-3.0-only`)**. All incorporated, linked, or bundled open-source components use licenses compatible with GPL-3.0 distribution:

1. **Clash Verge Rev** (`https://github.com/clash-verge-rev/clash-verge-rev`)
   - Role: Desktop Tauri 2 + React 19 UI shell, profile management, and service IPC foundations.
   - License: **GPL-3.0-only**.
2. **Mihomo / Clash.Meta** (`https://github.com/MetaCubeX/mihomo`, pinned `v1.19.33`)
   - Role: Rule-based routing engine, `dialer-proxy` relay chaining, `sing-tun` stack, and long-tail protocol outbound adapters.
   - License: **GPL-3.0**.
3. **v2rayNG** (`https://github.com/2dust/v2rayNG`) & **AndroidLibXrayLite** (`https://github.com/2dust/AndroidLibXrayLite`)
   - Role: Reference designs adapted for Xray anti-DPI outbound synthesis, Android `VpnService` / Quick Settings Tile / Per-App UID routing, and `hev-socks5-tunnel` integration.
   - License: **GPL-3.0**.
4. **Xray-core** (`https://github.com/XTLS/Xray-core`, pinned `v26.11.9`)
   - Role: Anti-DPI co-processor binary (`XHTTP`, `REALITY`, `FinalMask` TLS Fragment & UDP Noise, `XUDP`, `BrowserDialer`).
   - License: **MPL-2.0** (compatible with GPL-3.0 under MPL-2.0 Section 3.3).
5. **hev-socks5-tunnel** (`https://github.com/heiher/hev-socks5-tunnel`, pinned `v2.20.0`)
   - Role: High-throughput native C LWIP TUN-to-SOCKS5 stack on Android (`libhev-socks5-tunnel.so`, 16 KiB page aligned).
   - License: **MIT / BSD-style permissive** (GPL-3.0 compatible).
6. **Wintun** (`https://www.wintun.net/`, bundled `wintun.dll` from official WireGuard/Xray Windows distribution)
   - Role: Layer-3 TUN virtual network adapter driver for Windows elevated `sing-tun` mode.
   - License: **GPL-2.0** (pre-signed driver binary distributed unmodified alongside OmniProxy).
7. **MetaCubeX Rule Datasets (`geoip.dat`, `geosite.dat`)** (`https://github.com/MetaCubeX/meta-rules-dat`)
   - Role: Offline GeoIP and GeoSite routing datasets verified by SHA-256 checksum.
   - License: **GPL-3.0 / CC-BY-SA-4.0**.

Complete corresponding source code build instructions and pinned toolchain checksums are documented in `docs/SOURCE.md`, `toolchain.json`, and `runtime-assets.json`.
