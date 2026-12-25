use super::{CmdResult, WithErrorCode as _};
use crate::core::{
    omni_audit::{OmniEnvironmentAuditReport, run_environment_audit},
    omni_enhance::apply_guarded_enhancement,
    omni_precheck::{OmniPrecheckSandboxResult, precheck_candidate_unlock_sandbox},
    omni_session::{OmniConnectSessionInput, OmniSessionStatus, cancel_connection, connect_session, disconnect_session, get_session_status},
    omnicore_bridge::{
        OmniAntiDpiConfig, OmniBridgeCredentials, OmniCompileInput, OmniCompileResult, OmniEnhanceOptions,
        OmniEnhanceResult, OmniImportResult, OmniNode, OmniNodeDelayResult, OmniRemoteImportResult,
        OmniSubscriptionMetadata, OmniSyncPayload, OmniUnlockResult, invoke_cli_json, invoke_cli_json_with_budget,
        invoke_cli_raw,
    },
    win_optimize::{
        OmniUwpContainer, OmniWindowsOptimizationStatus, flush_windows_dns_cache, get_windows_optimization_status,
        list_uwp_containers, set_uwp_loopback_exemption, set_windows_url_schemes,
    },
    xray_coprocessor::{start_global_coprocessor, stop_global_coprocessor},
};
use serde::{Deserialize, Serialize};
use std::path::PathBuf;

#[derive(Deserialize)]
struct UriEnvelope {
    uri: String,
}

