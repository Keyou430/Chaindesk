use super::{CmdResult, WithErrorCode as _};
use crate::core::{
    omni_enhance::apply_guarded_enhancement,
    omni_precheck::{OmniPrecheckSandboxResult, precheck_candidate_unlock_sandbox},
    omni_session::{OmniConnectSessionInput, OmniSessionStatus, cancel_connection, connect_session, disconnect_session, get_session_status},
    omnicore_bridge::{
        OmniAntiDpiConfig, OmniBridgeCredentials, OmniCompileInput, OmniCompileResult, OmniEnhanceOptions,
        OmniEnhanceResult, OmniImportResult, OmniNode, OmniNodeDelayResult, OmniRemoteImportResult, OmniSyncPayload,
        OmniUnlockResult, invoke_cli_json, invoke_cli_raw,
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
    invoke_cli_raw::<OmniImportResult>("import", raw_content.as_bytes())
        .await
        .with_error_code("OMNI_IMPORT_FAILED")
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
) -> CmdResult<OmniBridgeCredentials> {
    start_global_coprocessor(
        PathBuf::from(xray_binary_path),
        &hops,
        anti_dpi.as_ref(),
        None,
        browser_dialer_addr,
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
    connect_session(input)
        .await
        .with_error_code("OMNI_SESSION_CONNECT_FAILED")
}

#[tauri::command]
#[specta::specta]
pub async fn omni_disconnect_session() -> CmdResult<OmniSessionStatus> {
    disconnect_session()
        .await
        .with_error_code("OMNI_SESSION_DISCONNECT_FAILED")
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

#[tauri::command]
#[specta::specta]
pub async fn omni_import_remote_url(url: String, flatten_providers: bool) -> CmdResult<OmniRemoteImportResult> {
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
        Ok(res) => Ok(res),
        Err(direct_err) => {
            for proxy in candidate_local_proxies().await {
                if let Ok(res) = invoke_cli_json::<_, OmniRemoteImportResult>(
                    "import-remote",
                    &RemoteImportReq {
                        url: url.clone(),
                        flatten_providers,
                        proxy_url: Some(proxy.clone()),
                    },
                )
                .await
                {
                    clash_verge_logging::logging!(
                        info,
                        clash_verge_logging::Type::Cmd,
                        "[OmniImport] 直连拉取失败后已自动通过本地代理 {} 成功导入远程订阅",
                        proxy
                    );
                    return Ok(res);
                }
            }
            Err(direct_err).with_error_code("OMNI_REMOTE_IMPORT_FAILED")
        }
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct BatchPingReq {
    nodes: Vec<OmniNode>,
    #[serde(skip_serializing_if = "Option::is_none")]
    target_url: Option<String>,
    concurrency: i32,
    timeout_ms: i32,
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
) -> CmdResult<Vec<OmniNodeDelayResult>> {
    let resp: BatchPingResp = invoke_cli_json(
        "batch-ping",
        &BatchPingReq {
            nodes,
            target_url,
            concurrency: 8,
            timeout_ms: 5_000,
        },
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

#[cfg(test)]
mod exit_vault_tests {
    use super::{OmniSavedExitProfile, OmniSavedExitVault};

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
