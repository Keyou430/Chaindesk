use crate::{
    config::{Config, IVerge, MixedPort, chain::store},
    core::{
        CoreManager, chain_probe,
        omni_enhance::apply_guarded_enhancement,
        omni_session_transaction::{ConnectionControl, SessionOperation, owns_runtime, run_transaction},
        omni_tun::{
            TunPreparation, apply_controlled_tun_with_hosts, cleanup_tun_journal,
            collect_compile_upstream_domains, prepare_tun_or_fallback_with_hosts,
            set_controlled_tun_active,
        },
        omnicore_bridge::{OmniCompileInput, OmniCompileResult, OmniEnhanceOptions, invoke_cli_json},
        proxy_intent::{ProxyIntent, ProxyIntentTracker},
        xray_coprocessor::{
            XrayCoProcessor, active_coprocessor_bridge, replace_global_coprocessor, stop_global_coprocessor,
        },
    },
};
use anyhow::{Context as _, Result, bail};
use async_trait::async_trait;
use clash_verge_logging::{Type, logging};
use parking_lot::Mutex;
use serde::{Deserialize, Serialize};
use serde_yaml_ng::Mapping;
use std::{
    path::PathBuf,
    sync::{
        Arc, LazyLock, OnceLock,
        atomic::{AtomicU32, AtomicU64, Ordering},
    },
    time::{Duration, SystemTime, UNIX_EPOCH},
};
use tokio::time::Instant;
use tokio_util::sync::CancellationToken;

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniConnectSessionInput {
    pub compile: OmniCompileInput,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub expected_ipv4: Option<String>,
    #[serde(default)]
    pub enable_system_proxy: bool,
    #[serde(default)]
    pub skip_online_probe: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub merge_yaml: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub js_script: Option<String>,
    #[serde(default)]
    pub enable_tun_mode: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSessionStatus {
    #[serde(default)]
    pub revision: u32,
    pub phase: String,
    #[serde(default)]
    pub engine_mode: Option<String>,
    #[serde(default)]
    pub xray_bridge_port: Option<i32>,
    #[serde(default)]
    pub mixed_port: Option<u16>,
    #[serde(default)]
    pub observed_ipv4: Option<String>,
    #[serde(default)]
    pub tun_active: bool,
    #[serde(default)]
    pub tun_fallback_reason: Option<String>,
    #[serde(default)]
    pub error_code: Option<String>,
    #[serde(default)]
    pub detail: Option<String>,
}

impl Default for OmniSessionStatus {
    fn default() -> Self {
        Self {
            revision: 0,
            phase: "disconnected".to_owned(),
            engine_mode: None,
            xray_bridge_port: None,
            mixed_port: None,
            observed_ipv4: None,
            tun_active: false,
            tun_fallback_reason: None,
            error_code: None,
            detail: None,
        }
    }
}

static SESSION_STATUS: OnceLock<Mutex<OmniSessionStatus>> = OnceLock::new();
static LAST_GOOD_SESSION: Mutex<Option<WorkingSession>> = Mutex::new(None);
static LAST_OWN_NETWORK_MUTATION_MS: AtomicU64 = AtomicU64::new(0);
static LAST_HEAL_FAILURE_MS: AtomicU64 = AtomicU64::new(0);
static CONSECUTIVE_HEAL_FAILURES: AtomicU32 = AtomicU32::new(0);
static CONNECTION: LazyLock<ConnectionControl> = LazyLock::new(ConnectionControl::default);
static PROXY_INTENT: LazyLock<ProxyIntentTracker> = LazyLock::new(ProxyIntentTracker::default);
const CONNECTION_BUDGET: Duration = Duration::from_secs(40);
pub(crate) const OWN_NETWORK_MUTATION_COOLDOWN_MS: u64 = 15_000;

pub(crate) fn compute_auto_heal_backoff_ms(consecutive_failures: u32) -> u64 {
    match consecutive_failures {
        0 => 0,
        1 => 30_000,
        2 => 120_000,
        _ => 300_000,
    }
}

pub(crate) fn is_auto_heal_backoff_active(now_ms: u64, last_failure_ms: u64, consecutive_failures: u32) -> bool {
    let backoff = compute_auto_heal_backoff_ms(consecutive_failures);
    backoff > 0 && last_failure_ms > 0 && now_ms.saturating_sub(last_failure_ms) < backoff
}

fn reset_auto_heal_backoff() {
    CONSECUTIVE_HEAL_FAILURES.store(0, Ordering::Release);
    LAST_HEAL_FAILURE_MS.store(0, Ordering::Release);
}

fn record_auto_heal_failure() {
    let _ = CONSECUTIVE_HEAL_FAILURES.try_update(Ordering::AcqRel, Ordering::Acquire, |n| Some((n + 1).min(10)));
    LAST_HEAL_FAILURE_MS.store(now_epoch_ms(), Ordering::Release);
}

pub(crate) fn is_system_proxy_conflict(error: &anyhow::Error) -> bool {
    if error
        .downcast_ref::<crate::config::chain::ChainFailure>()
        .is_some_and(|failure| failure.code == "RESTORE_CONFLICT")
    {
        return true;
    }
    let message = format!("{error:#}");
    message.contains("RESTORE_CONFLICT")
        || message.contains("SYSTEM_PROXY_CONFLICT")
        || message.contains("Another application changed the system proxy")
        || message.contains("Another program")
        || message.to_ascii_lowercase().contains("conflict")
}

fn now_epoch_ms() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| u64::try_from(d.as_millis()).unwrap_or(u64::MAX))
        .unwrap_or(0)
}

