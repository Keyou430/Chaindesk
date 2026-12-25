#![allow(non_snake_case)]
#![recursion_limit = "512"]

pub mod cmd;
pub mod config;
mod constants;
mod core;
mod enhance;
mod feat;
pub mod ipc;
mod process;
pub mod utils;

use crate::{
    core::handle,
    process::AsyncHandler,
    utils::{resolve, server},
};
use anyhow::Result;
use clash_verge_logging::{Type, logging};
use std::sync::{
    OnceLock,
    atomic::{AtomicUsize, Ordering},
};
use tauri::{AppHandle, Manager as _};

pub static APP_HANDLE: OnceLock<AppHandle> = OnceLock::new();

/// Application initialization helper functions
mod app_init {
    use super::{AsyncHandler, Result, Type, core, logging, server};
    #[cfg(not(windows))]
    use crate::{constants::files, utils::resolve};
    #[cfg(not(windows))]
    use tauri::Manager as _;
    #[cfg(target_os = "macos")]
    use tauri_plugin_autostart::MacosLauncher;
    #[cfg(not(windows))]
    use tauri_plugin_deep_link::DeepLinkExt as _;

    /// Initialize singleton monitoring for other instances
    pub fn init_singleton_check() -> Result<server::SingletonDisposition> {
        AsyncHandler::block_on(async move {
            logging!(debug, Type::Setup, "开始检查单例实例...");
            server::check_singleton().await
        })
    }

    /// Setup plugins for the Tauri builder
    pub fn setup_plugins(builder: tauri::Builder<tauri::Wry>) -> tauri::Builder<tauri::Wry> {
        #[allow(unused_mut)]
        let mut builder = builder
            .plugin(tauri_plugin_clash_verge_sysinfo::init())
            .plugin(tauri_plugin_notification::init())
            .plugin(tauri_plugin_clipboard_manager::init())
            .plugin(tauri_plugin_process::init())
            .plugin(tauri_plugin_global_shortcut::Builder::new().build())
            .plugin(tauri_plugin_fs::init())
            .plugin(tauri_plugin_dialog::init())
            .plugin(tauri_plugin_shell::init())
            .plugin(tauri_plugin_opener::init())
            .plugin(tauri_plugin_http::init());

        #[cfg(windows)]
        {
            if let Ok(controller) = core::portable::controller() {
                builder = builder.plugin(
                    tauri_plugin_mihomo::Builder::new()
                        .protocol(tauri_plugin_mihomo::models::Protocol::Http)
                        .external_host("127.0.0.1")
                        .external_port(controller.port())
                        .secret(&controller.secret)
                        .build(),
                );
            }
        }
        #[cfg(not(windows))]
        {
            builder = builder
                .plugin(
                    tauri_plugin_updater::Builder::new()
                        .default_version_comparator(|current, release| {
                            release.version > current
                                || core::updater::is_build_to_stable(&current.to_string(), &release.version.to_string())
                        })
                        .build(),
                )
                .plugin(tauri_plugin_deep_link::init())
                .plugin(
                    tauri_plugin_mihomo::Builder::new()
                        .protocol(tauri_plugin_mihomo::models::Protocol::LocalSocket)
                        .socket_path(crate::config::IClashTemp::guard_external_controller_ipc())
                        .build(),
                );
        }

        // Devtools plugin only in debug mode with feature tauri-dev
        // to avoid duplicated registering of logger since the devtools plugin also registers a logger
        #[cfg(all(debug_assertions, not(feature = "tokio-trace"), feature = "tauri-dev"))]
        {
            builder = builder.plugin(tauri_plugin_devtools::init());
        }
        builder
    }

    /// Setup deep link handling
    #[cfg(not(windows))]
    pub fn setup_deep_links(app: &tauri::App) {
        #[cfg(any(target_os = "linux", all(debug_assertions, windows)))]
        {
            logging!(debug, Type::Setup, "注册深层链接...");
            let _ = app.deep_link().register_all();
        }

        app.deep_link().on_open_url(|event| {
            let urls = event.urls();
            AsyncHandler::spawn(move || async move {
                if let Some(url) = urls.first() {
                    resolve::resolve_scheme(url.as_ref()).await;
                }
            });
        });
    }

