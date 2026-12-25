# OmniProxy Corresponding Source & Reproducible Build Guide (`GPL-3.0-only`)

This document fulfills the "Corresponding Source" build and installation instructions required under Section 6 of the GNU General Public License v3.0 (`GPL-3.0-only`).

## 1. Pinned Toolchains & Runtime Artifacts

The repository records tool versions and the expected SHA-256 hashes for downloaded runtime assets.

- [`toolchain.json`](../toolchain.json):
  - **Go**: `1.26.11` (`SHA256: 71ae086f0137e665f855a811cc119152b6a783e0bbc1b906e709f46d80141eb0`)
  - **Temurin OpenJDK**: `21.0.13+9` (`SHA256: a4dbaa05fca4bd89d84584e58c459bd732efebb1722af80ab13c6516832004f9`)
  - **Gradle**: `9.4.1` (`SHA256: 2ab2958f2a1e51120c326cad6f385153bb11ee93b3c216c5fccebfdfbb7ec6cb`)
  - **Android SDK / NDK / CMake**: `compileSdk 37.0`, `build-tools 36.0.0`, `NDK 28.2.13676358`, `CMake 3.31.6`
  - Use Rust `1.99` MSVC (`x86_64-pc-windows-msvc`) and Node `v26.13.0`. Install the pnpm version specified by `packageManager` in [desktop/package.json](../desktop/package.json).
- [`runtime-assets.json`](../runtime-assets.json):
  - **Mihomo**: `v1.19.33` (`mihomo.exe` `SHA256: 0b4c7353057a78de8a09db445351aadec7d72a4f48adc7d99691f3c5ff74d3da`)
  - **Xray-core**: `v26.11.9` (`xray.exe` `SHA256: 1ca7a2cf61ba2c5d20b21a80d405b57933939751081cb289f07bd8ddf7cc3185`, Android `arm64-v8a` `libxray_exec.so` `SHA256: dbfe83c136ebb58635f5ad4e21d1df077473aa6fc4bfa1b7ee193516d0af8255`)
  - **Wintun**: `wintun.dll` (`SHA256: e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce`)
  - **hev-socks5-tunnel**: `v2.20.0` (`hev-socks5-tunnel.aar` `SHA256: ae8a2e96b80b4eccccd037805a4bb4a278090c89dbcae8bc6fcb7634e9a255b9`)

## 2. Rebuilding From Source

### First build on Windows

Run the commands from the repository root. Install Go, Node, pnpm, Rust and the Visual Studio C++ x64 tools first. The scripts can find installed tools on `PATH`. For a portable Chaindesk installation, set `OMNIPROXY_TOOLCHAIN_ROOT` to the parent of `chaindesk/toolchains` and `chaindesk-android`. The default lookup directory is `$env:USERPROFILE\.cache`.

Build caches and temporary files default to `desktop/target/omni-cache`. Set `OMNIPROXY_CACHE_ROOT` to an absolute path to relocate them. Explicit `GOROOT`, `GOMODCACHE`, `GOCACHE`, `JAVA_HOME`, `ANDROID_HOME`, `GRADLE_USER_HOME`, `CARGO_HOME`, `RUSTUP_HOME` and `CARGO_TARGET_DIR` settings take precedence. To reuse an existing offline cache, set the relevant variables before loading the environment. A fresh cache needs network access for the first build.

For a Windows-only build, use the following sequence. The pinned rules come from the immutable commit recorded in [runtime-assets.json](../runtime-assets.json). Keep the executable, service and rules from the same archive together.

```powershell
. .\scripts\env.ps1
pnpm --dir desktop install --frozen-lockfile
.\scripts\test-omnicore.ps1
.\scripts\package-desktop-portable.ps1 -RebuildWeb
```

The release workflow and local script both produce `dist/OmniProxy-windows-x64-portable.zip`, including `resources/omnicore-cli.exe` and `resources/omniproxy-service.exe`. Pass `-OutputDirectory` with an absolute path for a separate build. Use `-SkipCoreBuild` only when both executables have already been staged from the same revision.

### Step 1: Stage & Verify Pinned Runtime Assets
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\stage-runtime-assets.ps1
```

### Step 2: Build & Verify Go Unified Core (`core/`)
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\test-omnicore.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-cross-platform.ps1
```

### Step 3: Build & Package Desktop Client (`desktop/`)
Requires Visual Studio 2022/2026 C++ Build Tools (`x64`) on Windows, or standard `clang`/`pkg-config`/`webkit2gtk-4.1` on macOS/Linux:
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\test-desktop.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\package-desktop-portable.ps1
```
Output portable bundle: `dist/OmniProxy-windows-x64-portable/`.

### Step 4: Build & Verify Android Phone + Android TV Client (`android/`)
The Android verification script uses Gradle offline. With a new cache, load `scripts/env.ps1`, set the SDK and JDK paths, and first run `.\android\gradlew.bat -p .\android --no-daemon :app:testDebugUnitTest :app:lintDebug :app:assembleDebug :app:assembleDebugAndroidTest` online.
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\verify-android-matrix.ps1
```
To sign a production release APK/AAB with your own external keystore (never committed to source control), set:
- `OMNIPROXY_KEYSTORE_PATH`
- `OMNIPROXY_KEYSTORE_PASSWORD`
- `OMNIPROXY_KEY_ALIAS`
- `OMNIPROXY_KEY_PASSWORD`

and run `.\android\gradlew.bat -p .\android :app:assembleRelease`.

### Step 5: Release Manifest Signing (`omnisign` / Minisign)
```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\sign-release-manifest.ps1
```
Provide `OMNIPROXY_MINISIGN_SEC` and `OMNIPROXY_MINISIGN_PUB` in CI/release environments to sign `SHA256SUMS.txt` with your production offline Ed25519 key; when omitted locally, `sign-release-manifest.ps1` generates a local verification keypair in `$env:TEMP` (never committed into the repository) to self-test end-to-end `.minisig` generation and verification.