pub(crate) fn record_own_network_mutation() {
    LAST_OWN_NETWORK_MUTATION_MS.store(now_epoch_ms(), Ordering::Release);
}

pub(crate) fn is_within_own_network_mutation_cooldown(now_ms: u64, last_mutation_ms: u64) -> bool {
    last_mutation_ms > 0 && now_ms.saturating_sub(last_mutation_ms) < OWN_NETWORK_MUTATION_COOLDOWN_MS
}

pub(crate) fn is_own_network_mutation_recent() -> bool {
    let last_ms = LAST_OWN_NETWORK_MUTATION_MS.load(Ordering::Acquire);
    is_within_own_network_mutation_cooldown(now_epoch_ms(), last_ms)
}

#[derive(Clone)]
struct WorkingSession {
    input: OmniConnectSessionInput,
    mapping: Arc<Mapping>,
    status: OmniSessionStatus,
}

struct Candidate {
    mapping: Arc<Mapping>,
    engine_mode: String,
    xray: Option<XrayCoProcessor>,
    bridge_port: Option<i32>,
    mixed_port: u16,
    tun: Option<TunPreparation>,
    observed_ipv4: Option<String>,
    system_proxy_enabled: bool,
    detail: Option<String>,
}

struct ConnectionOperation {
    input: OmniConnectSessionInput,
    previous: Option<PreviousRuntime>,
    proxy_intent: ProxyIntent,
    previous_status: OmniSessionStatus,
    candidate: Option<Candidate>,
    retired_xray: Option<XrayCoProcessor>,
}

struct PreviousRuntime {
    mapping: Arc<Mapping>,
    omni: Option<WorkingSession>,
    expected_ipv4: Option<String>,
    system_proxy_enabled: bool,
    tun_active: bool,
    legacy_status: crate::config::chain::session::Status,
}

fn status_slot() -> &'static Mutex<OmniSessionStatus> {
    SESSION_STATUS.get_or_init(|| Mutex::new(OmniSessionStatus::default()))
}

fn set_status(mut next: OmniSessionStatus) -> OmniSessionStatus {
    let mut current = status_slot().lock();
    next.revision = current.revision.saturating_add(1);
    *current = next.clone();
    next
}

pub(crate) fn record_proxy_intent(enabled: bool) {
    PROXY_INTENT.record(enabled);
}

pub(crate) fn proxy_intent_snapshot() -> ProxyIntent {
    PROXY_INTENT.snapshot()
}

pub(crate) fn commit_proxy_intent(baseline: ProxyIntent, enabled: bool) {
    PROXY_INTENT.commit_if_unchanged(baseline, enabled);
}

pub(crate) fn expected_ipv4_for_runtime(mapping: &Arc<Mapping>, fallback: Option<String>) -> Option<String> {
    LAST_GOOD_SESSION
        .lock()
        .as_ref()
        .filter(|saved| owns_runtime(Some(&saved.mapping), Some(mapping)))
        .map(|saved| saved.input.expected_ipv4.clone())
        .unwrap_or(fallback)
}