    /// Setup autostart plugin
    #[cfg(not(windows))]
    pub fn setup_autostart(app: &tauri::App) -> Result<(), Box<dyn std::error::Error>> {
        #[cfg(target_os = "macos")]
        let mut auto_start_plugin_builder = tauri_plugin_autostart::Builder::new();
        #[cfg(not(target_os = "macos"))]
        let auto_start_plugin_builder = tauri_plugin_autostart::Builder::new();

        #[cfg(target_os = "macos")]
        {
            auto_start_plugin_builder = auto_start_plugin_builder
                .macos_launcher(MacosLauncher::LaunchAgent)
                .app_name(&app.config().identifier);
        }
        app.handle().plugin(auto_start_plugin_builder.build())?;
        Ok(())
    }

    /// Setup window state management
    #[cfg(not(windows))]
    pub fn setup_window_state(app: &tauri::App) -> Result<(), Box<dyn std::error::Error>> {
        logging!(debug, Type::Setup, "初始化窗口状态管理...");
        let window_state_plugin = tauri_plugin_window_state::Builder::new()
            .with_filename(files::WINDOW_STATE)
            .with_state_flags(tauri_plugin_window_state::StateFlags::default())
            .build();
        app.handle().plugin(window_state_plugin)?;
        Ok(())
    }

