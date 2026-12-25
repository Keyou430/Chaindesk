#[cfg(not(windows))]
use crate::config::Config;
use crate::{
    config::MixedPort,
    core::chain_probe,
    utils::init,
};
use anyhow::Result;
use network_interface::NetworkInterfaceConfig as _;
use serde::{Deserialize, Serialize};
use serde_yaml_ng::{Mapping, Value};
use std::{
    net::SocketAddr,
    time::{Duration, Instant},
};

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniAuditCheck {
    pub id: String,
    pub title: String,
    pub status: String, // "pass" | "warn" | "fail"
    pub detail: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniEnvironmentAuditReport {
    pub checked_at: String,
    pub score: u32,
    pub rating: String, // "low_risk" | "medium_risk" | "high_risk"
    #[serde(default)]
    pub proxy_ipv4: Option<String>,
    pub ipv6_exposed: bool,
    pub tun_active: bool,
    pub legacy_dns_config: bool,
    pub conflicting_proxy_processes: Vec<String>,
    pub checks: Vec<OmniAuditCheck>,
    pub summary_text: String,
}

#[derive(Debug, Clone, Default)]
pub struct AuditSnapshotInput {
    pub checked_at: String,
    pub active_config: Option<Mapping>,
    pub legacy_dns_config: bool,
    pub conflicting_proxy_processes: Vec<String>,
    pub ipv6_exposed: bool,
    pub probe_ipv4: Option<String>,
    pub probe_consistent: Option<bool>,
    pub probe_source_count: usize,
    pub anthropic_result: Option<(bool, u16, u64)>,
    pub openai_result: Option<(bool, u16, u64)>,
}

fn check_runtime_config(cfg: Option<&Mapping>) -> (bool, OmniAuditCheck) {
    let Some(cfg) = cfg else {
        return (
            false,
            OmniAuditCheck {
                id: "runtime_config".to_owned(),
                title: "内核防泄漏规则与 DNS 状态".to_owned(),
                status: "warn".to_owned(),
                detail: "当前未检测到活跃的代理运行时配置，请先连接节点后再复检。".to_owned(),
            },
        );
    };

    let dns = cfg.get("dns").and_then(Value::as_mapping);
    let respect_rules = dns
        .and_then(|d| d.get("respect-rules"))
        .and_then(Value::as_bool)
        == Some(true);
    let dns_ipv6_off = dns.and_then(|d| d.get("ipv6")).and_then(Value::as_bool) == Some(false);
    let enhanced_mode = dns
        .and_then(|d| d.get("enhanced-mode"))
        .and_then(Value::as_str)
        .unwrap_or("");
    let sniffer_on = cfg
        .get("sniffer")
        .and_then(Value::as_mapping)
        .and_then(|s| s.get("enable"))
        .and_then(Value::as_bool)
        == Some(true);
    let tun = cfg.get("tun").and_then(Value::as_mapping);
    let tun_active = tun
        .and_then(|t| t.get("enable"))
        .and_then(Value::as_bool)
        == Some(true);
    let has_hijack = |needle: &str| {
        tun.and_then(|t| t.get("dns-hijack"))
            .and_then(Value::as_sequence)
            .is_some_and(|seq| seq.iter().any(|v| v.as_str() == Some(needle)))
    };

    let mut missing = Vec::new();
    if !respect_rules {
        missing.push("dns.respect-rules=true");
    }
    if !dns_ipv6_off {
        missing.push("dns.ipv6=false");
    }
    if !sniffer_on {
        missing.push("sniffer.enable=true");
    }

    if !missing.is_empty() {
        return (
            tun_active,
            OmniAuditCheck {
                id: "runtime_config".to_owned(),
                title: "内核防泄漏规则与 DNS 状态".to_owned(),
                status: "fail".to_owned(),
                detail: format!("运行时缺少防泄漏配置：{}。", missing.join("、")),
            },
        );
    }

    if tun_active {
        if enhanced_mode != "fake-ip" || !has_hijack("any:53") || !has_hijack("tcp://any:53") {
            return (
                true,
                OmniAuditCheck {
                    id: "runtime_config".to_owned(),
                    title: "内核防泄漏规则与 DNS 状态".to_owned(),
                    status: "fail".to_owned(),
                    detail: format!(
                        "TUN 已开启但 DNS 接管不完整（enhanced-mode={}，需 fake-ip 且劫持 any:53 + tcp://any:53）。",
                        if enhanced_mode.is_empty() { "unset" } else { enhanced_mode }
                    ),
                },
            );
        }
        return (
            true,
            OmniAuditCheck {
                id: "runtime_config".to_owned(),
                title: "内核防泄漏规则与 DNS 状态".to_owned(),
                status: "pass".to_owned(),
                detail: "TUN 严格路由 + Fake-IP + respect-rules + Sniffer + TCP/UDP 53 劫持全部就绪。".to_owned(),
            },
        );
    }

    (
        false,
        OmniAuditCheck {
            id: "runtime_config".to_owned(),
            title: "内核防泄漏规则与 DNS 状态".to_owned(),
            status: "warn".to_owned(),
            detail: "系统代理模式下 respect-rules 与 Sniffer 已就绪；但未开启 TUN，非代理应用仍可能走系统 DNS。".to_owned(),
        },
    )
}

pub fn evaluate_audit_snapshot(input: AuditSnapshotInput) -> OmniEnvironmentAuditReport {
    let mut checks = Vec::with_capacity(6);
    let (tun_active, runtime_check) = check_runtime_config(input.active_config.as_ref());
    checks.push(runtime_check);

    checks.push(if input.legacy_dns_config {
        OmniAuditCheck {
            id: "dns_template".to_owned(),
            title: "本地 dns_config.yaml 模板检查".to_owned(),
            status: "fail".to_owned(),
            detail: "检测到旧版泄漏模板（存在 ipv6: true、respect-rules: false 或国内 DoH 混排），建议一键修复。".to_owned(),
        }
    } else {
        OmniAuditCheck {
            id: "dns_template".to_owned(),
            title: "本地 dns_config.yaml 模板检查".to_owned(),
            status: "pass".to_owned(),
            detail: "默认 DNS 模板无历史泄漏配置。".to_owned(),
        }
    });

    checks.push(if input.conflicting_proxy_processes.is_empty() {
        OmniAuditCheck {
            id: "conflicting_proxy".to_owned(),
            title: "系统并行代理进程排查".to_owned(),
            status: "pass".to_owned(),
            detail: "未检测到其他冲突代理客户端进程。".to_owned(),
        }
    } else {
        OmniAuditCheck {
            id: "conflicting_proxy".to_owned(),
            title: "系统并行代理进程排查".to_owned(),
            status: "warn".to_owned(),
            detail: format!(
                "检测到并行代理进程：{}，可能与 OmniProxy 争夺系统代理或本地端口。",
                input.conflicting_proxy_processes.join("、")
            ),
        }
    });

    checks.push(if input.ipv6_exposed && !tun_active {
        OmniAuditCheck {
            id: "ipv6_exposure".to_owned(),
            title: "本机 IPv6 暴露风险".to_owned(),
            status: "warn".to_owned(),
            detail: "检测到网卡持有公网 IPv6 地址且未启用 TUN 严格接管，建议开启 TUN 或关闭网卡 IPv6。".to_owned(),
        }
    } else if input.ipv6_exposed {
        OmniAuditCheck {
            id: "ipv6_exposure".to_owned(),
            title: "本机 IPv6 暴露风险".to_owned(),
            status: "pass".to_owned(),
            detail: "检测到网卡持有公网 IPv6，当前已由 TUN 严格路由与禁用 IPv6 策略接管。".to_owned(),
        }
    } else {
        OmniAuditCheck {
            id: "ipv6_exposure".to_owned(),
            title: "本机 IPv6 暴露风险".to_owned(),
            status: "pass".to_owned(),
            detail: "本机网卡未暴露公网 IPv6 地址。".to_owned(),
        }
    });

    checks.push(
        match (input.probe_source_count, input.probe_consistent, &input.probe_ipv4) {
            (2.., Some(true), Some(ip)) => OmniAuditCheck {
                id: "exit_ipv4".to_owned(),
                title: "代理出口 IPv4 一致性".to_owned(),
                status: "pass".to_owned(),
                detail: format!("ipify 与 Cloudflare 实测出口一致：{ip}"),
            },
            (2.., Some(false), observed) => OmniAuditCheck {
                id: "exit_ipv4".to_owned(),
                title: "代理出口 IPv4 一致性".to_owned(),
                status: "fail".to_owned(),
                detail: format!(
                    "多源检测出口 IPv4 不一致（观测值：{}），可能存在分流冲突。",
                    observed.as_deref().unwrap_or("未知")
                ),
            },
            (_, _, Some(ip)) => OmniAuditCheck {
                id: "exit_ipv4".to_owned(),
                title: "代理出口 IPv4 一致性".to_owned(),
                status: "warn".to_owned(),
                detail: format!(
                    "已取得出口 IPv4：{ip}，有效来源 {} 个，尚未完成多源核验。",
                    input.probe_source_count
                ),
            },
            _ => OmniAuditCheck {
                id: "exit_ipv4".to_owned(),
                title: "代理出口 IPv4 一致性".to_owned(),
                status: "warn".to_owned(),
                detail: "代理端口未连接或未响应，未取得有效出口 IPv4。".to_owned(),
            },
        },
    );

    let api_check = match (input.anthropic_result, input.openai_result) {
        (Some((true, a_code, a_ms)), Some((true, o_code, o_ms))) => OmniAuditCheck {
            id: "ai_api_connectivity".to_owned(),
            title: "Anthropic / OpenAI API 握手连通性".to_owned(),
            status: "pass".to_owned(),
            detail: format!(
                "Anthropic (HTTP {a_code}, {a_ms} ms) 与 OpenAI (HTTP {o_code}, {o_ms} ms) 均已完成 TLS 握手。"
            ),
        },
        (Some((a_ok, a_code, a_ms)), Some((o_ok, o_code, o_ms))) if a_ok || o_ok => OmniAuditCheck {
            id: "ai_api_connectivity".to_owned(),
            title: "Anthropic / OpenAI API 握手连通性".to_owned(),
            status: "warn".to_owned(),
            detail: format!(
                "部分 API 异常：Anthropic={} (HTTP {}, {}ms)，OpenAI={} (HTTP {}, {}ms)。",
                if a_ok { "正常" } else { "失败" },
                a_code,
                a_ms,
                if o_ok { "正常" } else { "失败" },
                o_code,
                o_ms
            ),
        },
        (Some(_), Some(_)) => OmniAuditCheck {
            id: "ai_api_connectivity".to_owned(),
            title: "Anthropic / OpenAI API 握手连通性".to_owned(),
            status: "fail".to_owned(),
            detail: "Anthropic 与 OpenAI API 均无法经代理端口完成 TLS 握手。".to_owned(),
        },
        _ => OmniAuditCheck {
            id: "ai_api_connectivity".to_owned(),
            title: "Anthropic / OpenAI API 握手连通性".to_owned(),
            status: "warn".to_owned(),
            detail: "本地代理端口不可达，未执行 AI API 握手实测。".to_owned(),
        },
    };
    checks.push(api_check);

    let mut score: i32 = 100;
    for item in &checks {
        match item.status.as_str() {
            "fail" => score -= 25,
            "warn" => score -= 10,
            _ => {}
        }
    }
    let score = score.clamp(0, 100) as u32;
    let rating = if score >= 85 {
        "low_risk"
    } else if score >= 60 {
        "medium_risk"
    } else {
        "high_risk"
    }
    .to_owned();

    let rating_label = match rating.as_str() {
        "low_risk" => "低风险",
        "medium_risk" => "中危",
        _ => "高危",
    };

    let mut lines = vec![
        "【网络与 AI 环境体检报告】".to_owned(),
        format!("检测时间：{}", input.checked_at),
        format!(
            "检测出口：{}",
            input.probe_ipv4.as_deref().unwrap_or("未连接 / 未观测")
        ),
        format!("综合评级：{rating_label}（{score} / 100）"),
        String::new(),
    ];
    for (idx, item) in checks.iter().enumerate() {
        let badge = match item.status.as_str() {
            "pass" => "✅ 通过",
            "warn" => "⚠️ 注意",
            _ => "❌ 不通过",
        };
        lines.push(format!("{}. {}：{}（{}）", idx + 1, item.title, badge, item.detail));
    }

    OmniEnvironmentAuditReport {
        checked_at: input.checked_at,
        score,
        rating,
        proxy_ipv4: input.probe_ipv4,
        ipv6_exposed: input.ipv6_exposed,
        tun_active,
        legacy_dns_config: input.legacy_dns_config,
        conflicting_proxy_processes: input.conflicting_proxy_processes,
        checks,
        summary_text: lines.join("\n"),
    }
}

fn has_global_ipv6_address() -> bool {
    network_interface::NetworkInterface::show()
        .unwrap_or_default()
        .into_iter()
        .flat_map(|iface| iface.addr)
        .any(|addr| match addr {
            network_interface::Addr::V6(v6) => {
                let ip = v6.ip;
                !ip.is_loopback()
                    && !ip.is_unspecified()
                    && !ip.is_multicast()
                    && !ip.is_unicast_link_local()
                    && !ip.is_unique_local()
            }
            network_interface::Addr::V4(_) => false,
        })
}

fn detect_conflicting_proxy_processes() -> Vec<String> {
    #[cfg(windows)]
    {
        use std::{os::windows::process::CommandExt as _, process::Command};

        let sys_root = std::env::var("SystemRoot").unwrap_or_else(|_| r"C:\Windows".to_owned());
        let tasklist = std::path::PathBuf::from(sys_root).join("System32").join("tasklist.exe");
        let Ok(output) = Command::new(tasklist)
            .args(["/FO", "CSV", "/NH"])
            .creation_flags(0x0800_0000)
            .output()
        else {
            return Vec::new();
        };
        let self_pid = std::process::id().to_string();
        let known = [
            "clash-verge.exe",
            "clash-verge-service.exe",
            "clash for windows.exe",
            "clash-nyanpasu.exe",
            "mihomo-party.exe",
            "v2rayn.exe",
            "nekoray.exe",
            "sing-box.exe",
        ];
        let mut found = Vec::new();
        for line in String::from_utf8_lossy(&output.stdout).lines() {
            let trimmed = line.trim();
            if !trimmed.starts_with('"') {
                continue;
            }
            let cols: Vec<&str> = trimmed.split("\",\"").collect();
            if cols.len() < 2 {
                continue;
            }
            let name = cols[0].trim_matches('"');
            let pid = cols[1].trim_matches('"');
            if pid == self_pid {
                continue;
            }
            let lower = name.to_ascii_lowercase();
            if lower != "omniproxy.exe"
                && known.iter().any(|candidate| *candidate == lower)
                && !found.iter().any(|existing: &String| existing.eq_ignore_ascii_case(name))
            {
                found.push(name.to_owned());
            }
        }
        found
    }
    #[cfg(not(windows))]
    {
        Vec::new()
    }
}

async fn probe_ai_endpoint(port: u16, url: &str) -> (bool, u16, u64) {
    let started = Instant::now();
    let Ok(proxy) = reqwest::Proxy::all(format!("http://127.0.0.1:{port}")) else {
        return (false, 0, 0);
    };
    let Ok(client) = reqwest::Client::builder()
        .no_proxy()
        .proxy(proxy)
        .connect_timeout(Duration::from_secs(4))
        .timeout(Duration::from_secs(5))
        .redirect(reqwest::redirect::Policy::none())
        .build()
    else {
        return (false, 0, 0);
    };
    match client.head(url).send().await {
        Ok(resp) => (
            true,
            resp.status().as_u16(),
            started.elapsed().as_millis().min(u128::from(u64::MAX)) as u64,
        ),
        Err(_) => (
            false,
            0,
            started.elapsed().as_millis().min(u128::from(u64::MAX)) as u64,
        ),
    }
}

fn parse_probe_port(socks_addr: Option<&str>) -> Option<u16> {
    let raw = socks_addr?.trim();
    if raw.is_empty() {
        return None;
    }
    if let Ok(addr) = raw.parse::<SocketAddr>() {
        return (addr.port() > 0).then_some(addr.port());
    }
    if let Some((_, port_str)) = raw.rsplit_once(':')
        && let Ok(port) = port_str.parse::<u16>()
        && port > 0
    {
        return Some(port);
    }
    raw.parse::<u16>().ok().filter(|&p| p > 0)
}

pub(crate) async fn run_environment_audit(socks_addr: Option<String>) -> Result<OmniEnvironmentAuditReport> {
    #[cfg(windows)]
    let active_config = crate::config::chain::store::active().map(|arc| (*arc).clone());
    #[cfg(not(windows))]
    let active_config = Config::runtime().await.latest_arc().config.clone();

    let legacy_dns_config = init::inspect_dns_config_is_legacy().await;
    let conflicting_proxy_processes = tokio::task::spawn_blocking(detect_conflicting_proxy_processes)
        .await
        .unwrap_or_default();
    let ipv6_exposed = tokio::task::spawn_blocking(has_global_ipv6_address)
        .await
        .unwrap_or(false);

    let effective_port = parse_probe_port(socks_addr.as_deref()).or(
        if active_config.is_some() && crate::core::omni_session::owns_active_runtime() {
            Some(MixedPort::effective().await)
        } else {
            None
        },
    );

    let (probe_ipv4, probe_consistent, probe_source_count, anthropic_result, openai_result) = if let Some(port) =
        effective_port
    {
        let port_reachable = tokio::task::spawn_blocking(move || {
            std::net::TcpStream::connect_timeout(
                &SocketAddr::from(([127, 0, 0, 1], port)),
                Duration::from_millis(300),
            )
            .is_ok()
        })
        .await
        .unwrap_or(false);

        if port_reachable {
            let (obs_res, ant, oai) = tokio::join!(
                chain_probe::probe(port),
                probe_ai_endpoint(port, "https://api.anthropic.com"),
                probe_ai_endpoint(port, "https://api.openai.com"),
            );
            let obs = obs_res.ok().flatten();
            (
                obs.as_ref().map(|o| o.ipv4.clone()),
                obs.as_ref().map(|o| o.consistent),
                obs.as_ref().map_or(0, |o| o.sources.len()),
                Some(ant),
                Some(oai),
            )
        } else {
            (None, None, 0, None, None)
        }
    } else {
        (None, None, 0, None, None)
    };

    Ok(evaluate_audit_snapshot(AuditSnapshotInput {
        checked_at: chrono::Local::now().format("%Y-%m-%d %H:%M:%S").to_string(),
        active_config,
        legacy_dns_config,
        conflicting_proxy_processes,
        ipv6_exposed,
        probe_ipv4,
        probe_consistent,
        probe_source_count,
        anthropic_result,
        openai_result,
    }))
}