#[derive(Deserialize)]
struct Base64Envelope {
    base64: String,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct UnlockProbeReq {
    socks_addr: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    username: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    password: Option<String>,
    timeout_ms: i32,
}

#[derive(Deserialize)]
struct UnlockProbeResp {
    results: Vec<OmniUnlockResult>,
}

#[derive(Serialize)]
struct SealSyncReq {
    payload: OmniSyncPayload,
    passphrase: String,
}

#[derive(Deserialize)]
struct SealSyncResp {
    bundle: String,
}

#[derive(Serialize)]
struct OpenSyncReq {
    bundle: String,
    passphrase: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniWebDavPushInput {
    pub endpoint_url: String,
    pub username: String,
    pub password: String,
    pub passphrase: String,
    pub payload: OmniSyncPayload,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniWebDavPullInput {
    pub endpoint_url: String,
    pub username: String,
    pub password: String,
    pub passphrase: String,
}

#[derive(Deserialize)]
struct OkEnvelope {
    ok: bool,
}

#[tauri::command]
#[specta::specta]
pub async fn omni_import_universal(raw_content: String) -> CmdResult<OmniImportResult> {
    let raw_len = raw_content.len();
    match invoke_cli_raw::<OmniImportResult>("import", raw_content.as_bytes()).await {
        Ok(res) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniImport] 通用订阅解析成功: format={} nodes={} bytes={}",
                res.format.as_deref().unwrap_or("-"),
                res.nodes.len(),
                raw_len
            );
            Ok(res)
        }
        Err(err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniImport] 通用订阅解析失败 (bytes={}): {:#}",
                raw_len,
                err
            );
            Err(err).with_error_code("OMNI_IMPORT_FAILED")
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn omni_export_node_uri(node: OmniNode) -> CmdResult<String> {
    let resp: UriEnvelope = invoke_cli_json("export-uri", &node)
        .await
        .with_error_code("OMNI_EXPORT_FAILED")?;
    Ok(resp.uri)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_export_subscription_base64(nodes: Vec<OmniNode>) -> CmdResult<String> {
    let resp: Base64Envelope = invoke_cli_json("export-base64", &nodes)
        .await
        .with_error_code("OMNI_EXPORT_FAILED")?;
    Ok(resp.base64)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_compile_plan(mut input: OmniCompileInput) -> CmdResult<OmniCompileResult> {
    if input.preset == "chinaDirect" && input.rule_version.is_none() {
        input.rule_version = Some(crate::core::omnicore_bridge::BUNDLED_RULE_VERSION.to_owned());
    }
    invoke_cli_json("compile-omni", &input)
        .await
        .with_error_code("OMNI_COMPILE_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_probe_unlock(
    socks_addr: String,
    username: Option<String>,
    password: Option<String>,
) -> CmdResult<Vec<OmniUnlockResult>> {
    let resp: UnlockProbeResp = invoke_cli_json(
        "probe-unlock",
        &UnlockProbeReq {
            socks_addr,
            username,
            password,
            timeout_ms: 12_000,
        },
    )
    .await
    .with_error_code("OMNI_UNLOCK_PROBE_FAILED")?;
    Ok(resp.results)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_sync_seal(payload: OmniSyncPayload, passphrase: String) -> CmdResult<String> {
    let resp: SealSyncResp = invoke_cli_json("sync-seal", &SealSyncReq { payload, passphrase })
        .await
        .with_error_code("OMNI_SYNC_SEAL_FAILED")?;
    Ok(resp.bundle)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_sync_open(bundle: String, passphrase: String) -> CmdResult<OmniSyncPayload> {
    invoke_cli_json("sync-open", &OpenSyncReq { bundle, passphrase })
        .await
        .with_error_code("OMNI_SYNC_OPEN_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_sync_push_webdav(input: OmniWebDavPushInput) -> CmdResult<bool> {
    let resp: OkEnvelope = invoke_cli_json("sync-push-webdav", &input)
        .await
        .with_error_code("OMNI_WEBDAV_PUSH_FAILED")?;
    Ok(resp.ok)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_sync_pull_webdav(input: OmniWebDavPullInput) -> CmdResult<OmniSyncPayload> {
    invoke_cli_json("sync-pull-webdav", &input)
        .await
        .with_error_code("OMNI_WEBDAV_PULL_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_start_xray_coprocessor(
    xray_binary_path: String,
    hops: Vec<OmniNode>,
    anti_dpi: Option<OmniAntiDpiConfig>,
    browser_dialer_addr: Option<String>,
    allow_insecure_tls: Option<bool>,
) -> CmdResult<OmniBridgeCredentials> {
    start_global_coprocessor(
        PathBuf::from(xray_binary_path),
        &hops,
        anti_dpi.as_ref(),
        None,
        browser_dialer_addr,
        allow_insecure_tls.unwrap_or(false),
    )
    .await
    .with_error_code("OMNI_XRAY_START_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_stop_xray_coprocessor() -> CmdResult<()> {
    stop_global_coprocessor()
        .await
        .with_error_code("OMNI_XRAY_STOP_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_connect_session(input: OmniConnectSessionInput) -> CmdResult<OmniSessionStatus> {
    let topology = input.compile.topology.clone();
    let hop_count = input.compile.hops.len();
    let want_tun = input.enable_tun_mode;
    match connect_session(input).await {
        Ok(status) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniSession] 会话连接成功: phase={} topology={} hops={} tun={} (req={}) mode={}",
                status.phase,
                topology,
                hop_count,
                status.tun_active,
                want_tun,
                status.engine_mode.as_deref().unwrap_or("-")
            );
            Ok(status)
        }
        Err(err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniSession] 会话连接失败 (topology={} hops={} tun={}): {:#}",
                topology,
                hop_count,
                want_tun,
                err
            );
            Err(err).with_error_code("OMNI_SESSION_CONNECT_FAILED")
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn omni_disconnect_session() -> CmdResult<OmniSessionStatus> {
    match disconnect_session().await {
        Ok(status) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniSession] 会话已断开: phase={}",
                status.phase
            );
            Ok(status)
        }
        Err(err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniSession] 会话断开失败: {:#}",
                err
            );
            Err(err).with_error_code("OMNI_SESSION_DISCONNECT_FAILED")
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn omni_cancel_connection() -> CmdResult<()> {
    cancel_connection();
    Ok(())
}

#[tauri::command]
#[specta::specta]
pub async fn omni_get_session_status() -> CmdResult<OmniSessionStatus> {
    Ok(get_session_status().await)
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct RemoteImportReq {
    url: String,
    flatten_providers: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    proxy_url: Option<String>,
}

async fn candidate_local_proxies() -> Vec<String> {
    let mut candidates: Vec<String> = Vec::new();
    if let Ok(sysproxy::Sysproxy {
        enable: true,
        host,
        port,
        ..
    }) = sysproxy::Sysproxy::get_system_proxy()
    {
        let u = format!("http://{host}:{port}");
        if !candidates.contains(&u) {
            candidates.push(u);
        }
    }
    let configured = match crate::config::Config::verge().await.latest_arc().verge_mixed_port {
        Some(p) => p,
        None => crate::config::Config::clash().await.latest_arc().get_mixed_port(),
    };
    let effective = crate::config::MixedPort::effective().await;
    let desired = crate::config::MixedPort::desired().await;
    let has_own_active = crate::config::chain::store::active().is_some()
        || crate::config::Config::profiles()
            .await
            .latest_arc()
            .current
            .as_deref()
            .is_some_and(|c| !c.is_empty());
    let fallback_port = crate::config::MixedPort::session_fallback();
    let ordered_ports: Vec<u16> = if has_own_active {
        vec![effective, configured, desired, 7897, 7890, 10809, 10808]
    } else {
        vec![configured, 7897, 7890, 10809, 10808, effective, desired]
    };
    for port in ordered_ports {
        if port == 0 || (!has_own_active && Some(port) == fallback_port) {
            continue;
        }
        let reachable = std::net::TcpStream::connect_timeout(
            &std::net::SocketAddr::from(([127, 0, 0, 1], port)),
            std::time::Duration::from_millis(180),
        )
        .is_ok();
        if reachable {
            let u = format!("http://127.0.0.1:{port}");
            if !candidates.contains(&u) {
                candidates.push(u);
            }
        }
    }
    candidates
}

fn is_token_like_segment(seg: &str) -> bool {
    seg.len() >= 16
        && seg
            .bytes()
            .all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'-')
        && seg.bytes().any(|b| b.is_ascii_digit())
}

fn redact_url_for_log(raw: &str) -> String {
    let trimmed = raw.trim();
    if let Ok(mut parsed) = reqwest::Url::parse(trimmed) {
        let had_query = parsed.query().is_some();
        let had_fragment = parsed.fragment().is_some();
        if !parsed.username().is_empty() || parsed.password().is_some() {
            let _ = parsed.set_username("***");
            let _ = parsed.set_password(None);
        }
        let redacted_path = parsed
            .path()
            .split('/')
            .map(|seg| if is_token_like_segment(seg) { "***" } else { seg })
            .collect::<Vec<_>>()
            .join("/");
        parsed.set_path(&redacted_path);
        parsed.set_query(None);
        parsed.set_fragment(None);
        let mut out = parsed.to_string();
        if had_query {
            out.push_str("?***");
        }
        if had_fragment {
            out.push_str("#***");
        }
        return out;
    }
    let no_frag = trimmed.split('#').next().unwrap_or(trimmed);
    if let Some((base, _)) = no_frag.split_once('?') {
        format!("{base}?***")
    } else {
        no_frag.to_owned()
    }
}

#[tauri::command]
#[specta::specta]
pub async fn omni_import_remote_url(url: String, flatten_providers: bool) -> CmdResult<OmniRemoteImportResult> {
    let safe_url = redact_url_for_log(&url);
    match invoke_cli_json::<_, OmniRemoteImportResult>(
        "import-remote",
        &RemoteImportReq {
            url: url.clone(),
            flatten_providers,
            proxy_url: None,
        },
    )
    .await
    {
        Ok(res) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniImport] 直连导入远程订阅成功: url={} format={} nodes={} flattened={}",
                safe_url,
                res.format.as_deref().unwrap_or("-"),
                res.nodes.len(),
                res.flattened_providers
            );
            Ok(res)
        }
        Err(direct_err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniImport] 直连拉取远程订阅失败: url={} err={:#}",
                safe_url,
                direct_err
            );
            let mut retry_errors = Vec::new();
            for proxy in candidate_local_proxies().await {
                match invoke_cli_json::<_, OmniRemoteImportResult>(
                    "import-remote",
                    &RemoteImportReq {
                        url: url.clone(),
                        flatten_providers,
                        proxy_url: Some(proxy.clone()),
                    },
                )
                .await
                {
                    Ok(res) => {
                        clash_verge_logging::logging!(
                            info,
                            clash_verge_logging::Type::Cmd,
                            "[OmniImport] 直连拉取失败后已自动通过本地代理 {} 成功导入远程订阅: url={} nodes={}",
                            proxy,
                            safe_url,
                            res.nodes.len()
                        );
                        return Ok(res);
                    }
                    Err(proxy_err) => {
                        retry_errors.push(format!("{proxy} -> {proxy_err:#}"));
                    }
                }
            }
            clash_verge_logging::logging!(
                error,
                clash_verge_logging::Type::Cmd,
                "[OmniImport] 远程订阅导入最终失败: url={} direct={:#} retries=[{}]",
                safe_url,
                direct_err,
                retry_errors.join("; ")
            );
            Err(direct_err).with_error_code("OMNI_REMOTE_IMPORT_FAILED")
        }
    }
}

const BATCH_CONCURRENCY: usize = 8;
const NODE_TIMEOUT_MS: u64 = 5_000;

fn batch_ping_budget(node_count: usize) -> std::time::Duration {
    // 对齐 Go 的 ComputeBatchPingBudget。传输余量由桥接层统一追加。
    let waves = node_count.div_ceil(BATCH_CONCURRENCY) as u64;
    let millis = waves.saturating_mul(NODE_TIMEOUT_MS).saturating_add(5_000);
    std::time::Duration::from_millis(millis.clamp(25_000, 90_000))
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct BatchPingReq {
    nodes: Vec<OmniNode>,
    #[serde(skip_serializing_if = "Option::is_none")]
    target_url: Option<String>,
    concurrency: usize,
    timeout_ms: u64,
    allow_insecure_tls: bool,
}

#[derive(Deserialize)]
struct BatchPingResp {
    results: Vec<OmniNodeDelayResult>,
}

#[tauri::command]
#[specta::specta]
pub async fn omni_batch_ping(
    nodes: Vec<OmniNode>,
    target_url: Option<String>,
    allow_insecure_tls: Option<bool>,
) -> CmdResult<Vec<OmniNodeDelayResult>> {
    let budget = batch_ping_budget(nodes.len());
    let resp: BatchPingResp = invoke_cli_json_with_budget(
        "batch-ping",
        &BatchPingReq {
            nodes,
            target_url,
            concurrency: BATCH_CONCURRENCY,
            timeout_ms: NODE_TIMEOUT_MS,
            allow_insecure_tls: allow_insecure_tls.unwrap_or(false),
        },
        budget,
    )
    .await
    .with_error_code("OMNI_BATCH_PING_FAILED")?;
    Ok(resp.results)
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct QrEncodeReq {
    text: String,
    module_pixels: i32,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct QrEncodeResp {
    png_base64: String,
}

#[tauri::command]
#[specta::specta]
pub async fn omni_encode_qr_png(text: String) -> CmdResult<String> {
    let resp: QrEncodeResp = invoke_cli_json(
        "qr-encode",
        &QrEncodeReq {
            text,
            module_pixels: 6,
        },
    )
    .await
    .with_error_code("OMNI_QR_ENCODE_FAILED")?;
    Ok(resp.png_base64)
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct QrDecodeReq {
    image_base64: String,
}

#[derive(Deserialize)]
struct QrDecodeResp {
    text: String,
}

#[tauri::command]
#[specta::specta]
pub async fn omni_decode_qr_image(image_base64: String) -> CmdResult<String> {
    let resp: QrDecodeResp = invoke_cli_json("qr-decode", &QrDecodeReq { image_base64 })
        .await
        .with_error_code("OMNI_QR_DECODE_FAILED")?;
    Ok(resp.text)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_preview_guarded_enhance(
    base_mihomo_json: String,
    merge_yaml: Option<String>,
    js_script: Option<String>,
    options: OmniEnhanceOptions,
) -> CmdResult<OmniEnhanceResult> {
    apply_guarded_enhancement(
        &base_mihomo_json,
        merge_yaml.as_deref(),
        js_script.as_deref(),
        options,
    )
    .await
    .with_error_code("OMNI_ENHANCE_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_precheck_candidate_unlock(input: OmniCompileInput) -> CmdResult<OmniPrecheckSandboxResult> {
    precheck_candidate_unlock_sandbox(input)
        .await
        .with_error_code("OMNI_SANDBOX_PRECHECK_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_audit_environment(socks_addr: Option<String>) -> CmdResult<OmniEnvironmentAuditReport> {
    run_environment_audit(socks_addr)
        .await
        .with_error_code("OMNI_ENVIRONMENT_AUDIT_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_repair_legacy_dns_config() -> CmdResult<bool> {
    crate::utils::init::repair_legacy_dns_config()
        .await
        .with_error_code("OMNI_DNS_REPAIR_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_get_optimization_status() -> CmdResult<OmniWindowsOptimizationStatus> {
    Ok(get_windows_optimization_status().await)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_flush_dns() -> CmdResult<bool> {
    flush_windows_dns_cache().with_error_code("OMNI_WIN_DNS_FLUSH_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_list_uwp_containers() -> CmdResult<Vec<OmniUwpContainer>> {
    list_uwp_containers().with_error_code("OMNI_WIN_UWP_LIST_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_set_uwp_loopback(sid: String, enable: bool) -> CmdResult<()> {
    set_uwp_loopback_exemption(&sid, enable).with_error_code("OMNI_WIN_UWP_SET_FAILED")
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSignedRuleUpdateInput {
    pub manifest_url: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub signature_url: Option<String>,
    pub geoip_url: String,
    pub geosite_url: String,
    pub public_key: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub target_dir: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSignedRuleUpdateResult {
    pub updated: bool,
    pub already_up_to_date: bool,
    pub trusted_comment: String,
    pub geoip_sha256: String,
    pub geosite_sha256: String,
    pub installed_dir: String,
}

#[tauri::command]
#[specta::specta]
pub async fn omni_update_signed_rules(mut input: OmniSignedRuleUpdateInput) -> CmdResult<OmniSignedRuleUpdateResult> {
    if input.target_dir.as_deref().is_none_or(|s| s.trim().is_empty()) {
        #[cfg(windows)]
        let default_dir = crate::utils::portable::paths()
            .map(|p| p.data.join("rules-hotupdate"))
            .unwrap_or_else(|_| std::env::temp_dir().join("omniproxy-rules-hotupdate"));
        #[cfg(not(windows))]
        let default_dir = crate::utils::dirs::app_home_dir()
            .map(|p| p.join("rules-hotupdate"))
            .unwrap_or_else(|_| std::env::temp_dir().join("omniproxy-rules-hotupdate"));
        input.target_dir = Some(default_dir.to_string_lossy().into_owned());
    }

    let res: OmniSignedRuleUpdateResult = invoke_cli_json("update-rules-signed", &input)
        .await
        .with_error_code("OMNI_SIGNED_RULE_UPDATE_FAILED")?;

    #[cfg(windows)]
    if res.updated
        && let Ok(controller) = crate::core::portable::controller()
    {
        let src = PathBuf::from(&res.installed_dir);
        for name in ["geoip.dat", "geosite.dat"] {
            let from = src.join(name);
            let to = controller.directory.join(name);
            if from.is_file() {
                let _ = std::fs::copy(&from, &to);
            }
        }
    }
    Ok(res)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_take_pending_deep_links() -> CmdResult<Vec<String>> {
    Ok(crate::utils::resolve::scheme::take_pending_deep_links())
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_register_url_schemes(enable: bool) -> CmdResult<bool> {
    set_windows_url_schemes(enable).with_error_code("OMNI_WIN_SCHEME_REGISTER_FAILED")
}

const SAVED_EXITS_FILE: &str = "omni-saved-exits.bin";

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSavedExitProfile {
    pub id: String,
    pub label: String,
    pub host: String,
    pub port: u16,
    pub username: String,
    pub password: String,
    #[serde(default)]
    pub expected_ipv4: String,
    #[serde(default)]
    pub updated_at: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSavedExitVault {
    pub active_id: Option<String>,
    pub items: Vec<OmniSavedExitProfile>,
}

fn saved_exits_path() -> anyhow::Result<PathBuf> {
    Ok(crate::utils::dirs::app_home_dir()?.join(SAVED_EXITS_FILE))
}

fn read_exit_vault_sync() -> anyhow::Result<OmniSavedExitVault> {
    let path = saved_exits_path()?;
    if !path.is_file() {
        return Ok(OmniSavedExitVault::default());
    }
    let raw = crate::utils::help::read_private_bytes(&path, 4 * 1024 * 1024)?;
    let plain = crate::config::chain::protection::unprotect(&raw)?;
    let vault: OmniSavedExitVault = serde_json::from_slice(&plain)?;
    Ok(vault)
}

fn write_exit_vault_sync(vault: &OmniSavedExitVault) -> anyhow::Result<()> {
    let path = saved_exits_path()?;
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent)?;
    }
    let plain = serde_json::to_vec(vault)?;
    let protected = crate::config::chain::protection::protect(&plain)?;
    crate::utils::help::save_private_bytes(&path, &protected)?;
    Ok(())
}

#[tauri::command]
#[specta::specta]
pub async fn omni_load_saved_exits() -> CmdResult<OmniSavedExitVault> {
    let mut vault = tokio::task::spawn_blocking(read_exit_vault_sync)
        .await
        .map_err(|e| e.to_string())?
        .with_error_code("OMNI_EXIT_VAULT_READ_FAILED")?;

    // Migrate legacy strict ChainPage saved endpoint if vault is empty
    if vault.items.is_empty()
        && let Ok(snap) = crate::config::chain::store::snapshot().await
        && let Some(ref ep) = snap.settings.endpoint
    {
        let auth = snap.secrets.authentication.clone().unwrap_or_default();
        let migrated_id = format!("exit-{}-{}", ep.host, ep.port);
        vault.items.push(OmniSavedExitProfile {
            id: migrated_id.clone(),
            label: format!("{}:{}", ep.host, ep.port),
            host: ep.host.clone(),
            port: ep.port,
            username: auth.username,
            password: auth.password,
            expected_ipv4: snap.settings.expected_ipv4.clone().unwrap_or_default(),
            updated_at: chrono::Utc::now().to_rfc3339(),
        });
        vault.active_id = Some(migrated_id);
    }
    Ok(vault)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_save_exit_profile(
    mut profile: OmniSavedExitProfile,
    set_active: bool,
) -> CmdResult<OmniSavedExitVault> {
    let host = profile.host.trim().to_owned();
    if host.is_empty() {
        return Err(super::coded_error("EXIT_HOST_REQUIRED", "请填写有效的落地出口服务器地址或 IP"));
    }
    if profile.port == 0 {
        profile.port = 1080;
    }
    profile.host = host.clone();
    profile.expected_ipv4 = profile.expected_ipv4.trim().to_owned();
    if profile.label.trim().is_empty() {
        profile.label = format!("{}:{}", host, profile.port);
    } else {
        profile.label = profile.label.trim().to_owned();
    }
    if profile.id.trim().is_empty() {
        profile.id = format!("exit-{}-{}", host.to_ascii_lowercase(), profile.port);
    }
    profile.updated_at = chrono::Utc::now().to_rfc3339();

    tokio::task::spawn_blocking(move || -> anyhow::Result<OmniSavedExitVault> {
        let mut vault = read_exit_vault_sync().unwrap_or_default();
        if let Some(existing) = vault
            .items
            .iter_mut()
            .find(|it| it.id == profile.id || (it.host.eq_ignore_ascii_case(&profile.host) && it.port == profile.port))
        {
            let kept_id = existing.id.clone();
            *existing = profile.clone();
            existing.id = kept_id.clone();
            if set_active {
                vault.active_id = Some(kept_id);
            }
        } else {
            let new_id = profile.id.clone();
            vault.items.insert(0, profile);
            if set_active || vault.active_id.is_none() {
                vault.active_id = Some(new_id);
            }
        }
        write_exit_vault_sync(&vault)?;
        Ok(vault)
    })
    .await
    .map_err(|e| e.to_string())?
    .with_error_code("OMNI_EXIT_VAULT_SAVE_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_delete_saved_exit(id: String) -> CmdResult<OmniSavedExitVault> {
    tokio::task::spawn_blocking(move || -> anyhow::Result<OmniSavedExitVault> {
        let mut vault = read_exit_vault_sync().unwrap_or_default();
        vault.items.retain(|it| it.id != id);
        if vault.active_id.as_deref() == Some(id.as_str()) {
            vault.active_id = vault.items.first().map(|it| it.id.clone());
        }
        write_exit_vault_sync(&vault)?;
        Ok(vault)
    })
    .await
    .map_err(|e| e.to_string())?
    .with_error_code("OMNI_EXIT_VAULT_DELETE_FAILED")
}

const STUDIO_VAULT_FILE: &str = "omni-studio-vault.bin";

#[derive(Debug, Clone, Default, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniStudioVaultSnapshot {
    #[serde(default)]
    pub profile_name: String,
    #[serde(default)]
    pub remote_url: String,
    #[serde(default)]
    pub detected_format: Option<String>,
    #[serde(default)]
    pub sub_meta: Option<OmniSubscriptionMetadata>,
    #[serde(default)]
    pub nodes: Vec<OmniNode>,
    #[serde(default)]
    pub selected_hops: Vec<String>,
    #[serde(default)]
    pub updated_at: String,
}

fn studio_vault_path() -> anyhow::Result<PathBuf> {
    Ok(crate::utils::dirs::app_home_dir()?.join(STUDIO_VAULT_FILE))
}

fn read_studio_vault_sync() -> anyhow::Result<OmniStudioVaultSnapshot> {
    let path = studio_vault_path()?;
    if !path.is_file() {
        return Ok(OmniStudioVaultSnapshot::default());
    }
    let raw = crate::utils::help::read_private_bytes(&path, 16 * 1024 * 1024)?;
    let plain = crate::config::chain::protection::unprotect(&raw)?;
    let vault: OmniStudioVaultSnapshot = serde_json::from_slice(&plain)?;
    Ok(vault)
}

fn write_studio_vault_sync(mut snapshot: OmniStudioVaultSnapshot) -> anyhow::Result<bool> {
    let path = studio_vault_path()?;
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent)?;
    }
    snapshot.updated_at = chrono::Utc::now().to_rfc3339();
    let plain = serde_json::to_vec(&snapshot)?;
    let protected = crate::config::chain::protection::protect(&plain)?;
    crate::utils::help::save_private_bytes(&path, &protected)?;
    Ok(true)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_load_studio_vault() -> CmdResult<OmniStudioVaultSnapshot> {
    tokio::task::spawn_blocking(read_studio_vault_sync)
        .await
        .map_err(|e| e.to_string())?
        .with_error_code("OMNI_STUDIO_VAULT_READ_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_save_studio_vault(snapshot: OmniStudioVaultSnapshot) -> CmdResult<bool> {
    tokio::task::spawn_blocking(move || write_studio_vault_sync(snapshot))
        .await
        .map_err(|e| e.to_string())?
        .with_error_code("OMNI_STUDIO_VAULT_SAVE_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_get_tun_service_status() -> CmdResult<crate::core::omni_tun_service::OmniTunServiceStatus> {
    Ok(crate::core::omni_tun_service::query_status_async().await)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_install_tun_service() -> CmdResult<crate::core::omni_tun_service::OmniTunServiceStatus> {
    match crate::core::omni_tun_service::install_service().await {
        Ok(status) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniService] 安装/修复免管理员 TUN 服务完成: installed={} running={} version={}",
                status.installed,
                status.running,
                status.version.as_deref().unwrap_or("-")
            );
            Ok(status)
        }
        Err(err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniService] 安装/修复免管理员 TUN 服务失败: {:#}",
                err
            );
            Err(err).with_error_code("OMNI_TUN_SERVICE_INSTALL_FAILED")
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_uninstall_tun_service() -> CmdResult<crate::core::omni_tun_service::OmniTunServiceStatus> {
    match crate::core::omni_tun_service::uninstall_service().await {
        Ok(status) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniService] 卸载免管理员 TUN 服务完成: installed={}",
                status.installed
            );
            Ok(status)
        }
        Err(err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniService] 卸载免管理员 TUN 服务失败: {:#}",
                err
            );
            Err(err).with_error_code("OMNI_TUN_SERVICE_UNINSTALL_FAILED")
        }
    }
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_detect_proxy_conflicts() -> CmdResult<crate::core::omni_conflict::OmniProxyConflictReport> {
    Ok(crate::core::omni_conflict::detect_proxy_conflicts().await)
}

#[tauri::command]
#[specta::specta]
pub async fn omni_win_takeover_proxy_conflicts() -> CmdResult<crate::core::omni_conflict::OmniProxyTakeoverResult> {
    match crate::core::omni_conflict::takeover_proxy_conflicts().await {
        Ok(res) => {
            clash_verge_logging::logging!(
                info,
                clash_verge_logging::Type::Cmd,
                "[OmniConflict] 冲突接管执行完毕: stopped={:?} killed={} clearedProxy={} reclaimed={} remaining={}",
                res.stopped_services,
                res.killed_processes.len(),
                res.cleared_system_proxy,
                res.reclaimed_desired_port,
                res.remaining_conflicts.len()
            );
            Ok(res)
        }
        Err(err) => {
            clash_verge_logging::logging!(
                warn,
                clash_verge_logging::Type::Cmd,
                "[OmniConflict] 冲突接管失败: {:#}",
                err
            );
            Err(err).with_error_code("OMNI_CONFLICT_TAKEOVER_FAILED")
        }
    }
}

#[cfg(test)]
#[test]
fn batch_ping_budget_covers_partial_waves_and_caps_total_wait() {
    for (count, seconds) in [(0, 25), (32, 25), (33, 30), (100, 70), (200, 90)] {
        assert_eq!(batch_ping_budget(count), std::time::Duration::from_secs(seconds));
    }
}

#[cfg(test)]
mod exit_vault_tests {
    use super::{OmniSavedExitProfile, OmniSavedExitVault, redact_url_for_log};

    #[test]
    fn redact_url_for_log_masks_tokens_and_credentials() {
        assert_eq!(
            redact_url_for_log("https://liangxin.xyz/api/v1/liangxin?OwO=5d8afbd547345ef8a2acc72bbbc90a79"),
            "https://liangxin.xyz/api/v1/liangxin?***"
        );
        assert_eq!(
            redact_url_for_log("https://dasho.example.com/api/v1/pq/156fc2ef9b0b9ec69b966a5beeae471e"),
            "https://dasho.example.com/api/v1/pq/***"
        );
        assert_eq!(
            redact_url_for_log("https://user:pass@example.com/sub?token=secret#frag"),
            "https://***@example.com/sub?***#***"
        );
        assert_eq!(
            redact_url_for_log("https://example.com/clean/feed.yaml"),
            "https://example.com/clean/feed.yaml"
        );
    }

    #[test]
    fn saved_exit_vault_dpapi_seal_and_open_roundtrip() -> anyhow::Result<()> {
        let vault = OmniSavedExitVault {
            active_id: Some("exit-us-1".to_owned()),
            items: vec![OmniSavedExitProfile {
                id: "exit-us-1".to_owned(),
                label: "US Residential".to_owned(),
                host: "154.12.34.56".to_owned(),
                port: 10800,
                username: "alice".to_owned(),
                password: "secret_password".to_owned(),
                expected_ipv4: "154.12.34.56".to_owned(),
                updated_at: "2026-11-28T00:00:00Z".to_owned(),
            }],
        };
        let plain = serde_json::to_vec(&vault)?;
        let sealed = crate::config::chain::protection::protect(&plain)?;
        let opened_bytes = crate::config::chain::protection::unprotect(&sealed)?;
        let reopened: OmniSavedExitVault = serde_json::from_slice(&opened_bytes)?;
        assert_eq!(reopened.active_id.as_deref(), Some("exit-us-1"));
        assert_eq!(reopened.items.len(), 1);
        assert_eq!(reopened.items[0].password, "secret_password");
        Ok(())
    }
}