    pub fn generate_handlers() -> impl Fn(tauri::ipc::Invoke<tauri::Wry>) -> bool + Send + Sync + 'static {
        {
            let builder = crate::ipc::builder();
            move |invoke| {
                #[cfg(windows)]
                if core::portable::unsupported_command(invoke.message.command()) {
                    logging!(
                        warn,
                        Type::Cmd,
                        "[PortableGuard] 拦截便携版不支持的系统服务/内核替换命令: {}",
                        invoke.message.command()
                    );
                    invoke
                        .resolver
                        .reject("便携版已内置校验双核引擎，无需安装系统服务或替换外部内核");
                    return true;
                }
                builder.invoke_handler()(invoke)
            }
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum StartupAction {
    Continue,
    ExitSuccess,
    ExitFailure,
}

fn handle_singleton_startup(
    result: Result<server::SingletonDisposition>,
    report_error: impl FnOnce(&anyhow::Error),
) -> StartupAction {
    match result {
        Ok(server::SingletonDisposition::Primary) => StartupAction::Continue,
        Ok(server::SingletonDisposition::Secondary) => StartupAction::ExitSuccess,
        Err(error) => {
            report_error(&error);
            StartupAction::ExitFailure
        }
    }
}

pub fn run() -> std::process::ExitCode {
    #[cfg(windows)]
    if let Some(result) = core::proxy_watchdog::entrypoint() {
        return result;
    }
    #[cfg(all(target_os = "macos", not(debug_assertions), not(test), not(feature = "verge-dev")))]
    if utils::macos_launch_guard::enforce_before_initialization() == utils::macos_launch_guard::LaunchDisposition::Exit
    {
        return std::process::ExitCode::SUCCESS;
    }

    #[cfg(windows)]
    if let Err(error) = utils::portable::initialize() {
        utils::startup::report_error(&error);
        return std::process::ExitCode::FAILURE;
    }

    let default_parallelism = std::thread::available_parallelism().map(|n| n.get()).unwrap_or(1);
    let worker_limit = std::cmp::min(default_parallelism, 4);
    let blocking_limit = 2 * worker_limit;

    #[allow(clippy::unwrap_used)]
    let tokio_runtime = tokio::runtime::Builder::new_multi_thread()
        .worker_threads(worker_limit)
        .max_blocking_threads(blocking_limit)
        .enable_all()
        .thread_name_fn(|| {
            static ATOMIC_ID: AtomicUsize = AtomicUsize::new(0);
            let id = ATOMIC_ID.fetch_add(1, Ordering::SeqCst);
            format!("clash-verge-runtime-{id}")
        })
        .build()
        .unwrap();
    tauri::async_runtime::set(tokio_runtime.handle().clone());

    match handle_singleton_startup(app_init::init_singleton_check(), utils::startup::report_error) {
        StartupAction::Continue => {}
        StartupAction::ExitSuccess => return std::process::ExitCode::SUCCESS,
        StartupAction::ExitFailure => return std::process::ExitCode::FAILURE,
    }

    #[cfg(windows)]
    if let Err(error) = core::portable_proxy::recover_orphaned()
        && !core::portable_proxy::has_conflict()
    {
        utils::startup::report_error(&error);
        return std::process::ExitCode::FAILURE;
    }

    #[cfg(windows)]
    if let Err(error) = core::portable::cleanup_orphaned_runtime() {
        utils::startup::report_error(&error);
        return std::process::ExitCode::FAILURE;
    }

    #[cfg(windows)]
    if let Err(error) = core::portable::initialize() {
        utils::startup::report_error(&error);
        return std::process::ExitCode::FAILURE;
    }

    #[cfg(target_os = "linux")]
    utils::linux::workarounds::apply_nvidia_dmabuf_renderer_workaround();
    #[cfg(target_os = "linux")]
    utils::linux::workarounds::apply_wayland_webkit_fix();

    let builder = app_init::setup_plugins(tauri::Builder::default())
        .setup(|app| {
            // Logger may not be ready yet, so mirror setup panics to stderr.
            fn log_setup_panic(stage: &str, panic: Box<dyn std::any::Any + Send>) {
                let msg = panic
                    .downcast_ref::<&str>()
                    .map(|s| (*s).to_string())
                    .or_else(|| panic.downcast_ref::<String>().cloned())
                    .unwrap_or_else(|| "unknown panic payload".to_string());
                eprintln!("[clash-verge] panic during app setup ({stage}), continuing in degraded mode: {msg}");
                logging!(
                    error,
                    Type::Setup,
                    "setup 阶段 panic（{}）—— 降级继续启动: {}",
                    stage,
                    msg
                );
            }

            // Prevent setup panics from aborting across macOS applicationDidFinishLaunching.
            // Keep pre-init separate so window/core/tray startup is still scheduled after a panic.
            if let Err(panic) = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
                #[allow(clippy::expect_used)]
                APP_HANDLE
                    .set(app.app_handle().clone())
                    .expect("failed to set global app handle");

                if let Err(e) = resolve::init_work_dir_and_logger() {
                    logging!(error, Type::Setup, "Failed to init work dir/logger: {e:#}");
                }

                logging!(debug, Type::Setup, "开始应用初始化...");
                #[cfg(not(windows))]
                if let Err(e) = app_init::setup_autostart(app) {
                    logging!(error, Type::Setup, "Failed to setup autostart: {}", e);
                }

                #[cfg(not(windows))]
                app_init::setup_deep_links(app);

                #[cfg(not(windows))]
                if let Err(e) = app_init::setup_window_state(app) {
                    logging!(error, Type::Setup, "Failed to setup window state: {}", e);
                }
            })) {
                log_setup_panic("pre-init", panic);
            }

            // Always attempt the startup stage, even if pre-init degraded.
            if let Err(panic) = std::panic::catch_unwind(std::panic::AssertUnwindSafe(|| {
                resolve::resolve_setup_async();
                resolve::resolve_setup_sync();
                #[cfg(windows)]
                {
                    core::win_power_network::start_background_guardian();
                    tauri::async_runtime::spawn(async {
                        let _ = core::omni_tun_service::refresh_service_ready().await;
                    });
                }
                #[cfg(target_os = "linux")]
                resolve::init_signal();
            })) {
                log_setup_panic("window-core", panic);
            }

            Ok(())
        })
        .invoke_handler(app_init::generate_handlers());

    // macOS 内存压力下 WKWebView 渲染进程可能被系统终止（表现为白屏），
    // 注册恢复钩子：清理孤儿 WebSocket 订阅防止内存泄漏；窗口可见时立即 reload
    // 恢复页面，不可见时延迟到用户下次打开窗口再 reload。
    #[cfg(target_os = "macos")]
    let builder = builder.on_web_content_process_terminate(resolve::window::on_web_content_process_terminated);

    mod event_handlers {
        #[cfg(target_os = "macos")]
        use crate::core::lightweight;
        use crate::utils::window_manager::WindowManager;
        use crate::{
            config::Config,
            core::{self, handle, hotkey},
            process::AsyncHandler,
        };
        use clash_verge_logging::{Type, logging};
        use tauri::AppHandle;
        #[cfg(target_os = "macos")]
        use tauri::Manager as _;

        pub fn handle_ready_resumed(_app_handle: &AppHandle) {
            if handle::Handle::global().is_exiting() {
                logging!(debug, Type::System, "应用正在退出，跳过处理");
                return;
            }

            logging!(info, Type::System, "应用就绪");
            crate::utils::server::set_commands_ready();

            #[cfg(windows)]
            if let Some(arg) = std::env::args().nth(1)
                && crate::utils::resolve::scheme::is_supported_deep_link(&arg)
            {
                AsyncHandler::spawn(move || async move {
                    crate::utils::resolve::resolve_scheme(&arg).await;
                });
            }

            #[cfg(target_os = "macos")]
            if let Some(window) = _app_handle.get_webview_window("main") {
                let _ = window.set_title("Clash Verge");
            }
        }

        #[cfg(target_os = "macos")]
        pub async fn handle_reopen(has_visible_windows: bool) {
            if lightweight::is_in_lightweight_mode() {
                lightweight::exit_lightweight_mode().await;
                return;
            }

            if !has_visible_windows {
                handle::Handle::global().set_activation_policy_regular();
                let _ = WindowManager::show_main_window().await;
            }
        }

        pub fn handle_window_close(api: &tauri::WindowEvent) {
            if core::handle::Handle::global().is_exiting() {
                return;
            }

            if let tauri::WindowEvent::CloseRequested { api, .. } = api {
                api.prevent_close();
                if let Some(window) = WindowManager::get_main_window() {
                    let _ = window.hide();
                }
                #[cfg(windows)]
                let _ = crate::core::win_optimize::enter_ui_efficiency_mode();
            }
        }

        pub fn handle_window_focus(focused: bool) {
            AsyncHandler::spawn(move || async move {
                let is_enable_global_hotkey = Config::verge().await.data_arc().enable_global_hotkey.unwrap_or(true);

                if focused {
                    #[cfg(target_os = "macos")]
                    {
                        use crate::core::hotkey::SystemHotkey;
                        let _ = hotkey::Hotkey::global()
                            .register_system_hotkey(SystemHotkey::CmdQ)
                            .await;
                        let _ = hotkey::Hotkey::global()
                            .register_system_hotkey(SystemHotkey::CmdW)
                            .await;
                    }
                    if !is_enable_global_hotkey {
                        let _ = hotkey::Hotkey::global().init(false).await;
                    }
                    return;
                }

                #[cfg(target_os = "macos")]
                {
                    use crate::core::hotkey::SystemHotkey;
                    let _ = hotkey::Hotkey::global().unregister_system_hotkey(SystemHotkey::CmdQ);
                    let _ = hotkey::Hotkey::global().unregister_system_hotkey(SystemHotkey::CmdW);
                }

                if !is_enable_global_hotkey {
                    let _ = hotkey::Hotkey::global().reset();
                }
            });
        }

        #[cfg(target_os = "macos")]
        pub fn handle_window_destroyed() {
            use crate::core::hotkey::SystemHotkey;
            AsyncHandler::spawn(move || async move {
                let _ = hotkey::Hotkey::global().unregister_system_hotkey(SystemHotkey::CmdQ);
                let _ = hotkey::Hotkey::global().unregister_system_hotkey(SystemHotkey::CmdW);
                let is_enable_global_hotkey = Config::verge().await.data_arc().enable_global_hotkey.unwrap_or(true);
                if !is_enable_global_hotkey {
                    let _ = hotkey::Hotkey::global().reset();
                }
            });
        }
    }

    #[cfg(feature = "clippy")]
    let context = tauri::test::mock_context(tauri::test::noop_assets());
    #[cfg(feature = "clippy")]
    let app = builder.build(context).unwrap_or_else(|e| {
        logging!(error, Type::Setup, "Failed to build Tauri application: {}", e);
        std::process::exit(1);
    });

    #[cfg(not(feature = "clippy"))]
    let app = builder.build(tauri::generate_context!()).unwrap_or_else(|e| {
        logging!(error, Type::Setup, "Failed to build Tauri application: {}", e);
        std::process::exit(1);
    });

    app.run(|app_handle, e| match e {
        tauri::RunEvent::Ready | tauri::RunEvent::Resumed => {
            if core::handle::Handle::global().is_exiting() {
                return;
            }
            event_handlers::handle_ready_resumed(app_handle);
        }
        #[cfg(target_os = "macos")]
        tauri::RunEvent::Reopen {
            has_visible_windows, ..
        } => {
            if core::handle::Handle::global().is_exiting() {
                return;
            }
            AsyncHandler::spawn(move || async move {
                event_handlers::handle_reopen(has_visible_windows).await;
            });
        }
        tauri::RunEvent::Exit => {
            // Windows session ending currently reaches Tao as WM_ENDSESSION and
            // destroys the loop without a preventable ExitRequested event.
            if !handle::Handle::global().is_exiting() {
                handle::Handle::global().set_is_exiting();
                if let Some(cleanup_result) = feat::clean_session_ending_with_hard_deadline() {
                    logging!(
                        info,
                        Type::System,
                        "Unpreventable session-ending best-effort cleanup returned - core stopped: {}, all cleanup successful: {}",
                        cleanup_result.core_stopped,
                        cleanup_result.all_success
                    );
                }
            }
            logging!(info, Type::System, "Application exited");
            crate::core::logger::Logger::global().flush_logs();
        }
        #[allow(unused_variables)]
        tauri::RunEvent::ExitRequested { api, code, .. } => {
            if core::lightweight::is_in_lightweight_mode() && !handle::Handle::global().is_exiting() {
                api.prevent_exit();
            } else if code.is_none() {
                api.prevent_exit();
                if !handle::Handle::global().is_exiting() {
                    AsyncHandler::block_on(async {
                        feat::quit().await;
                    });
                }
            }
        }
        tauri::RunEvent::WindowEvent { label, event, .. } if label == "main" => match event {
            tauri::WindowEvent::CloseRequested { .. } => {
                event_handlers::handle_window_close(&event);
            }
            tauri::WindowEvent::Focused(focused) => {
                #[cfg(windows)]
                if focused {
                    let _ = crate::core::win_optimize::exit_ui_efficiency_mode();
                }
                #[cfg(target_os = "macos")]
                if focused {
                    crate::utils::resolve::window::reload_main_window_if_needed();
                }
                event_handlers::handle_window_focus(focused);
            }
            #[cfg(target_os = "macos")]
            tauri::WindowEvent::Destroyed => {
                event_handlers::handle_window_destroyed();
            }
            _ => {}
        },
        _ => {}
    });
    std::process::ExitCode::SUCCESS
}