pub(crate) fn owns_active_runtime() -> bool {
    let saved = LAST_GOOD_SESSION.lock().as_ref().map(|session| session.mapping.clone());
    #[cfg(windows)]
    {
        owns_runtime(saved.as_ref(), store::active().as_ref())
    }
    #[cfg(not(windows))]
    {
        saved.is_some()
    }
}

pub(crate) async fn retire_replaced_session() -> Result<()> {
    if owns_active_runtime() {
        return Ok(());
    }
    let retired = LAST_GOOD_SESSION.lock().take().is_some();
    set_status(OmniSessionStatus::default());
    if retired {
        stop_global_coprocessor().await?;
    }
    Ok(())
}

#[cfg(windows)]
pub(crate) fn working_core_stopped() {
    let cleanup = crate::core::portable::clear_runtime_configuration();
    let mut status = status_slot().lock().clone();
    status.phase = if cleanup.is_ok() {
        "degraded"
    } else {
        "recovery_required"
    }
    .to_owned();
    status.error_code = Some(
        if cleanup.is_ok() {
            "OMNI_CORE_STOPPED"
        } else {
            "OMNI_RECOVERY_REQUIRED"
        }
        .to_owned(),
    );
    status.detail = cleanup
        .err()
        .map(|error| format!("Private runtime cleanup failed: {error:#}"));
    set_status(status);
}

pub(crate) fn restore_retained_session_status() {
    if owns_active_runtime() {
        let previous = LAST_GOOD_SESSION.lock().clone();
        if let Some(previous) = previous {
            crate::config::chain::session::inputs_changed();
            set_status(previous.status);
        }
    }
}

async fn previous_runtime(intent: ProxyIntent) -> Result<Option<PreviousRuntime>> {
    #[cfg(windows)]
    let active = store::active();
    #[cfg(not(windows))]
    let active = Config::runtime().await.latest_arc().config.clone().map(Arc::new);
    let Some(mapping) = active else {
        return Ok(None);
    };
    let omni = LAST_GOOD_SESSION.lock().clone().filter(|saved| {
        #[cfg(windows)]
        {
            owns_runtime(Some(&saved.mapping), Some(&mapping))
        }
        #[cfg(not(windows))]
        {
            true
        }
    });
    let expected_ipv4 = if let Some(saved) = &omni {
        saved.input.expected_ipv4.clone()
    } else {
        store::snapshot().await?.settings.expected_ipv4.clone()
    };
    Ok(Some(PreviousRuntime {
        mapping,
        tun_active: omni.as_ref().is_some_and(|saved| saved.status.tun_active),
        omni,
        expected_ipv4,
        system_proxy_enabled: intent
            .enabled
            .unwrap_or(Config::verge().await.latest_arc().enable_system_proxy.unwrap_or(false)),
        legacy_status: crate::config::chain::session::snapshot(),
    }))
}

pub(crate) async fn get_session_status() -> OmniSessionStatus {
    let mut snap = status_slot().lock().clone();
    let original_revision = snap.revision;
    let mut changed = false;
    if snap.phase == "connected" {
        if !owns_active_runtime() {
            snap = OmniSessionStatus {
                revision: original_revision,
                ..OmniSessionStatus::default()
            };
            changed = true;
        } else if matches!(
            *CoreManager::global().get_running_mode(),
            crate::core::manager::RunningMode::NotRunning
        ) {
            snap.phase = "degraded".to_owned();
            snap.error_code = Some("OMNI_CORE_STOPPED".to_owned());
            changed = true;
        } else if snap.engine_mode.as_deref() == Some("hybrid_xray_mihomo") {
            let owns_xray = LAST_GOOD_SESSION
                .lock()
                .as_ref()
                .is_some_and(|session| session.input.compile.bridge.is_none());
            if owns_xray && active_coprocessor_bridge().await.is_none() {
                snap.phase = "degraded".to_owned();
                snap.error_code = Some("OMNI_XRAY_STOPPED".to_owned());
                changed = true;
            }
        }
    }
    if changed {
        let mut current = status_slot().lock();
        if current.revision != original_revision {
            return current.clone();
        }
        snap.revision = current.revision.saturating_add(1);
        *current = snap.clone();
    }
    snap
}

