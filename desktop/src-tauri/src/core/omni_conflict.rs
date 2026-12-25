use anyhow::Result;
use serde::{Deserialize, Serialize};

pub const WHITELISTED_CONFLICT_SERVICES: [&str; 5] = [
    "clash_verge_service",
    "mihomo_party_service",
    "ClashNyanpasuService",
    "FlClashHelperService",
    "sing-box-service",
];

const WHITELISTED_GUI_PROCESSES: [&str; 7] = [
    "clash-verge.exe",
    "clash for windows.exe",
    "clash-nyanpasu.exe",
    "mihomo-party.exe",
    "flclash.exe",
    "v2rayn.exe",
    "nekoray.exe",
];

const WHITELISTED_CORE_OR_SVC_PROCESSES: [&str; 6] = [
    "verge-mihomo.exe",
    "verge-mihomo-alpha.exe",
    "nekobox.exe",
    "clash-meta.exe",
    "clash-win64.exe",
    "sing-box.exe",
];

const PROTECTED_OWN_PROCESSES: [&str; 5] = [
    "omniproxy.exe",
    "omniproxy-service.exe",
    "omnicore-cli.exe",
    "mihomo.exe",
    "xray.exe",
];

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniProxyConflictItem {
    pub name: String,
    pub pid: u32,
    /// "gui" | "core" | "service"
    pub kind: String,
    #[serde(default)]
    pub holding_port: Option<u16>,
    pub elevated_only: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniProxyConflictReport {
    pub has_conflict: bool,
    pub desired_port: u16,
    #[serde(default)]
    pub port_holder_pid: Option<u32>,
    #[serde(default)]
    pub port_holder_name: Option<String>,
    pub port_holder_whitelisted: bool,
    #[serde(default)]
    pub external_system_proxy_server: Option<String>,
    pub external_system_proxy_hijacking: bool,
    pub conflicting_processes: Vec<OmniProxyConflictItem>,
    pub conflicting_services: Vec<String>,
    pub needs_service_upgrade: bool,
    #[serde(default)]
    pub summary: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniProxyTakeoverResult {
    pub stopped_services: Vec<String>,
    pub killed_processes: Vec<String>,
    pub cleared_system_proxy: bool,
    pub reclaimed_desired_port: bool,
    pub remaining_conflicts: Vec<String>,
    pub needs_service_upgrade: bool,
    pub message: String,
}

pub(crate) fn classify_whitelisted_process(exe_name: &str) -> Option<&'static str> {
    let base = exe_name
        .rsplit(['\\', '/'])
        .next()
        .unwrap_or(exe_name)
        .trim()
        .to_ascii_lowercase();
    if PROTECTED_OWN_PROCESSES.contains(&base.as_str()) {
        return None;
    }
    if WHITELISTED_GUI_PROCESSES.contains(&base.as_str()) {
        return Some("gui");
    }
    if WHITELISTED_CORE_OR_SVC_PROCESSES.contains(&base.as_str()) {
        if base.contains("service") {
            return Some("service");
        }
        return Some("core");
    }
    None
}

pub(crate) fn is_external_system_proxy_hijacking(
    proxy_enabled: bool,
    proxy_server: &str,
    tun_active: bool,
    omni_owns_sysproxy: bool,
    omni_effective_port: Option<u16>,
    external_port_holder: bool,
) -> bool {
    if !proxy_enabled || proxy_server.trim().is_empty() {
        return false;
    }
    if tun_active {
        return true;
    }
    if external_port_holder {
        return true;
    }
    if !omni_owns_sysproxy {
        return true;
    }
    if let Some(port) = omni_effective_port {
        let lower = proxy_server.trim().to_ascii_lowercase();
        let expected_a = format!("127.0.0.1:{port}");
        let expected_b = format!("localhost:{port}");
        if lower != expected_a && lower != expected_b {
            return true;
        }
    }
    false
}

#[cfg(windows)]
mod imp {
    use super::{
        OmniProxyConflictItem, OmniProxyConflictReport, WHITELISTED_CONFLICT_SERVICES, classify_whitelisted_process,
        is_external_system_proxy_hijacking,
    };
    use std::collections::HashSet;
    use std::time::{Duration, Instant};
    use sysproxy::Sysproxy;
    use windows_service::{
        service::{ServiceAccess, ServiceState},
        service_manager::{ServiceManager, ServiceManagerAccess},
    };
    use windows_sys::Win32::{
        Foundation::{CloseHandle, INVALID_HANDLE_VALUE},
        System::{
            Diagnostics::ToolHelp::{
                CreateToolhelp32Snapshot, PROCESSENTRY32W, Process32FirstW, Process32NextW, TH32CS_SNAPPROCESS,
            },
            Threading::{OpenProcess, PROCESS_SYNCHRONIZE, PROCESS_TERMINATE, TerminateProcess, WaitForSingleObject},
        },
    };

    #[derive(Clone)]
    struct ProcEntry {
        pid: u32,
        name: String,
    }

    fn snapshot_processes() -> Vec<ProcEntry> {
        let mut items = Vec::new();
        let snap = unsafe { CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0) };
        if snap == INVALID_HANDLE_VALUE {
            return items;
        }
        let mut entry: PROCESSENTRY32W = unsafe { std::mem::zeroed() };
        entry.dwSize = std::mem::size_of::<PROCESSENTRY32W>() as u32;
        if unsafe { Process32FirstW(snap, &mut entry) } != 0 {
            loop {
                let len = entry
                    .szExeFile
                    .iter()
                    .position(|&c| c == 0)
                    .unwrap_or(entry.szExeFile.len());
                let name = String::from_utf16_lossy(&entry.szExeFile[..len]);
                items.push(ProcEntry {
                    pid: entry.th32ProcessID,
                    name,
                });
                if unsafe { Process32NextW(snap, &mut entry) } == 0 {
                    break;
                }
            }
        }
        unsafe {
            let _ = CloseHandle(snap);
        }
        items
    }

    fn can_open_for_terminate(pid: u32) -> bool {
        let h = unsafe { OpenProcess(PROCESS_TERMINATE, 0, pid) };
        if h.is_null() {
            return false;
        }
        unsafe {
            let _ = CloseHandle(h);
        }
        true
    }

    pub(super) fn terminate_process_if_accessible(pid: u32) -> bool {
        let h = unsafe { OpenProcess(PROCESS_TERMINATE | PROCESS_SYNCHRONIZE, 0, pid) };
        if h.is_null() {
            return false;
        }
        let terminated = unsafe { TerminateProcess(h, 0) != 0 };
        if terminated {
            unsafe {
                let _ = WaitForSingleObject(h, 2000);
            }
        }
        unsafe {
            let _ = CloseHandle(h);
        }
        terminated
    }

    #[allow(dead_code)]
    fn running_whitelisted_services() -> Vec<String> {
        let Ok(manager) = ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT) else {
            return Vec::new();
        };
        let mut found = Vec::new();
        for &name in &WHITELISTED_CONFLICT_SERVICES {
            if let Ok(service) = manager.open_service(name, ServiceAccess::QUERY_STATUS)
                && service
                    .query_status()
                    .is_ok_and(|st| st.current_state != ServiceState::Stopped)
            {
                found.push(name.to_owned());
            }
        }
        found
    }

    #[allow(dead_code)]
    pub(super) fn stop_whitelisted_services_elevated() -> Vec<String> {
        let Ok(manager) = ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT) else {
            return Vec::new();
        };
        let mut stopped = Vec::new();
        for &name in &WHITELISTED_CONFLICT_SERVICES {
            let Ok(service) = manager.open_service(name, ServiceAccess::QUERY_STATUS | ServiceAccess::STOP) else {
                continue;
            };
            let Ok(st) = service.query_status() else {
                continue;
            };
            if st.current_state == ServiceState::Stopped {
                continue;
            }
            if st.current_state != ServiceState::StopPending {
                let _ = service.stop();
            }
            let deadline = Instant::now() + Duration::from_secs(5);
            while Instant::now() < deadline {
                std::thread::sleep(Duration::from_millis(200));
                if service
                    .query_status()
                    .is_ok_and(|cur| cur.current_state == ServiceState::Stopped)
                {
                    stopped.push(name.to_owned());
                    break;
                }
            }
        }
        stopped
    }

    pub(super) fn detect_sync(
        desired_port: u16,
        own_pids: &[u32],
        tun_active: bool,
        omni_owns_sysproxy: bool,
        omni_effective_port: Option<u16>,
        is_admin: bool,
        service_supports_cleanup: bool,
    ) -> OmniProxyConflictReport {
        let excluded: HashSet<u32> = own_pids.iter().copied().filter(|&p| p > 0).collect();
        let port_holder_pid = crate::core::listener::loopback_tcp_listener_owner(desired_port)
            .ok()
            .flatten()
            .filter(|pid| !excluded.contains(pid));

        let procs = snapshot_processes();
        let mut port_holder_name = None;
        let mut port_holder_whitelisted = false;
        let mut conflicting_processes = Vec::new();

        for proc in &procs {
            if excluded.contains(&proc.pid) {
                continue;
            }
            if port_holder_pid == Some(proc.pid) {
                port_holder_name = Some(proc.name.clone());
            }
            if let Some(kind) = classify_whitelisted_process(&proc.name) {
                let holding = (port_holder_pid == Some(proc.pid)).then_some(desired_port);
                if holding.is_some() {
                    port_holder_whitelisted = true;
                }
                let elevated_only = !can_open_for_terminate(proc.pid);
                conflicting_processes.push(OmniProxyConflictItem {
                    name: proc.name.clone(),
                    pid: proc.pid,
                    kind: kind.to_owned(),
                    holding_port: holding,
                    elevated_only,
                });
            }
        }

        // Intentionally leave external proxy Windows services (e.g. clash_verge_service)
        // running idle so reopening Clash Verge never triggers "需要修复服务".
        let conflicting_services: Vec<String> = Vec::new();

        let (proxy_enabled, proxy_server) = match Sysproxy::get_system_proxy() {
            Ok(sp) if sp.enable => (true, format!("{}:{}", sp.host, sp.port)),
            _ => (false, String::new()),
        };
        let external_system_proxy_hijacking = is_external_system_proxy_hijacking(
            proxy_enabled,
            &proxy_server,
            tun_active,
            omni_owns_sysproxy,
            omni_effective_port,
            port_holder_pid.is_some(),
        );
        let external_system_proxy_server = external_system_proxy_hijacking.then_some(proxy_server);

        let has_elevated_conflict =
            !conflicting_services.is_empty() || conflicting_processes.iter().any(|item| item.elevated_only);
        let needs_service_upgrade = has_elevated_conflict && !is_admin && !service_supports_cleanup;

        let has_conflict = !conflicting_processes.is_empty()
            || !conflicting_services.is_empty()
            || port_holder_pid.is_some()
            || external_system_proxy_hijacking;

        let mut parts = Vec::new();
        if let Some(pid) = port_holder_pid {
            let label = port_holder_name.as_deref().unwrap_or("未知进程");
            parts.push(format!("端口 {desired_port} 被 {label} (PID {pid}) 占用"));
        }
        if !conflicting_services.is_empty() {
            parts.push(format!("冲突后台服务：{}", conflicting_services.join("、")));
        }
        if !conflicting_processes.is_empty() {
            let names: Vec<String> = conflicting_processes
                .iter()
                .map(|p| format!("{}({})", p.name, p.pid))
                .take(4)
                .collect();
            parts.push(format!("冲突代理进程：{}", names.join("、")));
        }
        if let Some(ref srv) = external_system_proxy_server {
            if tun_active {
                parts.push(format!("系统代理仍指向 {srv}（浏览器流量会绕过 TUN）"));
            } else {
                parts.push(format!("系统代理指向外部地址 {srv}"));
            }
        }
        let summary = (!parts.is_empty()).then(|| parts.join("；"));

        OmniProxyConflictReport {
            has_conflict,
            desired_port,
            port_holder_pid,
            port_holder_name,
            port_holder_whitelisted,
            external_system_proxy_server,
            external_system_proxy_hijacking,
            conflicting_processes,
            conflicting_services,
            needs_service_upgrade,
            summary,
        }
    }
}