#[doc(hidden)]
pub mod selftest {
    use serde_yaml_ng::{Mapping, Value};

    pub fn verify_controlled_tun_and_dns() -> anyhow::Result<()> {
        let tun = crate::core::omni_tun::build_controlled_tun_mapping();
        assert_eq!(
            tun.get(Value::from("device")),
            Some(&Value::from(crate::core::omni_tun::TUN_DEVICE_NAME))
        );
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
        let prep_off = crate::core::omni_tun::prepare_tun_or_fallback(&mut cfg, false)?;
        assert!(!prep_off.tun_enabled);
        assert!(!prep_off.fallback_to_system_proxy);

        let mut sample_proxy = Mapping::new();
        sample_proxy.insert(Value::from("name"), Value::from("p1"));
        sample_proxy.insert(Value::from("server"), Value::from("node.example.com"));
        sample_proxy.insert(Value::from("port"), Value::from(443));
        cfg.insert(
            Value::from("proxies"),
            Value::Sequence(vec![Value::Mapping(sample_proxy)]),
        );
        cfg.insert(
            Value::from("rules"),
            Value::Sequence(vec![Value::from("MATCH,CHAIN_DESK_EXIT")]),
        );
        crate::core::omni_tun::apply_controlled_tun(&mut cfg);
        assert_eq!(cfg["tun"]["enable"], Value::Bool(true));
        assert_eq!(cfg["dns"]["enhanced-mode"], Value::from("fake-ip"));
        assert_eq!(cfg["dns"]["fake-ip-range"], Value::from("198.18.0.1/16"));
        assert_eq!(cfg["dns"]["respect-rules"], Value::Bool(true));
        assert_eq!(cfg["dns"]["ipv6"], Value::Bool(false));
        assert!(
            cfg["dns"]["fake-ip-filter"]
                .as_sequence()
                .is_some_and(|list| list.contains(&Value::from("node.example.com")))
        );
        assert_eq!(cfg["sniffer"]["enable"], Value::Bool(true));
        if cfg!(windows) {
            assert_eq!(cfg["find-process-mode"], Value::from("strict"));
            assert_eq!(
                cfg["rules"][0],
                Value::from("PROCESS-NAME,omnicore-cli.exe,DIRECT")
            );
            assert_eq!(cfg["rules"][1], Value::from("PROCESS-NAME,xray.exe,DIRECT"));
        }
        Ok(())
    }

