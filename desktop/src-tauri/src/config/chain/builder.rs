use super::{ExitAuthentication, ExitEndpoint, FrontNode, RulePreset, failure};
use anyhow::Result;
use serde_yaml_ng::{Mapping, Value};
use std::sync::LazyLock;

pub(crate) const FRONT_GROUP: &str = "CHAIN_DESK_FRONT";
pub(crate) const EXIT_GROUP: &str = "CHAIN_DESK_EXIT";
pub(crate) const EXIT_NODE: &str = "CHAIN_DESK_FIXED_EXIT";

static PINNED_PROXY_DOMAIN_SUFFIXES: LazyLock<Vec<String>> = LazyLock::new(|| {
    serde_json::from_str(include_str!("../../../../../core/chain/pinned_domains.json"))
        .expect("embedded core/chain/pinned_domains.json must be a valid JSON string array")
});

pub fn pinned_proxy_domain_suffixes() -> &'static [String] {
    &PINNED_PROXY_DOMAIN_SUFFIXES
}

pub(crate) fn front_probe(mut chain: Mapping) -> Mapping {
    if let Some(proxies) = chain.get_mut("proxies").and_then(Value::as_sequence_mut) {
        proxies.retain(|node| node["name"].as_str() != Some(EXIT_NODE));
    }
    if let Some(groups) = chain.get_mut("proxy-groups").and_then(Value::as_sequence_mut) {
        groups.retain(|group| group["name"].as_str() == Some(FRONT_GROUP));
    }
    chain.insert(
        "rules".into(),
        Value::Sequence(vec![format!("MATCH,{FRONT_GROUP}").into()]),
    );
    if let Some(dns) = chain.get_mut("dns").and_then(Value::as_mapping_mut) {
        dns.remove("nameserver-policy");
        dns.insert(
            "nameserver".into(),
            Value::Sequence(vec![format!("https://1.1.1.1/dns-query#{FRONT_GROUP}").into()]),
        );
    }
    chain
}

pub(crate) fn blocked(mixed_port: u16) -> Mapping {
    Mapping::from_iter([
        ("mixed-port".into(), mixed_port.into()),
        ("mode".into(), "rule".into()),
        (
            "dns".into(),
            Value::Mapping(Mapping::from_iter([("enable".into(), false.into())])),
        ),
        ("proxies".into(), Value::Sequence(Vec::new())),
        ("proxy-groups".into(), Value::Sequence(Vec::new())),
        ("rules".into(), Value::Sequence(vec!["MATCH,REJECT".into()])),
        ("log-level".into(), "silent".into()),
    ])
}