pub(crate) fn locate_xray_binary() -> Result<PathBuf> {
    #[cfg(windows)]
    {
        crate::core::portable::locate_verified_xray()
    }
    #[cfg(not(windows))]
    {
        if let Ok(explicit) = std::env::var("OMNIPROXY_XRAY_PATH") {
            let candidate = PathBuf::from(explicit);
            if candidate.is_file() {
                return Ok(candidate);
            }
        }
        if let Ok(exe) = std::env::current_exe()
            && let Some(dir) = exe.parent()
        {
            for candidate in [dir.join("resources").join("xray"), dir.join("xray")] {
                if candidate.is_file() {
                    return Ok(candidate);
                }
            }
        }
        let manifest_candidate = PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("resources").join("xray");
        if manifest_candidate.is_file() {
            return Ok(manifest_candidate);
        }
        bail!("XRAY_BINARY_NOT_FOUND")
    }
}

pub(crate) async fn connect_session(input: OmniConnectSessionInput) -> Result<OmniSessionStatus> {
    let deadline = Instant::now() + CONNECTION_BUDGET;
    let attempt = CONNECTION.begin()?;
    let _operation = match attempt.acquire(&store::OPERATION, deadline).await {
        Ok(guard) => guard,
        Err(error) => {
            let mut status = status_slot().lock();
            status.error_code = Some(error.to_string());
            status.revision = status.revision.saturating_add(1);
            return Err(error);
        }
    };
    connect_session_locked(input, &attempt.token, deadline).await
}

pub(crate) fn cancel_connection() {
    CONNECTION.cancel();
}

async fn connect_session_locked(
    input: OmniConnectSessionInput,
    cancellation: &CancellationToken,
    deadline: Instant,
) -> Result<OmniSessionStatus> {
    let previous_status = if owns_active_runtime() {
        status_slot().lock().clone()
    } else {
        OmniSessionStatus::default()
    };
    let proxy_intent = PROXY_INTENT.snapshot();
    let mut operation = ConnectionOperation {
        input,
        previous: previous_runtime(proxy_intent).await?,
        proxy_intent,
        previous_status: previous_status.clone(),
        candidate: None,
        retired_xray: None,
    };
    set_status(OmniSessionStatus {
        phase: "probing".to_owned(),
        error_code: None,
        detail: None,
        ..previous_status
    });

    match run_transaction(&mut operation, cancellation, deadline).await {
        Ok(()) => {
            if let Some(previous) = operation.retired_xray.take() {
                previous.stop().await?;
            }
            if !status_slot().lock().tun_active {
                cleanup_tun_journal()?;
            }
            Ok(status_slot().lock().clone())
        }
        Err(failure) => {
            let message = failure.cause.to_string();
            let code = match message.as_str() {
                "OMNI_CONNECTION_CANCELLED" => "OMNI_CONNECTION_CANCELLED",
                "OMNI_CONNECTION_TIMEOUT" => "OMNI_CONNECTION_TIMEOUT",
                _ => "OMNI_CONNECT_FAILED",
            };
            logging!(warn, Type::Core, "双核会话连接失败 ({code}): {:#}", failure.cause);
            if let Some(recovery) = failure.recovery {
                operation.candidate.take();
                let cleanup = tokio::time::timeout(Duration::from_secs(10), teardown_internal()).await;
                *LAST_GOOD_SESSION.lock() = None;
                let cleanup_detail = match cleanup {
                    Ok(Ok(())) => String::new(),
                    Ok(Err(error)) => format!("; cleanup failed: {error:#}"),
                    Err(_) => "; cleanup timed out".to_owned(),
                };
                let detail = format!("{message}; previous session recovery failed: {recovery:#}{cleanup_detail}");
                logging!(error, Type::Core, "双核会话回滚失败: {detail}");
                set_status(OmniSessionStatus {
                    phase: "recovery_required".to_owned(),
                    error_code: Some("OMNI_RECOVERY_REQUIRED".to_owned()),
                    detail: Some(detail.clone()),
                    ..OmniSessionStatus::default()
                });
                bail!("OMNI_RECOVERY_REQUIRED: {detail}");
            }
            let mut status = status_slot().lock();
            status.revision = status.revision.saturating_add(1);
            status.error_code = Some(code.to_owned());
            status.detail = Some(if operation.previous.is_some() {
                "The previous working session was retained or restored.".to_owned()
            } else {
                "No candidate session was committed.".to_owned()
            });
            Err(failure.cause)
        }
    }
}