    pub fn verify_simple_chain_builder_anti_leak() -> anyhow::Result<()> {
        use crate::config::chain::{ExitAuthentication, ExitEndpoint, RulePreset, builder, importer};

        let imported = importer::parse(
            "proxies: [{name: Front, type: ss, server: example.com, port: 443, cipher: aes-128-gcm, password: 'a'}]\n"
                .into(),
            "selftest".into(),
            None,
        )?;
        let endpoint = ExitEndpoint {
            host: "exit.example.com".into(),
            port: 1080,
        };
        let auth = ExitAuthentication {
            username: "u".into(),
            password: "p".into(),
        };

        let all_proxy = builder::build(&imported.nodes[0], &endpoint, &auth, RulePreset::AllProxy, 7897)?;
        let all_rules = all_proxy["rules"]
            .as_sequence()
            .ok_or_else(|| anyhow::anyhow!("missing rules"))?;
        assert_eq!(all_rules[0], Value::from("NETWORK,udp,REJECT"));
        assert_eq!(all_proxy["dns"]["respect-rules"], Value::Bool(true));
        assert_eq!(all_proxy["sniffer"]["enable"], Value::Bool(true));
        assert!(
            !all_proxy["dns"]
                .as_mapping()
                .ok_or_else(|| anyhow::anyhow!("missing dns"))?
                .contains_key("direct-nameserver")
        );

        let china = builder::build(&imported.nodes[0], &endpoint, &auth, RulePreset::ChinaDirect, 7897)?;
        let china_rules = china["rules"]
            .as_sequence()
            .ok_or_else(|| anyhow::anyhow!("missing china rules"))?;
        let pos = |rule: &str| china_rules.iter().position(|item| item.as_str() == Some(rule));
        let cn_pos = pos("GEOSITE,cn,DIRECT").ok_or_else(|| anyhow::anyhow!("missing GEOSITE,cn,DIRECT"))?;
        for domain in [
            "browserleaks.com",
            "ipleak.net",
            "openai.com",
            "anthropic.com",
            "claudeusercontent.com",
            "windsurf.com",
        ] {
            let rule = format!("DOMAIN-SUFFIX,{domain},CHAIN_DESK_EXIT");
            let p = pos(&rule).ok_or_else(|| anyhow::anyhow!("missing pinned rule {rule}"))?;
            assert!(p < cn_pos, "{rule} must precede GEOSITE,cn,DIRECT");
        }
        assert!(china["dns"]["nameserver-policy"].as_mapping().is_some());
        Ok(())
    }