pub(crate) fn build(
    front: &FrontNode,
    endpoint: &ExitEndpoint,
    authentication: &ExitAuthentication,
    preset: RulePreset,
    mixed_port: u16,
) -> Result<Mapping> {
    let endpoint = endpoint.normalized()?;
    authentication.validate()?;
    if front.rejection.is_some() || endpoint.matches(&front.server, front.port) {
        return Err(failure(
            "NO_VALID_FRONT",
            "Choose an eligible front with a different endpoint from the exit.",
        ));
    }
    if mixed_port == 0 {
        return Err(failure("PORT_BUSY", "The local proxy port is not available."));
    }
    let front_name = format!("CHAIN_DESK_NODE_{}", front.id);
    let mut node = front.options.clone();
    node.insert("name".into(), front_name.clone().into());
    node.insert("udp".into(), false.into());
    let mut exit = Mapping::from_iter([
        ("name".into(), EXIT_NODE.into()),
        ("type".into(), "socks5".into()),
        ("server".into(), endpoint.host.into()),
        ("port".into(), endpoint.port.into()),
        ("udp".into(), false.into()),
        ("dialer-proxy".into(), FRONT_GROUP.into()),
    ]);
    if !authentication.username.is_empty() {
        exit.insert("username".into(), authentication.username.clone().into());
        exit.insert("password".into(), authentication.password.clone().into());
    }
    let group = |name: &str, child: String| {
        Value::Mapping(Mapping::from_iter([
            ("name".into(), name.into()),
            ("type".into(), "select".into()),
            ("proxies".into(), Value::Sequence(vec![child.into()])),
        ]))
    };
    let mut rules = Vec::<Value>::new();
    rules.push("NETWORK,udp,REJECT".into());
    for host in [
        "www.gstatic.com",
        "cp.cloudflare.com",
        "api.ipify.org",
        "www.cloudflare.com",
    ] {
        rules.push(format!("DOMAIN,{host},{EXIT_GROUP}").into());
    }
    for domain in pinned_proxy_domain_suffixes() {
        rules.push(format!("DOMAIN-SUFFIX,{domain},{EXIT_GROUP}").into());
    }
    rules.extend(
        [
            "DOMAIN,localhost,DIRECT",
            "DOMAIN-SUFFIX,local,DIRECT",
            "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
            "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
            "IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
            "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
            "IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
        ]
        .into_iter()
        .map(Value::from),
    );
    if matches!(preset, RulePreset::ChinaDirect) {
        rules.extend(["GEOSITE,cn,DIRECT".into(), "GEOIP,CN,DIRECT,no-resolve".into()]);
    }
    rules.push(format!("MATCH,{EXIT_GROUP}").into());
    let overseas_doh = Value::Sequence(vec![
        format!("https://1.1.1.1/dns-query#{EXIT_GROUP}").into(),
        format!("https://8.8.8.8/dns-query#{EXIT_GROUP}").into(),
    ]);
    let mut dns = Mapping::from_iter([
        ("enable".into(), true.into()),
        ("enhanced-mode".into(), "redir-host".into()),
        ("ipv6".into(), false.into()),
        ("prefer-h3".into(), false.into()),
        ("respect-rules".into(), true.into()),
        ("use-hosts".into(), false.into()),
        ("use-system-hosts".into(), false.into()),
        (
            "default-nameserver".into(),
            Value::Sequence(vec!["223.5.5.5".into(), "119.29.29.29".into()]),
        ),
        (
            "proxy-server-nameserver".into(),
            Value::Sequence(vec!["223.5.5.5".into(), "119.29.29.29".into()]),
        ),
        ("nameserver".into(), overseas_doh.clone()),
    ]);
    if matches!(preset, RulePreset::ChinaDirect) {
        let direct_doh = Value::Sequence(vec![
            "https://dns.alidns.com/dns-query#DIRECT".into(),
            "https://doh.pub/dns-query#DIRECT".into(),
        ]);
        dns.insert("direct-nameserver".into(), direct_doh.clone());
        dns.insert("direct-nameserver-follow-policy".into(), false.into());
        let mut policy = Mapping::new();
        for domain in pinned_proxy_domain_suffixes() {
            policy.insert(format!("+.{domain}").into(), overseas_doh.clone());
        }
        policy.insert("geosite:cn".into(), direct_doh);
        dns.insert("nameserver-policy".into(), Value::Mapping(policy));
    }
    Ok(Mapping::from_iter([
        ("mixed-port".into(), mixed_port.into()),
        ("mode".into(), "rule".into()),
        ("ipv6".into(), false.into()),
        ("allow-lan".into(), false.into()),
        ("bind-address".into(), "127.0.0.1".into()),
        ("log-level".into(), "silent".into()),
        ("geo-auto-update".into(), false.into()),
        ("geodata-mode".into(), true.into()),
        (
            "tun".into(),
            Value::Mapping(Mapping::from_iter([("enable".into(), false.into())])),
        ),
        ("dns".into(), Value::Mapping(dns)),
        (
            "sniffer".into(),
            Value::Mapping(crate::core::omni_tun::default_sniffer_mapping()),
        ),
        (
            "proxies".into(),
            Value::Sequence(vec![Value::Mapping(node), Value::Mapping(exit)]),
        ),
        (
            "proxy-groups".into(),
            Value::Sequence(vec![
                group(FRONT_GROUP, front_name),
                group(EXIT_GROUP, EXIT_NODE.into()),
            ]),
        ),
        ("rules".into(), Value::Sequence(rules)),
    ]))
}