#[async_trait]
impl SessionOperation for ConnectionOperation {
    async fn prepare(&mut self) -> Result<()> {
        if let Some(expected) = self.input.expected_ipv4.as_mut() {
            *expected = expected.trim().to_owned();
            if !expected.is_empty() {
                expected.parse::<std::net::Ipv4Addr>().context("EXIT_ADDRESS_INVALID")?;
            }
        }
        let mut compile = self.input.compile.clone();
        compile.prefer_xray_direct = false;
        if compile.preset == "chinaDirect" && compile.rule_version.is_none() {
            compile.rule_version = Some(crate::core::omnicore_bridge::BUNDLED_RULE_VERSION.to_owned());
        }
        let mut plan: OmniCompileResult = invoke_cli_json("compile-omni", &compile).await?;
        let mut xray = None;
        let mut bridge_port = compile.bridge.as_ref().map(|bridge| bridge.port);
        if plan.engine_mode == "hybrid_xray_mihomo" && compile.bridge.is_none() {
            let process = XrayCoProcessor::start(
                locate_xray_binary()?,
                plan.xray_hops(&compile.hops)?,
                compile.anti_dpi.as_ref(),
                crate::utils::dirs::app_resources_dir().ok(),
                compile
                    .anti_dpi
                    .as_ref()
                    .and_then(|config| config.browser_dialer.clone()),
                compile.allow_insecure_tls,
            )
            .await?;
            compile.bridge = Some(process.bridge.clone());
            bridge_port = Some(process.bridge.port);
            xray = Some(process);
            plan = invoke_cli_json("compile-omni", &compile).await?;
        }
        let has_enhance = self
            .input
            .merge_yaml
            .as_deref()
            .is_some_and(|value| !value.trim().is_empty())
            || self
                .input
                .js_script
                .as_deref()
                .is_some_and(|value| !value.trim().is_empty());
        let effective = if has_enhance {
            apply_guarded_enhancement(
                &plan.mihomo_config,
                self.input.merge_yaml.as_deref(),
                self.input.js_script.as_deref(),
                OmniEnhanceOptions {
                    require_fixed_exit: compile.exit.is_some(),
                    allow_udp: compile.enable_udp,
                    allow_split_direct: compile.preset == "chinaDirect",
                    allow_insecure_tls: compile.allow_insecure_tls,
                },
            )
            .await?
            .enhanced_json
        } else {
            plan.mihomo_config
        };
        let mut mapping: Mapping = serde_yaml_ng::from_str(&effective).context("OMNI_MIHOMO_CONFIG_PARSE_FAILED")?;
        let mixed_port = MixedPort::desired().await;
        mapping.insert("mixed-port".into(), mixed_port.into());
        if !self.input.skip_online_probe {
            #[cfg(windows)]
            {
                let diagnostic = crate::core::chain_diagnostic::Diagnostic::start(mapping.clone()).await?;
                if let Err(err) = probe_working(diagnostic.port, self.input.expected_ipv4.as_deref()).await {
                    if let Some(hint) = diagnostic.diagnose_failure_hint() {
                        logging!(
                            warn,
                            Type::Core,
                            "{}",
                            serde_json::json!({"event":"CHAIN_DIAGNOSTIC_HINT", "code":hint.code, "hop":hint.hop})
                        );
                        return Err(crate::config::chain::failure(hint.code, hint.summary_zh));
                    }
                    return Err(err);
                }
            }
        }
        self.candidate = Some(Candidate {
            mapping: Arc::new(mapping),
            engine_mode: plan.engine_mode,
            xray,
            bridge_port,
            mixed_port,
            tun: None,
            observed_ipv4: None,
            system_proxy_enabled: false,
            detail: None,
        });
        Ok(())
    }

