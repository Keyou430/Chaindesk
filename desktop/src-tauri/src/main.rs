#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]
#![cfg_attr(test, recursion_limit = "256")]

use std::process::ExitCode;

#[cfg(test)]
#[path = "core/omni_session_transaction.rs"]
mod omni_session_transaction;

#[cfg(test)]
#[path = "core/proxy_intent.rs"]
mod proxy_intent;

#[cfg(all(feature = "perf-harness", target_os = "macos"))]
#[path = "../../scripts/perf/app.rs"]
mod perf;

#[cfg(all(feature = "perf-harness", target_os = "macos"))]
fn main() -> ExitCode {
    perf::run()
}

#[cfg(not(all(feature = "perf-harness", target_os = "macos")))]
fn main() -> ExitCode {
    app_lib::run()
}

#[cfg(test)]
mod omni_e2e_tests {
    use app_lib::cmd::{
        omni_compile_plan, omni_decode_qr_image, omni_encode_qr_png, omni_export_node_uri, omni_import_universal,
        omni_preview_guarded_enhance, omni_start_xray_coprocessor, omni_stop_xray_coprocessor, omni_sync_open,
        omni_sync_seal, omni_win_flush_dns, omni_win_get_optimization_status, omni_win_list_uwp_containers,
    };

    #[tokio::test]
    async fn invalid_candidate_never_activates_a_desktop_session() -> Result<(), String> {
        use app_lib::cmd::{omni_cancel_connection, omni_connect_session, omni_get_session_status};

        for expected in [Some("invalid-ip"), None] {
            let input = serde_json::from_value(serde_json::json!({
                "compile": { "topology": "single", "hops": [], "preset": "allProxy" },
                "expectedIpv4": expected,
                "enableSystemProxy": true
            }))
            .map_err(|error| error.to_string())?;
            assert!(omni_connect_session(input).await.is_err());
            let status = omni_get_session_status().await.map_err(|error| error.to_string())?;
            assert_eq!(status.phase, "disconnected");
            assert_eq!(status.error_code.as_deref(), Some("OMNI_CONNECT_FAILED"));
            assert!(!status.tun_active);
        }
        omni_cancel_connection().await.map_err(|error| error.to_string())?;
        Ok(())
    }

