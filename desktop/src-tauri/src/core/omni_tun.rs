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
            || crate::core::omni_tun_service::is_service_ready_cached()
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
    let candidates = [
        crate::utils::portable::paths()
            .ok()
            .map(|p| p.root.join("resources").join("wintun.dll")),
        crate::utils::portable::paths()
            .ok()
            .map(|p| p.root.join("core").join("wintun.dll")),
        #[cfg(debug_assertions)]
        Some(PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("resources").join("wintun.dll")),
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
            Value::Sequence(vec![Value::from("any:53"), Value::from("tcp://any:53")]),
        ),
    ])
}

pub(crate) fn default_sniffer_mapping() -> Mapping {
    let http = Mapping::from_iter([
        (
            Value::from("ports"),
            Value::Sequence(vec![Value::from("80"), Value::from("8080-8880")]),
        ),
        (Value::from("override-destination"), Value::Bool(true)),
    ]);
    let tls_quic = Mapping::from_iter([(
        Value::from("ports"),
        Value::Sequence(vec![Value::from("443"), Value::from("8443")]),
    )]);
    let sniff = Mapping::from_iter([
        (Value::from("HTTP"), Value::Mapping(http)),
        (Value::from("TLS"), Value::Mapping(tls_quic.clone())),
        (Value::from("QUIC"), Value::Mapping(tls_quic)),
    ]);
    Mapping::from_iter([
        (Value::from("enable"), Value::Bool(true)),
        (Value::from("force-dns-mapping"), Value::Bool(true)),
        (Value::from("parse-pure-ip"), Value::Bool(true)),
        (Value::from("override-destination"), Value::Bool(true)),
        (Value::from("sniff"), Value::Mapping(sniff)),
        (
            Value::from("skip-domain"),
            Value::Sequence(vec![Value::from("Mijia Cloud"), Value::from("+.push.apple.com")]),
        ),
    ])
}

fn push_fake_ip_exempt_domain(fake_ip_filters: &mut Vec<Value>, host: &str) {
    let trimmed = host.trim();
    if !trimmed.is_empty()
        && !trimmed.eq_ignore_ascii_case("localhost")
        && trimmed.parse::<std::net::IpAddr>().is_err()
    {
        let candidate = Value::from(trimmed);
        if !fake_ip_filters.contains(&candidate) {
            fake_ip_filters.push(candidate);
        }
    }
}

pub(crate) fn collect_compile_upstream_domains(
    compile: &crate::core::omnicore_bridge::OmniCompileInput,
) -> Vec<String> {
    let mut domains = Vec::new();
    for hop in &compile.hops {
        let s = hop.server.trim();
        if !s.is_empty() {
            domains.push(s.to_owned());
        }
        if let Ok(opts_val) = serde_json::to_value(&hop.options) {
            if let Some(ds_srv) = opts_val
                .get("xhttp-opts")
                .and_then(serde_json::Value::as_object)
                .and_then(|xhttp| xhttp.get("download-settings"))
                .and_then(serde_json::Value::as_object)
                .and_then(|ds| ds.get("server"))
                .and_then(serde_json::Value::as_str)
            {
                let ds_trimmed = ds_srv.trim();
                if !ds_trimmed.is_empty() {
                    domains.push(ds_trimmed.to_owned());
                }
            }
            if let Some(peers) = opts_val
                .get("peers")
                .and_then(serde_json::Value::as_array)
            {
                for peer in peers {
                    if let Some(p_srv) = peer
                        .as_object()
                        .and_then(|m| m.get("server"))
                        .and_then(serde_json::Value::as_str)
                    {
                        let p_trimmed = p_srv.trim();
                        if !p_trimmed.is_empty() {
                            domains.push(p_trimmed.to_owned());
                        }
                    }
                }
            }
        }
    }
    if let Some(exit) = &compile.exit {
        let e = exit.host.trim();
        if !e.is_empty() {
            domains.push(e.to_owned());
        }
    }
    domains
}

/// Applies controlled TUN configuration along with anti-leak Fake-IP DNS and sniffer defaults.
#[allow(dead_code)]
pub(crate) fn apply_controlled_tun(config: &mut Mapping) {
    apply_controlled_tun_with_hosts(config, &[]);
}