async fn collect_own_pids() -> Vec<u32> {
    let mut pids = vec![std::process::id()];
    if let Some(pid) = crate::core::CoreManager::global().get_running_sidecar_pid() {
        pids.push(pid);
    }
    if let Some(pid) = crate::core::omni_tun_service::hosted_core_pid() {
        pids.push(pid);
    }
    pids
}

async fn desired_mixed_port() -> u16 {
    if let Some(p) = crate::config::Config::verge().await.latest_arc().verge_mixed_port
        && p != 0
    {
        return p;
    }
    let merged = crate::config::Config::clash().await.latest_arc().get_mixed_port();
    if merged != 0 { merged } else { 7897 }
}

pub(crate) async fn detect_proxy_conflicts() -> OmniProxyConflictReport {
    let desired_port = desired_mixed_port().await;
    #[cfg(windows)]
    {
        let own_pids = collect_own_pids().await;
        let tun_active = crate::core::omni_tun::is_controlled_tun_active();
        let omni_owns_sysproxy = crate::config::Config::verge()
            .await
            .latest_arc()
            .enable_system_proxy
            .unwrap_or(false)
            && !matches!(
                *crate::core::CoreManager::global().get_running_mode(),
                crate::core::manager::RunningMode::NotRunning
            );
        let omni_effective_port = (!matches!(
            *crate::core::CoreManager::global().get_running_mode(),
            crate::core::manager::RunningMode::NotRunning
        ))
        .then_some(crate::config::MixedPort::effective().await);
        let svc_status = crate::core::omni_tun_service::query_status_async().await;
        let is_admin = svc_status.is_admin;
        let service_supports_cleanup = crate::core::omni_tun_service::service_supports_conflict_cleanup(&svc_status);

        tokio::task::spawn_blocking(move || {
            imp::detect_sync(
                desired_port,
                &own_pids,
                tun_active,
                omni_owns_sysproxy,
                omni_effective_port,
                is_admin,
                service_supports_cleanup,
            )
        })
        .await
        .unwrap_or(OmniProxyConflictReport {
            has_conflict: false,
            desired_port,
            port_holder_pid: None,
            port_holder_name: None,
            port_holder_whitelisted: false,
            external_system_proxy_server: None,
            external_system_proxy_hijacking: false,
            conflicting_processes: Vec::new(),
            conflicting_services: Vec::new(),
            needs_service_upgrade: false,
            summary: None,
        })
    }
    #[cfg(not(windows))]
    {
        OmniProxyConflictReport {
            has_conflict: false,
            desired_port,
            port_holder_pid: None,
            port_holder_name: None,
            port_holder_whitelisted: false,
            external_system_proxy_server: None,
            external_system_proxy_hijacking: false,
            conflicting_processes: Vec::new(),
            conflicting_services: Vec::new(),
            needs_service_upgrade: false,
            summary: None,
        }
    }
}