    pub fn verify_legacy_dns_detection_and_default_template() -> anyhow::Result<()> {
        let default_map = crate::utils::init::default_dns_config_mapping();
        assert!(!crate::utils::init::is_legacy_leaking_dns_config(&default_map));

        let legacy_ipv6: Mapping = serde_yaml_ng::from_str("dns:\n  ipv6: true\n  respect-rules: true\n")?;
        assert!(crate::utils::init::is_legacy_leaking_dns_config(&legacy_ipv6));

        let legacy_respect: Mapping = serde_yaml_ng::from_str("dns:\n  ipv6: false\n  respect-rules: false\n")?;
        assert!(crate::utils::init::is_legacy_leaking_dns_config(&legacy_respect));

        let legacy_alidns: Mapping = serde_yaml_ng::from_str(
            "dns:\n  ipv6: false\n  respect-rules: true\n  nameserver:\n    - https://dns.alidns.com/dns-query\n",
        )?;
        assert!(crate::utils::init::is_legacy_leaking_dns_config(&legacy_alidns));

        let legacy_system: Mapping = serde_yaml_ng::from_str(
            "dns:\n  ipv6: false\n  respect-rules: true\n  default-nameserver:\n    - system\n",
        )?;
        assert!(crate::utils::init::is_legacy_leaking_dns_config(&legacy_system));
        Ok(())
    }

