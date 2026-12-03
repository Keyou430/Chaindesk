use crate::{
    core::omnicore_bridge::{OmniEnhanceOptions, OmniEnhanceResult, invoke_cli_json},
    enhance::{apply_omni_merge, run_omni_script},
};
use anyhow::{Context as _, Result, bail};
use serde::{Deserialize, Serialize};
use serde_yaml_ng::Mapping;

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct VerifyEnhancedReq<'a> {
    original_json: &'a str,
    enhanced_json: &'a str,
    options: OmniEnhanceOptions,
}

#[derive(Deserialize)]
struct VerifyEnhancedResp {
    valid: bool,
}

pub(crate) async fn apply_guarded_enhancement(
    base_mihomo_json: &str,
    merge_yaml: Option<&str>,
    js_script: Option<&str>,
    options: OmniEnhanceOptions,
) -> Result<OmniEnhanceResult> {
    let mut mapping: Mapping =
        serde_yaml_ng::from_str(base_mihomo_json).context("ENHANCE_BASE_CONFIG_INVALID")?;

    if let Some(raw_merge) = merge_yaml.map(str::trim).filter(|s| !s.is_empty()) {
        let overlay: Mapping = serde_yaml_ng::from_str(raw_merge).context("ENHANCE_MERGE_YAML_INVALID")?;
        mapping = apply_omni_merge(&overlay, mapping);
    }

    let mut all_logs = Vec::new();
    if let Some(raw_script) = js_script.map(str::trim).filter(|s| !s.is_empty()) {
        let (next_map, logs) = run_omni_script(raw_script, mapping).await;
        if let Some((_, detail)) = logs.iter().find(|(level, _)| level == "exception") {
            bail!("ENHANCE_SCRIPT_EXCEPTION: {detail}");
        }
        mapping = next_map;
        all_logs = logs;
    }

    let enhanced_json = serde_json::to_string(&mapping).context("ENHANCE_SERIALIZE_FAILED")?;
    let verified: VerifyEnhancedResp = invoke_cli_json(
        "verify-enhanced",
        &VerifyEnhancedReq {
            original_json: base_mihomo_json,
            enhanced_json: &enhanced_json,
            options,
        },
    )
    .await?;

    if !verified.valid {
        bail!("ENHANCE_TOPOLOGY_GUARD_REJECTED");
    }

    Ok(OmniEnhanceResult {
        enhanced_json,
        logs: all_logs,
    })
}