pub(crate) async fn takeover_proxy_conflicts() -> Result<OmniProxyTakeoverResult> {
    #[cfg(windows)]
    {
        let initial = detect_proxy_conflicts().await;
        let own_pids = collect_own_pids().await;
        let mut stopped_services: Vec<String> = Vec::new();
        let mut killed_processes: Vec<String> = Vec::new();
        let mut needs_service_upgrade = false;

        // Step A: Close user-space GUI processes first so they do not respawn their cores.
        let (user_guis, user_cores): (Vec<(u32, String)>, Vec<(u32, String)>) = {
            let mut guis = Vec::new();
            let mut others = Vec::new();
            for item in &initial.conflicting_processes {
                if !item.elevated_only {
                    if item.kind == "gui" {
                        guis.push((item.pid, item.name.clone()));
                    } else {
                        others.push((item.pid, item.name.clone()));
                    }
                }
            }
            (guis, others)
        };

        let gui_killed = tokio::task::spawn_blocking(move || {
            let mut killed = Vec::new();
            for (pid, name) in user_guis {
                if imp::terminate_process_if_accessible(pid) {
                    killed.push(format!("{name} (PID {pid})"));
                }
            }
            killed
        })
        .await
        .unwrap_or_default();
        if !gui_killed.is_empty() {
            killed_processes.extend(gui_killed);
            tokio::time::sleep(std::time::Duration::from_millis(150)).await;
        }

        // Step B: Terminate user-space core processes.
        let core_killed = tokio::task::spawn_blocking(move || {
            let mut killed = Vec::new();
            for (pid, name) in user_cores {
                if imp::terminate_process_if_accessible(pid) {
                    killed.push(format!("{name} (PID {pid})"));
                }
            }
            killed
        })
        .await
        .unwrap_or_default();
        killed_processes.extend(core_killed);

        // Step C: Terminate elevated proxy core processes ONLY (preserve idle Windows services
        // such as clash_verge_service so reopening Clash Verge never asks to repair the service).
        let has_elevated = initial.conflicting_processes.iter().any(|item| item.elevated_only);
        let is_admin = crate::core::runstate::RUN_STATE.state().is_admin;

        if has_elevated {
            if is_admin {
                let elev_targets: Vec<(u32, String)> = initial
                    .conflicting_processes
                    .iter()
                    .filter(|item| item.elevated_only)
                    .map(|item| (item.pid, item.name.clone()))
                    .collect();
                let elev_killed = tokio::task::spawn_blocking(move || {
                    let mut killed = Vec::new();
                    for (pid, name) in elev_targets {
                        if imp::terminate_process_if_accessible(pid) {
                            killed.push(format!("{name} (PID {pid})"));
                        }
                    }
                    killed
                })
                .await
                .unwrap_or_default();
                killed_processes.extend(elev_killed);
            } else if crate::core::omni_tun_service::is_service_ready_cached() {
                match crate::core::omni_tun_service::cleanup_conflicts(own_pids).await {
                    Ok(res) if res.supported_by_service => {
                        stopped_services.extend(res.stopped_services);
                        killed_processes.extend(res.killed_processes);
                    }
                    Ok(_) => {
                        needs_service_upgrade = true;
                    }
                    Err(err) => {
                        return Err(err);
                    }
                }
            } else {
                needs_service_upgrade = true;
            }
        }

        // Step D: Clear stale external system proxy and flush DNS cache so traffic stops hijacking loopback.
        let cleared_system_proxy = tokio::task::spawn_blocking(|| {
            let cleared = crate::core::portable_proxy::force_clear_external_system_proxy().unwrap_or(false);
            let _ = crate::core::win_optimize::flush_windows_dns_cache();
            cleared
        })
        .await
        .unwrap_or(false);

        // Step E: Brief settle and check if desired port is reclaimed.
        tokio::time::sleep(std::time::Duration::from_millis(250)).await;
        let desired_port = initial.desired_port;
        let own_pids_after = collect_own_pids().await;
        let reclaimed_desired_port = tokio::task::spawn_blocking(move || {
            let holder = crate::core::listener::loopback_tcp_listener_owner(desired_port)
                .ok()
                .flatten();
            holder.is_none() || holder.is_some_and(|p| own_pids_after.contains(&p))
        })
        .await
        .unwrap_or(false);

        if reclaimed_desired_port {
            crate::config::MixedPort::clear_session_fallback();
        }

        // Step F: Re-detect any remaining conflicts.
        let after = detect_proxy_conflicts().await;
        needs_service_upgrade = needs_service_upgrade || after.needs_service_upgrade;
        let mut remaining_conflicts = Vec::new();
        for s in &after.conflicting_services {
            remaining_conflicts.push(format!("服务 {s}"));
        }
        for p in &after.conflicting_processes {
            remaining_conflicts.push(format!("{} (PID {})", p.name, p.pid));
        }
        if let Some(pid) = after.port_holder_pid
            && !after.port_holder_whitelisted
        {
            let name = after.port_holder_name.as_deref().unwrap_or("未知非代理进程");
            remaining_conflicts.push(format!("非代理端口占用 {name} (PID {pid})"));
        }

        let mut msg_parts = Vec::new();
        if !stopped_services.is_empty() {
            msg_parts.push(format!("已停止服务：{}", stopped_services.join("、")));
        }
        if !killed_processes.is_empty() {
            msg_parts.push(format!("已关闭进程：{}", killed_processes.join("、")));
        }
        if cleared_system_proxy {
            msg_parts.push("已清理残留外部系统代理并刷新 DNS".to_owned());
        }
        if reclaimed_desired_port && initial.port_holder_pid.is_some() {
            msg_parts.push(format!("已回收端口 {desired_port}"));
        }
        if needs_service_upgrade {
            msg_parts.push("检测到高权限冲突服务仍需升级后台服务至 v1.1.0 后才能无感停止".to_owned());
        }
        if msg_parts.is_empty() {
            msg_parts.push("已完成环境检查，未发现需要关闭的白名单冲突代理".to_owned());
        }

        Ok(OmniProxyTakeoverResult {
            stopped_services,
            killed_processes,
            cleared_system_proxy,
            reclaimed_desired_port,
            remaining_conflicts,
            needs_service_upgrade,
            message: msg_parts.join("；"),
        })
    }
    #[cfg(not(windows))]
    {
        Ok(OmniProxyTakeoverResult {
            stopped_services: Vec::new(),
            killed_processes: Vec::new(),
            cleared_system_proxy: false,
            reclaimed_desired_port: true,
            remaining_conflicts: Vec::new(),
            needs_service_upgrade: false,
            message: "当前平台无需执行 Windows 冲突代理接管".to_owned(),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::{classify_whitelisted_process, is_external_system_proxy_hijacking};

    #[test]
    fn whitelist_classifies_known_proxies_and_protects_own_and_unrelated_apps() {
        assert_eq!(classify_whitelisted_process("clash-verge.exe"), Some("gui"));
        assert_eq!(classify_whitelisted_process("v2rayN.exe"), Some("gui"));
        assert_eq!(classify_whitelisted_process("verge-mihomo.exe"), Some("core"));
        assert_eq!(classify_whitelisted_process("sing-box.exe"), Some("core"));
        assert_eq!(classify_whitelisted_process("clash-verge-service.exe"), None);
        assert_eq!(classify_whitelisted_process("mihomo-party-service.exe"), None);
        assert_eq!(classify_whitelisted_process(r"C:\Program Files\Clash\clash-verge.exe"), Some("gui"));

        assert_eq!(classify_whitelisted_process("OmniProxy.exe"), None);
        assert_eq!(classify_whitelisted_process("omniproxy-service.exe"), None);
        assert_eq!(classify_whitelisted_process("omnicore-cli.exe"), None);
        assert_eq!(classify_whitelisted_process("mihomo.exe"), None);
        assert_eq!(classify_whitelisted_process("xray.exe"), None);
        assert_eq!(classify_whitelisted_process("node.exe"), None);
        assert_eq!(classify_whitelisted_process("chrome.exe"), None);
    }

    #[test]
    fn external_system_proxy_hijack_logic() {
        assert!(is_external_system_proxy_hijacking(
            true,
            "127.0.0.1:7897",
            true,
            false,
            Some(7900),
            false
        ));
        assert!(is_external_system_proxy_hijacking(
            true,
            "127.0.0.1:7897",
            false,
            true,
            Some(7900),
            false
        ));
        assert!(is_external_system_proxy_hijacking(
            true,
            "127.0.0.1:7897",
            false,
            false,
            None,
            false
        ));
        assert!(!is_external_system_proxy_hijacking(
            true,
            "127.0.0.1:7897",
            false,
            true,
            Some(7897),
            false
        ));
        assert!(!is_external_system_proxy_hijacking(
            false,
            "",
            true,
            false,
            Some(7897),
            false
        ));
    }
}