pub(crate) fn apply_controlled_tun_with_hosts(config: &mut Mapping, extra_upstream_hosts: &[String]) {
    config.insert(Value::from("tun"), Value::Mapping(build_controlled_tun_mapping()));

    let mut dns = config
        .get("dns")
        .and_then(Value::as_mapping)
        .cloned()
        .unwrap_or_default();
    dns.insert(Value::from("enable"), Value::Bool(true));
    dns.insert(Value::from("ipv6"), Value::Bool(false));
    dns.insert(Value::from("enhanced-mode"), Value::from("fake-ip"));
    dns.insert(Value::from("fake-ip-range"), Value::from("198.18.0.1/16"));
    dns.insert(Value::from("fake-ip-filter-mode"), Value::from("blacklist"));
    dns.insert(Value::from("respect-rules"), Value::Bool(true));
    let mut fake_ip_filters = vec![
        Value::from("*.lan"),
        Value::from("*.local"),
        Value::from("*.arpa"),
        Value::from("time.*.com"),
        Value::from("ntp.*.com"),
        Value::from("localhost.ptlogin2.qq.com"),
        Value::from("*.msftncsi.com"),
        Value::from("www.msftconnecttest.com"),
    ];
    if let Some(proxies) = config.get("proxies").and_then(Value::as_sequence) {
        for proxy in proxies {
            if let Some(server) = proxy
                .as_mapping()
                .and_then(|m| m.get("server"))
                .and_then(Value::as_str)
            {
                push_fake_ip_exempt_domain(&mut fake_ip_filters, server);
            }
        }
    }
    for host in extra_upstream_hosts {
        push_fake_ip_exempt_domain(&mut fake_ip_filters, host);
    }
    dns.insert(Value::from("fake-ip-filter"), Value::Sequence(fake_ip_filters));
    let has_nonempty_seq = |m: &Mapping, key: &str| {
        m.get(key)
            .and_then(Value::as_sequence)
            .is_some_and(|seq| !seq.is_empty())
    };
    if !has_nonempty_seq(&dns, "default-nameserver") {
        dns.insert(
            Value::from("default-nameserver"),
            Value::Sequence(vec![Value::from("223.5.5.5"), Value::from("119.29.29.29")]),
        );
    }
    if !has_nonempty_seq(&dns, "proxy-server-nameserver") {
        dns.insert(
            Value::from("proxy-server-nameserver"),
            Value::Sequence(vec![Value::from("223.5.5.5"), Value::from("119.29.29.29")]),
        );
    }
    if !has_nonempty_seq(&dns, "nameserver") {
        dns.insert(
            Value::from("nameserver"),
            Value::Sequence(vec![
                Value::from("https://1.1.1.1/dns-query"),
                Value::from("https://8.8.8.8/dns-query"),
            ]),
        );
    }
    config.insert(Value::from("dns"), Value::Mapping(dns));

    if !config.contains_key("sniffer") {
        config.insert(Value::from("sniffer"), Value::Mapping(default_sniffer_mapping()));
    }

    // Exempt omnicore-cli.exe and xray.exe outbound traffic from TUN capture on Windows
    // and enable strict process matching so PROCESS-NAME rules actually evaluate.
    #[cfg(windows)]
    {
        config.insert(Value::from("find-process-mode"), Value::from("strict"));
        if let Some(rules) = config.get_mut("rules").and_then(Value::as_sequence_mut) {
            for exempt in ["PROCESS-NAME,xray.exe,DIRECT", "PROCESS-NAME,omnicore-cli.exe,DIRECT"] {
                let rule = Value::from(exempt);
                if !rules.iter().any(|item| item == &rule) {
                    rules.insert(0, rule);
                }
            }
        }
    }
}

/// Prepares controlled `sing-tun` mode when elevated and `wintun.dll` is hash-verified;
/// otherwise gracefully falls back to System Proxy mode without failing the connection.
#[allow(dead_code)]
pub(crate) fn prepare_tun_or_fallback(config: &mut Mapping, requested_tun: bool) -> Result<TunPreparation> {
    prepare_tun_or_fallback_with_hosts(config, requested_tun, &[])
}

pub(crate) fn prepare_tun_or_fallback_with_hosts(
    config: &mut Mapping,
    requested_tun: bool,
    extra_upstream_hosts: &[String],
) -> Result<TunPreparation> {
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
    if crate::core::runstate::RUN_STATE.state().is_admin
        && let Err(err) = stage_verified_wintun()
    {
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

    apply_controlled_tun_with_hosts(config, extra_upstream_hosts);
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
    use super::{TUN_DEVICE_NAME, apply_controlled_tun, build_controlled_tun_mapping, prepare_tun_or_fallback};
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
        assert_eq!(
            tun.get(Value::from("dns-hijack")),
            Some(&Value::Sequence(vec![
                Value::from("any:53"),
                Value::from("tcp://any:53"),
            ]))
        );
        assert!(!tun.contains_key("inet4-address"));

        let mut cfg = Mapping::new();
        let prep_off = prepare_tun_or_fallback(&mut cfg, false)?;
        assert!(!prep_off.tun_enabled);
        assert!(!prep_off.fallback_to_system_proxy);

        apply_controlled_tun(&mut cfg);
        assert_eq!(cfg["tun"]["enable"], Value::Bool(true));
        assert_eq!(cfg["dns"]["enhanced-mode"], Value::from("fake-ip"));
        assert_eq!(cfg["dns"]["fake-ip-range"], Value::from("198.18.0.1/16"));
        assert_eq!(cfg["dns"]["respect-rules"], Value::Bool(true));
        assert_eq!(cfg["dns"]["ipv6"], Value::Bool(false));
        assert_eq!(cfg["sniffer"]["enable"], Value::Bool(true));

        #[cfg(windows)]
        {
            crate::core::omni_tun_service::set_service_ready_for_test(true);
            assert!(super::current_process_can_open_tun());
            crate::core::omni_tun_service::set_service_ready_for_test(false);
        }
        Ok(())
    }
}