#[cfg(test)]
mod tests {
    use super::{EXIT_NODE, ExitAuthentication, ExitEndpoint, RulePreset, Value, build};
    use crate::config::chain::importer;

    #[cfg(windows)]
    #[test]
    fn portable_pac_never_offers_direct_as_a_proxy_failure_fallback() {
        let pac = crate::config::DEFAULT_PAC;
        assert!(pac.contains("PROXY 127.0.0.1:%mixed-port%"));
        assert!(!pac.contains("DIRECT"));
    }

    #[test]
    fn fixes_the_exit_without_direct_fallback_or_source_configuration_inheritance() -> anyhow::Result<()> {
        let imported = importer::parse("proxies: [{name: DIRECT, type: ss, server: example.com, port: 443, cipher: aes-128-gcm, password: 'a:!&*'}]\ntun: {enable: true}\nlisteners: [untrusted]\n".into(), "test".into(), None)?;
        let endpoint = ExitEndpoint {
            host: "exit.example.com".into(),
            port: 1080,
        };
        let auth = ExitAuthentication {
            username: "u:名".into(),
            password: "p\"&*".into(),
        };
        let generated = build(&imported.nodes[0], &endpoint, &auth, RulePreset::AllProxy, 7897)?;
        assert_eq!(
            generated,
            build(&imported.nodes[0], &endpoint, &auth, RulePreset::AllProxy, 7897)?
        );
        let groups = generated["proxy-groups"]
            .as_sequence()
            .ok_or_else(|| anyhow::anyhow!("missing groups"))?;
        assert_eq!(groups[1]["proxies"], Value::Sequence(vec![EXIT_NODE.into()]));
        assert!(!generated.contains_key("listeners"));
        assert_eq!(generated["tun"]["enable"], Value::Bool(false));
        assert!(
            build(
                &imported.nodes[0],
                &ExitEndpoint {
                    host: "EXAMPLE.com.".into(),
                    port: 443
                },
                &auth,
                RulePreset::AllProxy,
                7897
            )
            .is_err()
        );
        assert!(
            ExitAuthentication {
                username: "名".repeat(86),
                password: "x".into()
            }
            .validate()
            .is_err()
        );

        let all_rules = generated["rules"]
            .as_sequence()
            .ok_or_else(|| anyhow::anyhow!("missing rules"))?;
        assert_eq!(all_rules[0], Value::from("NETWORK,udp,REJECT"));
        assert_eq!(generated["dns"]["respect-rules"], Value::Bool(true));
        assert_eq!(generated["sniffer"]["enable"], Value::Bool(true));
        assert!(!generated["dns"].as_mapping().expect("dns map").contains_key("direct-nameserver"));
        assert!(!generated["dns"].as_mapping().expect("dns map").contains_key("nameserver-policy"));

        let china = build(&imported.nodes[0], &endpoint, &auth, RulePreset::ChinaDirect, 7897)?;
        let china_rules = china["rules"]
            .as_sequence()
            .ok_or_else(|| anyhow::anyhow!("missing china rules"))?;
        let pos = |rule: &str| china_rules.iter().position(|item| item.as_str() == Some(rule));
        let cn_pos = pos("GEOSITE,cn,DIRECT").ok_or_else(|| anyhow::anyhow!("missing GEOSITE,cn,DIRECT"))?;
        for pinned in [
            "DOMAIN-SUFFIX,browserleaks.com,CHAIN_DESK_EXIT",
            "DOMAIN-SUFFIX,ipleak.net,CHAIN_DESK_EXIT",
            "DOMAIN-SUFFIX,openai.com,CHAIN_DESK_EXIT",
            "DOMAIN-SUFFIX,anthropic.com,CHAIN_DESK_EXIT",
        ] {
            let p = pos(pinned).ok_or_else(|| anyhow::anyhow!("missing pinned rule {pinned}"))?;
            assert!(p < cn_pos, "{pinned} must precede GEOSITE,cn,DIRECT");
        }
        assert!(china["dns"]["nameserver-policy"].as_mapping().is_some());
        Ok(())
    }
}