    pub fn verify_environment_audit_scoring() -> anyhow::Result<()> {
        let mut clean_cfg = Mapping::new();
        crate::core::omni_tun::apply_controlled_tun(&mut clean_cfg);
        let clean = crate::core::omni_audit::evaluate_audit_snapshot(crate::core::omni_audit::AuditSnapshotInput {
            checked_at: "2026-12-03 13:30:00".to_owned(),
            active_config: Some(clean_cfg),
            legacy_dns_config: false,
            conflicting_proxy_processes: Vec::new(),
            ipv6_exposed: false,
            probe_ipv4: Some("204.0.62.147".to_owned()),
            probe_consistent: Some(true),
            probe_source_count: 2,
            anthropic_result: Some((true, 404, 180)),
            openai_result: Some((true, 421, 160)),
        });
        assert_eq!(clean.score, 100);
        assert_eq!(clean.rating, "low_risk");
        assert!(clean.tun_active);
        assert!(clean.summary_text.contains("204.0.62.147"));

        let degraded_cfg: Mapping =
            serde_yaml_ng::from_str("dns:\n  ipv6: true\n  respect-rules: false\ntun:\n  enable: false\n")?;
        let degraded = crate::core::omni_audit::evaluate_audit_snapshot(crate::core::omni_audit::AuditSnapshotInput {
            checked_at: "2026-12-03 13:30:00".to_owned(),
            active_config: Some(degraded_cfg),
            legacy_dns_config: true,
            conflicting_proxy_processes: vec!["clash-verge.exe".to_owned()],
            ipv6_exposed: true,
            probe_ipv4: None,
            probe_consistent: None,
            probe_source_count: 0,
            anthropic_result: None,
            openai_result: None,
        });
        assert!(degraded.score < 60);
        assert_eq!(degraded.rating, "high_risk");
        assert!(degraded.legacy_dns_config);
        assert!(degraded.summary_text.contains("clash-verge.exe"));

        let single_source = crate::core::omni_audit::evaluate_audit_snapshot(crate::core::omni_audit::AuditSnapshotInput {
            probe_ipv4: Some("203.0.113.7".to_owned()),
            probe_consistent: Some(true),
            probe_source_count: 1,
            ..Default::default()
        });
        let ipv4 = single_source.checks.iter().find(|check| check.id == "exit_ipv4").unwrap();
        assert_eq!(ipv4.status, "warn");
        assert!(!ipv4.detail.contains("实测出口一致"));

        for (count, consistent, address, expected) in [
            (0, None, None, "warn"),
            (2, Some(true), Some("203.0.113.7"), "pass"),
            (2, Some(false), Some("203.0.113.7"), "fail"),
        ] {
            let report = crate::core::omni_audit::evaluate_audit_snapshot(crate::core::omni_audit::AuditSnapshotInput {
                probe_source_count: count,
                probe_consistent: consistent,
                probe_ipv4: address.map(str::to_owned),
                ..Default::default()
            });
            assert_eq!(report.checks.iter().find(|check| check.id == "exit_ipv4").unwrap().status, expected);
        }
        Ok(())
    }

