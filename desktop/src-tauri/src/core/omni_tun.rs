#[cfg(not(windows))]
use crate::utils::dirs;
use crate::utils::help;
use anyhow::{Context as _, Result};
use network_interface::NetworkInterfaceConfig as _;
use serde::{Deserialize, Serialize};
use serde_yaml_ng::{Mapping, Value};
use std::{
    path::PathBuf,
    sync::atomic::{AtomicBool, Ordering},
};

pub const TUN_DEVICE_NAME: &str = "OmniProxyTun";

static CONTROLLED_TUN_ACTIVE: AtomicBool = AtomicBool::new(false);

pub(crate) fn is_controlled_tun_active() -> bool {
    CONTROLLED_TUN_ACTIVE.load(Ordering::Acquire)
}

pub(crate) fn set_controlled_tun_active(active: bool) {
    CONTROLLED_TUN_ACTIVE.store(active, Ordering::Release);
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct TunNetworkSnapshot {
    pub schema_version: u32,
    pub captured_at: String,
    pub device_name: String,
    pub pre_interfaces: Vec<String>,
}

#[derive(Debug, Clone)]
pub(crate) struct TunPreparation {
    pub tun_enabled: bool,
    pub fallback_to_system_proxy: bool,
    pub fallback_reason: Option<String>,
}

pub(crate) fn current_process_can_open_tun() -> bool {
    #[cfg(windows)]
    {
        crate::core::runstate::RUN_STATE.state().is_admin
    }
    #[cfg(unix)]
    {
        unsafe { libc::geteuid() == 0 }
    }
}

fn snapshot_journal_path() -> Result<PathBuf> {
    #[cfg(windows)]
    {
        Ok(crate::utils::portable::paths()?.data.join("tun-recovery-journal.json"))
    }
    #[cfg(not(windows))]
    {
        Ok(dirs::app_home_dir()?.join("tun-recovery-journal.json"))
    }
}

fn capture_interfaces() -> Vec<String> {
    let mut list: Vec<String> = network_interface::NetworkInterface::show()
        .unwrap_or_default()
        .into_iter()
        .map(|iface| iface.name)
        .collect();
    list.sort();
    list
}

#[cfg(windows)]
fn stage_verified_wintun() -> Result<()> {
    let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
    let candidates = [
        crate::utils::portable::paths()
            .ok()
            .map(|p| p.root.join("resources").join("wintun.dll")),
        crate::utils::portable::paths()
            .ok()
            .map(|p| p.root.join("core").join("wintun.dll")),
        Some(manifest_dir.join("resources").join("wintun.dll")),
    ];
    let Some(wintun_src) = candidates.into_iter().flatten().find(|p| p.is_file()) else {
        anyhow::bail!("WINTUN_DLL_NOT_FOUND");
    };
    crate::core::portable::verify_file(&wintun_src, crate::core::portable::WINTUN_SHA256)?;
    if let Ok(controller) = crate::core::portable::controller() {
        let dst = controller.directory.join("wintun.dll");
        if !dst.is_file() {
            std::fs::copy(&wintun_src, &dst).context("failed to stage verified wintun.dll")?;
        }
    }
    Ok(())
}

pub(crate) fn build_controlled_tun_mapping() -> Mapping {
    #[cfg(windows)]
    let stack = "mixed";
    #[cfg(not(windows))]
    let stack = "gvisor";

    Mapping::from_iter([
        (Value::from("enable"), Value::Bool(true)),
        (Value::from("stack"), Value::from(stack)),
        (Value::from("device"), Value::from(TUN_DEVICE_NAME)),
        (Value::from("auto-route"), Value::Bool(true)),
        (Value::from("auto-detect-interface"), Value::Bool(true)),
        (Value::from("strict-route"), Value::Bool(true)),
        (Value::from("endpoint-independent-nat"), Value::Bool(true)),
        (Value::from("mtu"), Value::from(1500)),
        (
            Value::from("dns-hijack"),
            Value::Sequence(vec![Value::from("any:53")]),
        ),
        (
            Value::from("inet4-address"),
            Value::Sequence(vec![Value::from("198.19.0.1/30")]),
        ),
    ])
}

/// Prepares controlled `sing-tun` mode when elevated and `wintun.dll` is hash-verified;
/// otherwise gracefully falls back to System Proxy mode without failing the connection.
pub(crate) fn prepare_tun_or_fallback(config: &mut Mapping, requested_tun: bool) -> Result<TunPreparation> {
    if !requested_tun {
        set_controlled_tun_active(false);
        config.insert(
            Value::from("tun"),
            Value::Mapping(Mapping::from_iter([(Value::from("enable"), Value::Bool(false))])),
        );
        return Ok(TunPreparation {
            tun_enabled: false,
            fallback_to_system_proxy: false,
            fallback_reason: None,
        });
    }

    if !current_process_can_open_tun() {
        set_controlled_tun_active(false);
        config.insert(
            Value::from("tun"),
            Value::Mapping(Mapping::from_iter([(Value::from("enable"), Value::Bool(false))])),
        );
        return Ok(TunPreparation {
            tun_enabled: false,
            fallback_to_system_proxy: true,
            fallback_reason: Some("ELEVATION_REQUIRED_FELL_BACK_TO_SYSTEM_PROXY".to_owned()),
        });
    }

    #[cfg(windows)]
    if let Err(err) = stage_verified_wintun() {
        set_controlled_tun_active(false);
        config.insert(
            Value::from("tun"),
            Value::Mapping(Mapping::from_iter([(Value::from("enable"), Value::Bool(false))])),
        );
        return Ok(TunPreparation {
            tun_enabled: false,
            fallback_to_system_proxy: true,
            fallback_reason: Some(format!("WINTUN_UNAVAILABLE_FELL_BACK: {err}")),
        });
    }

    let snapshot = TunNetworkSnapshot {
        schema_version: 1,
        captured_at: chrono::Utc::now().to_rfc3339(),
        device_name: TUN_DEVICE_NAME.to_owned(),
        pre_interfaces: capture_interfaces(),
    };
    if let Ok(path) = snapshot_journal_path() {
        let _ = help::save_private_bytes(&path, &serde_json::to_vec(&snapshot)?);
    }

    config.insert(Value::from("tun"), Value::Mapping(build_controlled_tun_mapping()));
    set_controlled_tun_active(true);
    Ok(TunPreparation {
        tun_enabled: true,
        fallback_to_system_proxy: false,
        fallback_reason: None,
    })
}

pub(crate) fn cleanup_tun_journal() -> Result<bool> {
    set_controlled_tun_active(false);
    if let Ok(path) = snapshot_journal_path()
        && path.is_file()
    {
        let _ = std::fs::remove_file(path);
    }
    let residual = capture_interfaces().iter().any(|name| name == TUN_DEVICE_NAME);
    Ok(!residual)
}

#[cfg(test)]
mod tests {
    use super::{TUN_DEVICE_NAME, build_controlled_tun_mapping, prepare_tun_or_fallback};
    use serde_yaml_ng::{Mapping, Value};

    #[test]
    fn controlled_tun_builder_and_graceful_fallback_preserve_invariants() -> anyhow::Result<()> {
        let tun = build_controlled_tun_mapping();
        assert_eq!(tun.get(Value::from("device")), Some(&Value::from(TUN_DEVICE_NAME)));
        let expected_stack = if cfg!(windows) { "mixed" } else { "gvisor" };
        assert_eq!(tun.get(Value::from("stack")), Some(&Value::from(expected_stack)));
        assert_eq!(tun.get(Value::from("strict-route")), Some(&Value::Bool(true)));
        assert_eq!(
            tun.get(Value::from("endpoint-independent-nat")),
            Some(&Value::Bool(true))
        );

        let mut cfg = Mapping::new();
        let prep_off = prepare_tun_or_fallback(&mut cfg, false)?;
        assert!(!prep_off.tun_enabled);
        assert!(!prep_off.fallback_to_system_proxy);
        Ok(())
    }
}