    async fn apply(&mut self) -> Result<()> {
        crate::config::chain::session::stop_monitor();
        let candidate = self.candidate.as_mut().context("OMNI_CANDIDATE_MISSING")?;
        set_status(OmniSessionStatus {
            phase: "connecting".to_owned(),
            engine_mode: Some(candidate.engine_mode.clone()),
            xray_bridge_port: candidate.bridge_port,
            ..OmniSessionStatus::default()
        });
        let extra_hosts = collect_compile_upstream_domains(&self.input.compile);
        #[cfg(windows)]
        if self.input.enable_tun_mode && !crate::core::runstate::RUN_STATE.state().is_admin {
            let _ = crate::core::omni_tun_service::refresh_service_ready().await;
        }
        candidate.tun = Some(
            if self.input.enable_tun_mode && self.previous.as_ref().is_some_and(|previous| previous.tun_active) {
                set_controlled_tun_active(true);
                apply_controlled_tun_with_hosts(Arc::make_mut(&mut candidate.mapping), &extra_hosts);
                TunPreparation {
                    tun_enabled: true,
                    fallback_to_system_proxy: false,
                    fallback_reason: None,
                }
            } else {
                prepare_tun_or_fallback_with_hosts(
                    Arc::make_mut(&mut candidate.mapping),
                    self.input.enable_tun_mode,
                    &extra_hosts,
                )?
            },
        );
        apply_mapping(candidate.mapping.clone()).await
    }

    async fn verify(&mut self) -> Result<()> {
        let candidate = self.candidate.as_mut().context("OMNI_CANDIDATE_MISSING")?;
        candidate.mixed_port = MixedPort::effective().await;
        candidate.observed_ipv4 = probe_working(candidate.mixed_port, self.input.expected_ipv4.as_deref()).await?;
        let tun = candidate.tun.as_ref().context("OMNI_TUN_PREPARATION_MISSING")?;
        if self.input.enable_system_proxy || tun.fallback_to_system_proxy {
            if let Err(error) = set_system_proxy_with_intent(true, self.proxy_intent).await {
                if is_system_proxy_conflict(&error) {
                    #[cfg(windows)]
                    {
                        crate::config::chain::session::permit_proxy(false);
                        let _ = crate::core::portable_proxy::keep_current();
                    }
                    logging!(
                        warn,
                        Type::Core,
                        "系统代理被其他程序占用，保留已验证链路并降级为本地端口{}模式: {error:#}",
                        if tun.tun_enabled { "/TUN " } else { "" }
                    );
                    candidate.detail = Some(if tun.tun_enabled {
                        "检测到系统代理被其他程序占用，已保留受控 TUN 隧道并可通过独立本地端口使用".to_owned()
                    } else {
                        "检测到系统代理被其他程序占用，已验证的链路可通过独立本地端口使用".to_owned()
                    });
                } else {
                    return Err(error);
                }
            }
        } else {
            set_system_proxy_with_intent(false, self.proxy_intent).await?;
        }
        candidate.system_proxy_enabled = Config::verge().await.latest_arc().enable_system_proxy.unwrap_or(false);
        Ok(())
    }

    async fn commit(&mut self) -> Result<()> {
        let keep_existing_xray = match (&self.input.compile.bridge, active_coprocessor_bridge().await) {
            (Some(requested), Some(active)) => {
                requested.host == active.host
                    && requested.port == active.port
                    && requested.username == active.username
                    && requested.password == active.password
            }
            _ => false,
        };
        let mut candidate = self.candidate.take().context("OMNI_CANDIDATE_MISSING")?;
        let tun = candidate.tun.as_ref().context("OMNI_TUN_PREPARATION_MISSING")?;
        // The previous Xray stays owned until both the working probe and proxy application succeed.
        if !keep_existing_xray {
            self.retired_xray = replace_global_coprocessor(candidate.xray.take()).await;
        }
        let status = OmniSessionStatus {
            revision: 0,
            phase: "connected".to_owned(),
            engine_mode: Some(candidate.engine_mode),
            xray_bridge_port: candidate.bridge_port,
            mixed_port: Some(candidate.mixed_port),
            observed_ipv4: candidate.observed_ipv4,
            tun_active: tun.tun_enabled,
            tun_fallback_reason: tun.fallback_reason.clone(),
            error_code: None,
            detail: candidate.detail,
        };
        *LAST_GOOD_SESSION.lock() = Some(WorkingSession {
            input: self.input.clone(),
            mapping: candidate.mapping,
            status: status.clone(),
        });
        PROXY_INTENT.commit_if_unchanged(self.proxy_intent, candidate.system_proxy_enabled);
        crate::config::chain::session::inputs_changed();
        #[cfg(windows)]
        let _ = crate::core::win_optimize::flush_windows_dns_cache();
        reset_auto_heal_backoff();
        set_status(status);
        record_own_network_mutation();
        Ok(())
    }

