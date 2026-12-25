use crate::core::{
    chain_probe,
    omni_session::locate_xray_binary,
    omnicore_bridge::{OmniCompileInput, OmniCompileResult, OmniUnlockResult, invoke_cli_json},
    xray_coprocessor::XrayCoProcessor,
};
use anyhow::{Context as _, Result};
use serde::{Deserialize, Serialize};
use serde_yaml_ng::Mapping;
use std::time::Instant;

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniPrecheckSandboxResult {
    pub engine_mode: String,
    #[serde(default)]
    pub observed_ipv4: Option<String>,
    pub consistent_ipv4: bool,
    pub elapsed_ms: u32,
    pub unlock_results: Vec<OmniUnlockResult>,
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct ProbeUnlockReq<'a> {
    socks_addr: &'a str,
    timeout_ms: i32,
}

#[derive(Deserialize)]
struct ProbeUnlockResp {
    results: Vec<OmniUnlockResult>,
}

/// Spins up a completely isolated ephemeral sandbox (ephemeral Xray co-processor if required +
/// isolated Diagnostic Mihomo listener on `127.0.0.1:<ephemeral_port>`) WITHOUT modifying
/// system proxy or the active working CoreManager, probes exit IPv4 and AI/Streaming unlock status,
/// and deterministically tears down all sandbox processes before returning.
pub(crate) async fn precheck_candidate_unlock_sandbox(mut input: OmniCompileInput) -> Result<OmniPrecheckSandboxResult> {
    let started = Instant::now();
    input.prefer_xray_direct = false;
    if input.preset == "chinaDirect" && input.rule_version.is_none() {
        input.rule_version = Some(crate::core::omnicore_bridge::BUNDLED_RULE_VERSION.to_owned());
    }

    let mut plan: OmniCompileResult = invoke_cli_json("compile-omni", &input).await?;
    let mut ephemeral_xray: Option<XrayCoProcessor> = None;

    if plan.engine_mode == "hybrid_xray_mihomo" && input.bridge.is_none() {
        let xray_bin = locate_xray_binary()?;
        let proc = XrayCoProcessor::start(
            xray_bin,
            plan.xray_hops(&input.hops)?,
            input.anti_dpi.as_ref(),
            crate::utils::dirs::app_resources_dir().ok(),
            input.anti_dpi.as_ref().and_then(|cfg| cfg.browser_dialer.clone()),
            input.allow_insecure_tls,
        )
        .await?;
        input.bridge = Some(proc.bridge.clone());
        ephemeral_xray = Some(proc);
        plan = match invoke_cli_json("compile-omni", &input).await {
            Ok(next_plan) => next_plan,
            Err(err) => {
                if let Some(x) = ephemeral_xray.take() {
                    let _ = x.stop().await;
                }
                return Err(err);
            }
        };
    }

    let outcome: Result<OmniPrecheckSandboxResult> = async {
        let mapping: Mapping =
            serde_yaml_ng::from_str(&plan.mihomo_config).context("SANDBOX_MIHOMO_CONFIG_INVALID")?;

        #[cfg(windows)]
        {
            let diagnostic = crate::core::chain_diagnostic::Diagnostic::start(mapping).await?;
            let socks_addr = format!("127.0.0.1:{}", diagnostic.port);
            let probe_req = ProbeUnlockReq {
                socks_addr: &socks_addr,
                timeout_ms: 12_000,
            };
            let (ip_obs, unlock_resp) = tokio::join!(
                chain_probe::probe(diagnostic.port),
                invoke_cli_json::<_, ProbeUnlockResp>("probe-unlock", &probe_req),
            );
            let obs = ip_obs.ok().flatten();
            let unlocks = unlock_resp.map(|r| r.results).unwrap_or_default();
            drop(diagnostic);
            Ok(OmniPrecheckSandboxResult {
                engine_mode: plan.engine_mode,
                observed_ipv4: obs.as_ref().map(|o| o.ipv4.clone()),
                consistent_ipv4: obs.as_ref().is_some_and(|o| o.consistent),
                elapsed_ms: started.elapsed().as_millis().min(u128::from(u32::MAX)) as u32,
                unlock_results: unlocks,
            })
        }
        #[cfg(not(windows))]
        {
            let _ = mapping;
            anyhow::bail!("SANDBOX_DIAGNOSTIC_REQUIRES_BUNDLED_MIHOMO")
        }
    }
    .await;

    if let Some(x) = ephemeral_xray.take() {
        let _ = x.stop().await;
    }

    outcome
}