    pub fn verify_auto_heal_cooldown_and_base_ipv6() -> anyhow::Result<()> {
        assert!(!crate::core::omni_session::is_within_own_network_mutation_cooldown(
            100_000, 0
        ));
        assert!(crate::core::omni_session::is_within_own_network_mutation_cooldown(
            100_000, 90_000
        ));
        assert!(!crate::core::omni_session::is_within_own_network_mutation_cooldown(
            100_000, 80_000
        ));
        assert_eq!(crate::core::omni_session::compute_auto_heal_backoff_ms(0), 0);
        assert_eq!(crate::core::omni_session::compute_auto_heal_backoff_ms(1), 30_000);
        assert_eq!(crate::core::omni_session::compute_auto_heal_backoff_ms(2), 120_000);
        assert_eq!(crate::core::omni_session::compute_auto_heal_backoff_ms(3), 300_000);
        assert_eq!(crate::core::omni_session::compute_auto_heal_backoff_ms(5), 300_000);
        assert!(crate::core::omni_session::is_auto_heal_backoff_active(100_000, 80_000, 1));
        assert!(!crate::core::omni_session::is_auto_heal_backoff_active(120_000, 80_000, 1));
        let conflict_err = crate::config::chain::failure(
            "RESTORE_CONFLICT",
            "Another application changed the system proxy. Its current settings were preserved.",
        );
        assert!(crate::core::omni_session::is_system_proxy_conflict(&conflict_err));
        let other_err = anyhow::anyhow!("CHAIN_PROBE_FAILED");
        assert!(!crate::core::omni_session::is_system_proxy_conflict(&other_err));
        #[cfg(windows)]
        {
            use crate::core::chain_diagnostic::classify_diagnostic_lines;
            let tls_hint = classify_diagnostic_lines(&[
                "time=\"2026-12-11T09:40:05Z\" level=warning msg=\"x509: certificate signed by unknown authority\"".to_owned(),
            ]);
            assert_eq!(tls_hint.map(|h| (h.code, h.hop)), Some(("FRONT_TLS_FAILED", "front")));

            let exit_auth = classify_diagnostic_lines(&[
                "msg=\"dial CHAIN_DESK_FIXED_EXIT error: socks5 authentication rejected\"".to_owned(),
            ]);
            assert_eq!(exit_auth.map(|h| (h.code, h.hop)), Some(("EXIT_SOCKS5_AUTH_FAILED", "exit")));

            let exit_dial = classify_diagnostic_lines(&[
                "msg=\"dial CHAIN_DESK_FIXED_EXIT error: i/o timeout\"".to_owned(),
            ]);
            assert_eq!(exit_dial.map(|h| (h.code, h.hop)), Some(("EXIT_DIAL_FAILED", "exit")));

            let xray_bridge = classify_diagnostic_lines(&[
                "msg=\"dial CHAIN_XRAY_BRIDGE_NODE error: connection refused\"".to_owned(),
            ]);
            assert_eq!(xray_bridge.map(|h| (h.code, h.hop)), Some(("XRAY_BRIDGE_FAILED", "xray_bridge")));

            let dns_fail = classify_diagnostic_lines(&[
                "msg=\"lookup example.invalid: no such host\"".to_owned(),
            ]);
            assert_eq!(dns_fail.map(|h| (h.code, h.hop)), Some(("DNS_RESOLVE_FAILED", "dns")));

            let front_dial = classify_diagnostic_lines(&[
                "msg=\"dial CHAIN_DESK_NODE_1 error: i/o timeout\"".to_owned(),
            ]);
            assert_eq!(front_dial.map(|h| (h.code, h.hop)), Some(("FRONT_DIAL_TIMEOUT", "front")));

            assert!(classify_diagnostic_lines(&[]).is_none());
            assert!(classify_diagnostic_lines(&["level=info msg=\"Start initial configuration\"".to_owned()]).is_none());
        }
        let base_cfg = crate::config::IClashTemp::template().0;
        assert_eq!(base_cfg.get("ipv6").and_then(|v| v.as_bool()), Some(false));
        Ok(())
    }
}

#[cfg(test)]
mod startup_tests {
    use super::{StartupAction, handle_singleton_startup};
    use crate::utils::server::SingletonDisposition;
    use std::cell::Cell;

    #[test]
    fn secondary_instance_exits_quietly_and_successfully() {
        let reported = Cell::new(false);
        let action = handle_singleton_startup(Ok(SingletonDisposition::Secondary), |_| reported.set(true));

        assert_eq!(action, StartupAction::ExitSuccess);
        assert!(!reported.get());
    }

    #[test]
    fn fatal_singleton_error_is_reported_and_fails_startup() {
        let reported = Cell::new(false);
        let action = handle_singleton_startup(Err(anyhow::anyhow!("listener failed")), |_| reported.set(true));

        assert_eq!(action, StartupAction::ExitFailure);
        assert!(reported.get());
    }
}