    async fn recover(&mut self, applied: bool) -> Result<()> {
        if applied {
            if let Some(previous) = &self.previous {
                set_controlled_tun_active(previous.tun_active);
                apply_mapping(previous.mapping.clone()).await?;
                let observed = probe_working(MixedPort::effective().await, previous.expected_ipv4.as_deref()).await?;
                if let Err(error) = set_system_proxy_with_intent(previous.system_proxy_enabled, self.proxy_intent).await {
                    if is_system_proxy_conflict(&error) {
                        #[cfg(windows)]
                        {
                            crate::config::chain::session::permit_proxy(false);
                            let _ = crate::core::portable_proxy::keep_current();
                        }
                        logging!(
                            warn,
                            Type::Core,
                            "会话回滚时检测到外部程序已接管系统代理，保留其代理设置并继续恢复本地内核: {error:#}"
                        );
                    } else {
                        return Err(error);
                    }
                }
                if !previous.tun_active {
                    cleanup_tun_journal()?;
                }
                if let Some(saved) = &previous.omni {
                    let mut restored = saved.status.clone();
                    restored.observed_ipv4 = observed;
                    set_status(restored);
                } else {
                    retire_replaced_session().await?;
                    set_status(OmniSessionStatus::default());
                    crate::config::chain::session::restore(previous.legacy_status.clone());
                    #[cfg(windows)]
                    crate::feat::chain::start_monitor();
                }
            } else {
                teardown_internal().await?;
                set_status(OmniSessionStatus::default());
            }
        } else {
            set_status(self.previous_status.clone());
        }
        self.candidate.take();
        Ok(())
    }
}

async fn probe_working(port: u16, expected: Option<&str>) -> Result<Option<String>> {
    let observation = chain_probe::probe(port).await?;
    chain_probe::verify(
        observation.as_ref(),
        expected.map(str::trim).filter(|value| !value.is_empty()),
    )?;
    Ok(observation.map(|value| value.ipv4))
}

async fn apply_mapping(mapping: Arc<Mapping>) -> Result<()> {
    let _configuration = Config::lock_config_write().await;
    #[cfg(windows)]
    let outcome = {
        record_own_network_mutation();
        store::set_active(Some(mapping.clone()));
        let res = CoreManager::global().update_config_forced().await?;
        record_own_network_mutation();
        res
    };
    #[cfg(not(windows))]
    let outcome = CoreManager::global()
        .update_runtime_config(|runtime| runtime.config = Some(mapping.as_ref().clone()))
        .await?;
    if !outcome.is_valid() {
        bail!("CORE_CONFIG_INVALID");
    }
    Ok(())
}

async fn set_system_proxy(enabled: bool) -> Result<()> {
    #[cfg(windows)]
    crate::config::chain::session::permit_proxy(enabled);
    crate::feat::patch_verge(
        &IVerge {
            enable_system_proxy: Some(enabled),
            ..IVerge::default()
        },
        false,
    )
    .await
}

pub(crate) async fn set_system_proxy_with_intent(planned: bool, baseline: ProxyIntent) -> Result<()> {
    loop {
        let (revision, enabled) = PROXY_INTENT.resolve(baseline, planned);
        set_system_proxy(enabled).await?;
        // 用户操作与配置写入交错时，按最新意图收敛后才结束。
        if PROXY_INTENT.snapshot().revision == revision {
            return Ok(());
        }
    }
}

pub(crate) async fn disconnect_session() -> Result<OmniSessionStatus> {
    cancel_connection();
    let _operation = store::OPERATION.lock().await;
    if store::active().is_some() && !owns_active_runtime() && status_slot().lock().phase != "recovery_required" {
        retire_replaced_session().await?;
        return Ok(set_status(OmniSessionStatus::default()));
    }
    *LAST_GOOD_SESSION.lock() = None;
    let previous_status = status_slot().lock().clone();
    set_status(OmniSessionStatus {
        phase: "disconnecting".to_owned(),
        ..previous_status
    });
    let result = tokio::time::timeout(Duration::from_secs(10), teardown_internal())
        .await
        .context("OMNI_DISCONNECT_TIMEOUT")
        .and_then(|result| result);
    if let Err(error) = result {
        set_status(OmniSessionStatus {
            phase: "recovery_required".to_owned(),
            error_code: Some("OMNI_RECOVERY_REQUIRED".to_owned()),
            detail: Some(format!("{error:#}")),
            ..OmniSessionStatus::default()
        });
        return Err(error);
    }
    Ok(set_status(OmniSessionStatus::default()))
}