    #[tokio::test]
    async fn desktop_rust_commands_roundtrip_with_go_unified_core() -> Result<(), String> {
        let uri = "vless://11111111-2222-3333-4444-555555555555@vless.example.com:443?type=ws&security=tls&sni=vless.example.com&path=%2Fws#E2E-Node";
        let imported = omni_import_universal(uri.to_owned()).await.map_err(|e| e.to_string())?;
        assert_eq!(imported.format.as_deref(), Some("uri-list"));
        assert_eq!(imported.nodes.len(), 1);
        assert!(imported.nodes[0].rejection.is_empty());

        let exported_uri = omni_export_node_uri(imported.nodes[0].clone())
            .await
            .map_err(|e| e.to_string())?;
        assert!(exported_uri.starts_with("vless://"));

        // Offline QR PNG encode + decode roundtrip
        let qr_png_b64 = omni_encode_qr_png(exported_uri.clone())
            .await
            .map_err(|e| e.to_string())?;
        let decoded_qr_uri = omni_decode_qr_image(qr_png_b64).await.map_err(|e| e.to_string())?;
        assert_eq!(decoded_qr_uri, exported_uri);

        let compiled = serde_json::from_value(serde_json::json!({
            "topology": "chain",
            "hops": imported.nodes,
            "exit": {
                "host": "exit.example.com",
                "port": 1080,
                "username": "u1",
                "password": "p1"
            },
            "preset": "allProxy",
            "antiDpi": {
                "enableFragment": true,
                "enableNoise": true,
                "enableMux": false
            }
        }))
        .map_err(|e| e.to_string())?;

        let plan = omni_compile_plan(compiled).await.map_err(|e| e.to_string())?;
        assert_eq!(plan.engine_mode, "hybrid_xray_mihomo");
        assert!(!plan.xray_config.is_empty());
        assert!(!plan.mihomo_config.is_empty());

        // Verify Single-Hop chinaDirect compiles cleanly with bundled rule version
        let china_plan = omni_compile_plan(
            serde_json::from_value(serde_json::json!({
                "topology": "single",
                "hops": [imported.nodes[0]],
                "preset": "chinaDirect",
                "enableUdp": true
            }))
            .map_err(|e| e.to_string())?,
        )
        .await
        .map_err(|e| e.to_string())?;
        assert!(china_plan.mihomo_config.contains("GEOSITE,cn,DIRECT"));

        let quic_plan = omni_compile_plan(
            serde_json::from_value(serde_json::json!({
                "topology": "single",
                "hops": [imported.nodes[0]],
                "preset": "chinaDirect",
                "enableUdp": true,
                "blockQuic": true
            }))
            .map_err(|e| e.to_string())?,
        )
        .await
        .map_err(|e| e.to_string())?;
        assert!(quic_plan.mihomo_config.contains("DST-PORT,853,REJECT"));
        assert!(quic_plan.mihomo_config.contains("AND,((NETWORK,UDP),(DST-PORT,443)),REJECT"));

        let staged_xray = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("resources")
            .join(if cfg!(windows) { "xray.exe" } else { "xray" });
        for tail_yaml in [
            "proxies: [{name: tail, type: ss, server: tail.example.com, port: 8388, cipher: aes-256-gcm, password: fixture}]",
            "proxies: [{name: tail, type: snell, server: tail.example.com, port: 9443, psk: AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=, version: 3}]",
        ] {
            let tail = omni_import_universal(tail_yaml.to_owned())
                .await
                .map_err(|error| error.to_string())?;
            let mut hops = imported.nodes.clone();
            hops.extend(tail.nodes);
            let input = serde_json::from_value(serde_json::json!({
                "topology": "chain", "hops": hops, "preset": "allProxy",
                "antiDpi": { "enableFragment": true, "enableNoise": false, "enableMux": false }
            }))
            .map_err(|error| error.to_string())?;
            let mut partition = omni_compile_plan(input).await.map_err(|error| error.to_string())?;
            assert_eq!(partition.xray_hop_count, 1);
            let prefix = partition.xray_hops(&hops).map_err(|error| error.to_string())?.to_vec();
            assert_eq!(prefix.len(), 1);
            assert_eq!(prefix[0].protocol, "vless");
            partition.xray_hop_count = 0;
            assert!(partition.xray_hops(&hops).is_err());
            partition.xray_hop_count = hops.len() + 1;
            assert!(partition.xray_hops(&hops).is_err());
            if staged_xray.is_file() {
                omni_start_xray_coprocessor(staged_xray.to_string_lossy().into_owned(), prefix, None, None, None)
                    .await
                    .map_err(|error| error.to_string())?;
                omni_stop_xray_coprocessor().await.map_err(|error| error.to_string())?;
            }
        }

        // Guarded Profile Enhancement: Boa JS sandbox + Topology Guard
        let safe_enhanced = omni_preview_guarded_enhance(
            plan.mihomo_config.clone(),
            None,
            Some("function main(config) { config.rules.splice(1, 0, 'DOMAIN-SUFFIX,anthropic.com,CHAIN_DESK_EXIT'); return config; }".to_owned()),
            serde_json::from_value(serde_json::json!({
                "requireFixedExit": true,
                "allowUdp": false,
                "allowSplitDirect": false
            }))
            .map_err(|e| e.to_string())?,
        )
        .await
        .map_err(|e| e.to_string())?;
        assert!(safe_enhanced.enhanced_json.contains("anthropic.com"));

        let tampered_attempt = omni_preview_guarded_enhance(
            plan.mihomo_config.clone(),
            Some("allow-lan: true\n".to_owned()),
            None,
            serde_json::from_value(serde_json::json!({
                "requireFixedExit": true,
                "allowUdp": false,
                "allowSplitDirect": false
            }))
            .map_err(|e| e.to_string())?,
        )
        .await;
        assert!(tampered_attempt.is_err());

        let sync_payload = serde_json::from_value(serde_json::json!({
            "schemaVersion": 1,
            "exportedAt": "2026-11-27T00:00:00Z",
            "mode": "chain",
            "preset": "allProxy",
            "selectedHops": [imported.nodes[0].id],
            "nodes": imported.nodes,
            "exitHost": "exit.example.com",
            "exitPort": 1080,
            "exitUsername": "u1",
            "exitPassword": "p1",
            "expectedIpv4": "",
            "perAppMode": "off",
            "perAppPackages": []
        }))
        .map_err(|e| e.to_string())?;

        let bundle = omni_sync_seal(sync_payload, "desktop-e2e-passphrase".to_owned())
            .await
            .map_err(|e| e.to_string())?;
        let reopened = omni_sync_open(bundle, "desktop-e2e-passphrase".to_owned())
            .await
            .map_err(|e| e.to_string())?;
        assert_eq!(reopened.exit_host, "exit.example.com");
        assert_eq!(reopened.nodes.len(), 1);

        let xray_path = std::path::PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("resources")
            .join(if cfg!(windows) { "xray.exe" } else { "xray" });
        if xray_path.is_file() {
            let bridge = omni_start_xray_coprocessor(
                xray_path.to_string_lossy().into_owned(),
                reopened.nodes.clone(),
                serde_json::from_value(serde_json::json!({
                    "enableFragment": true,
                    "fragmentPackets": "tlshello",
                    "fragmentLength": "30-60",
                    "fragmentDelay": "5-15",
                    "enableNoise": false,
                    "enableMux": false
                }))
                .ok(),
                None,
                None,
            )
            .await
            .map_err(|e| e.to_string())?;
            assert!(bridge.port > 0);
            assert!(bridge.username.starts_with("omni_"));
            omni_stop_xray_coprocessor().await.map_err(|e| e.to_string())?;
        }

        let win_status = omni_win_get_optimization_status().await.map_err(|e| e.to_string())?;
        assert!(win_status.persistent_worker_pid.is_some());
        if cfg!(windows) {
            assert!(win_status.tun_stack_mode.contains("mixed"));
            let flushed = omni_win_flush_dns().await.map_err(|e| e.to_string())?;
            assert!(flushed);
            let _uwp = omni_win_list_uwp_containers().await.map_err(|e| e.to_string())?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod anti_leak_and_audit_tests {
    #[test]
    fn controlled_tun_and_fake_ip_invariants_hold() -> anyhow::Result<()> {
        app_lib::selftest::verify_controlled_tun_and_dns()
    }

    #[test]
    fn simple_chain_builder_pins_shared_anti_leak_and_ai_domains() -> anyhow::Result<()> {
        app_lib::selftest::verify_simple_chain_builder_anti_leak()
    }

    #[test]
    fn legacy_dns_config_detector_flags_leaks_and_passes_hardened_default() -> anyhow::Result<()> {
        app_lib::selftest::verify_legacy_dns_detection_and_default_template()
    }

    #[test]
    fn environment_audit_scoring_distinguishes_clean_and_leaking_states() -> anyhow::Result<()> {
        app_lib::selftest::verify_environment_audit_scoring()
    }

    #[test]
    fn auto_heal_cooldown_and_base_config_ipv6_disabled() -> anyhow::Result<()> {
        app_lib::selftest::verify_auto_heal_cooldown_and_base_ipv6()
    }
}