#[cfg(windows)]
pub(crate) async fn heal_active_session_on_network_or_wake(trigger: &str) -> Result<bool> {
    if LAST_GOOD_SESSION.lock().is_none() {
        return Ok(false);
    }
    if trigger == "interface_change" && is_own_network_mutation_recent() {
        logging!(
            debug,
            Type::Core,
            "Windows 网络事件 (interface_change) 处于自建隧道冷却窗口内，跳过自愈重建"
        );
        return Ok(false);
    }
    if trigger == "interface_change"
        && is_auto_heal_backoff_active(
            now_epoch_ms(),
            LAST_HEAL_FAILURE_MS.load(Ordering::Acquire),
            CONSECUTIVE_HEAL_FAILURES.load(Ordering::Acquire),
        )
    {
        logging!(
            debug,
            Type::Core,
            "Windows 网络事件 (interface_change) 处于自愈失败退避窗口内，跳过本轮重建"
        );
        return Ok(false);
    }
    let deadline = Instant::now() + CONNECTION_BUDGET;
    let Ok(attempt) = CONNECTION.begin() else {
        return Ok(false);
    };
    let _operation = attempt.acquire(&store::OPERATION, deadline).await?;
    if !owns_active_runtime() {
        retire_replaced_session().await?;
        return Ok(false);
    }
    let previous = LAST_GOOD_SESSION.lock().clone();
    let Some(previous) = previous else {
        return Ok(false);
    };
    let _ = crate::core::win_optimize::flush_windows_dns_cache();
    let current_port = MixedPort::effective().await;
    if attempt.check_working_path(deadline, || chain_probe::https(current_port)).await? {
        reset_auto_heal_backoff();
        logging!(
            info,
            Type::Core,
            "Windows 网络事件 ({trigger})：当前链式隧道仍健康，仅刷新系统 DNS，跳过重建"
        );
        return Ok(false);
    }
    let mut status = status_slot().lock().clone();
    status.phase = "degraded".to_owned();
    set_status(status);
    let mut input = previous.input;
    input.enable_system_proxy = PROXY_INTENT
        .snapshot()
        .enabled
        .unwrap_or(Config::verge().await.latest_arc().enable_system_proxy.unwrap_or(false));
    input.enable_tun_mode = previous.status.tun_active;
    input.skip_online_probe = false;
    match connect_session_locked(input, &attempt.token, deadline).await {
        Ok(_) => {
            reset_auto_heal_backoff();
            crate::core::win_optimize::record_auto_heal_event(trigger);
            Ok(true)
        }
        Err(err) => {
            record_auto_heal_failure();
            Err(err)
        }
    }
}

async fn teardown_internal() -> Result<()> {
    record_own_network_mutation();
    let proxy = match set_system_proxy(false).await {
        Ok(()) => Ok(()),
        Err(error) if is_system_proxy_conflict(&error) => {
            #[cfg(windows)]
            {
                crate::config::chain::session::permit_proxy(false);
                let _ = crate::core::portable_proxy::keep_current();
            }
            logging!(
                warn,
                Type::Core,
                "会话断开时检测到外部程序已修改系统代理，保留外部代理设置并清理本地冲突账本: {error:#}"
            );
            Ok(())
        }
        Err(error) => Err(error),
    };
    let core = CoreManager::global().stop_core().await;
    let xray = stop_global_coprocessor().await;
    let tun = cleanup_tun_journal();
    #[cfg(windows)]
    let runtime = {
        store::set_active(None);
        let result = crate::core::portable::clear_runtime_configuration();
        let _ = crate::core::win_optimize::flush_windows_dns_cache();
        result
    };
    record_own_network_mutation();
    let mut errors = Vec::new();
    for (stage, result) in [
        ("proxy", proxy),
        ("core", core),
        ("xray", xray),
        ("tun", tun.map(|_| ())),
    ] {
        if let Err(error) = result {
            errors.push(format!("{stage}: {error:#}"));
        }
    }
    #[cfg(windows)]
    if let Err(error) = runtime {
        errors.push(format!("runtime: {error:#}"));
    }
    if !errors.is_empty() {
        bail!("OMNI_CLEANUP_FAILED: {}", errors.join("; "));
    }
    Ok(())
}
