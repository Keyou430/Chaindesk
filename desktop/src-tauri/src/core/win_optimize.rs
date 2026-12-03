use anyhow::Result;
use parking_lot::Mutex;
use serde::{Deserialize, Serialize};
use std::sync::{
    OnceLock,
    atomic::{AtomicBool, Ordering},
};

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniUwpContainer {
    pub sid: String,
    pub package_family: String,
    pub display_name: String,
    pub loopback_exempt: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniWindowsOptimizationStatus {
    pub is_windows: bool,
    #[serde(default)]
    pub persistent_worker_pid: Option<u32>,
    pub ipc_roundtrip_us: u64,
    pub ui_efficiency_mode: bool,
    pub boosted_dataplane_pids: Vec<u32>,
    pub tun_stack_mode: String,
    pub webview2_crash_recovery: bool,
    pub uwp_exempt_count: usize,
    pub auto_heal_count: u32,
    #[serde(default)]
    pub last_auto_heal_trigger: Option<String>,
    pub url_schemes_registered: bool,
}

static UI_EFFICIENCY_MODE: AtomicBool = AtomicBool::new(false);
static AUTO_HEAL_COUNT: std::sync::atomic::AtomicU32 = std::sync::atomic::AtomicU32::new(0);
static LAST_AUTO_HEAL: OnceLock<Mutex<Option<String>>> = OnceLock::new();
static BOOSTED_PIDS: OnceLock<Mutex<Vec<u32>>> = OnceLock::new();

fn boosted_slot() -> &'static Mutex<Vec<u32>> {
    BOOSTED_PIDS.get_or_init(|| Mutex::new(Vec::new()))
}

pub(crate) fn is_ui_efficiency_mode() -> bool {
    UI_EFFICIENCY_MODE.load(Ordering::Acquire)
}

#[cfg(windows)]
mod imp {
    use super::{OmniUwpContainer, UI_EFFICIENCY_MODE, boosted_slot};
    use anyhow::{Context as _, Result, bail};
    use std::{os::windows::process::CommandExt as _, process::Command, sync::atomic::Ordering};
    use winreg::{RegKey, enums::HKEY_CURRENT_USER};

    const PROCESS_POWER_THROTTLING_CURRENT_VERSION: u32 = 1;
    const PROCESS_POWER_THROTTLING_EXECUTION_SPEED: u32 = 0x1;
    const PROCESS_POWER_THROTTLING_IGNORE_TIMER_RESOLUTION: u32 = 0x4;
    const PROCESS_INFORMATION_POWER_THROTTLING: i32 = 4;

    const NORMAL_PRIORITY_CLASS: u32 = 0x0000_0020;
    const BELOW_NORMAL_PRIORITY_CLASS: u32 = 0x0000_4000;
    const ABOVE_NORMAL_PRIORITY_CLASS: u32 = 0x0000_8000;

    const PROCESS_SET_INFORMATION: u32 = 0x0200;
    const PROCESS_SET_QUOTA: u32 = 0x0100;
    const PROCESS_QUERY_LIMITED_INFORMATION: u32 = 0x1000;

    #[repr(C)]
    struct ProcessPowerThrottlingState {
        version: u32,
        control_mask: u32,
        state_mask: u32,
    }

    #[link(name = "dnsapi")]
    unsafe extern "system" {
        fn DnsFlushResolverCache() -> i32;
    }

    #[link(name = "kernel32")]
    unsafe extern "system" {
        fn GetCurrentProcess() -> *mut core::ffi::c_void;
        fn OpenProcess(desired_access: u32, inherit_handle: i32, process_id: u32) -> *mut core::ffi::c_void;
        fn CloseHandle(handle: *mut core::ffi::c_void) -> i32;
        fn SetPriorityClass(process: *mut core::ffi::c_void, priority_class: u32) -> i32;
        fn SetProcessInformation(
            process: *mut core::ffi::c_void,
            process_information_class: i32,
            process_information: *const core::ffi::c_void,
            process_information_size: u32,
        ) -> i32;
        fn SetProcessWorkingSetSize(
            process: *mut core::ffi::c_void,
            minimum_working_set_size: usize,
            maximum_working_set_size: usize,
        ) -> i32;
    }

    pub(super) fn flush_dns() -> Result<bool> {
        let ok = unsafe { DnsFlushResolverCache() != 0 };
        Ok(ok)
    }

    /// Disables Windows 11 EcoQoS / timer coalescing and elevates priority to `ABOVE_NORMAL`
    /// on data-plane sidecar processes (`mihomo.exe`, `xray.exe`) so Intel/AMD hybrid P/E CPUs
    /// never throttle packet forwarding when the GUI window is minimized to the system tray.
    pub(super) fn boost_dataplane(pid: u32) -> bool {
        if pid == 0 {
            return false;
        }
        let handle = unsafe {
            OpenProcess(
                PROCESS_SET_INFORMATION | PROCESS_QUERY_LIMITED_INFORMATION,
                0,
                pid,
            )
        };
        if handle.is_null() {
            return false;
        }
        let state = ProcessPowerThrottlingState {
            version: PROCESS_POWER_THROTTLING_CURRENT_VERSION,
            control_mask: PROCESS_POWER_THROTTLING_EXECUTION_SPEED | PROCESS_POWER_THROTTLING_IGNORE_TIMER_RESOLUTION,
            state_mask: 0,
        };
        let prio_ok = unsafe { SetPriorityClass(handle, ABOVE_NORMAL_PRIORITY_CLASS) != 0 };
        let qos_ok = unsafe {
            SetProcessInformation(
                handle,
                PROCESS_INFORMATION_POWER_THROTTLING,
                (&raw const state).cast(),
                core::mem::size_of::<ProcessPowerThrottlingState>() as u32,
            ) != 0
        };
        unsafe {
            let _ = CloseHandle(handle);
        }
        if prio_ok || qos_ok {
            let mut list = boosted_slot().lock();
            if !list.contains(&pid) {
                list.push(pid);
            }
        }
        prio_ok || qos_ok
    }

    pub(super) fn enter_efficiency() -> bool {
        let current = unsafe { GetCurrentProcess() };
        let state = ProcessPowerThrottlingState {
            version: PROCESS_POWER_THROTTLING_CURRENT_VERSION,
            control_mask: PROCESS_POWER_THROTTLING_EXECUTION_SPEED,
            state_mask: PROCESS_POWER_THROTTLING_EXECUTION_SPEED,
        };
        let _ = unsafe { SetPriorityClass(current, BELOW_NORMAL_PRIORITY_CLASS) };
        let qos_ok = unsafe {
            SetProcessInformation(
                current,
                PROCESS_INFORMATION_POWER_THROTTLING,
                (&raw const state).cast(),
                core::mem::size_of::<ProcessPowerThrottlingState>() as u32,
            ) != 0
        };
        // Trim unused working-set pages immediately when hiding to tray.
        let _ = unsafe { SetProcessWorkingSetSize(current, usize::MAX, usize::MAX) };
        let _ = PROCESS_SET_QUOTA;
        UI_EFFICIENCY_MODE.store(true, Ordering::Release);
        qos_ok
    }

    pub(super) fn exit_efficiency() -> bool {
        let current = unsafe { GetCurrentProcess() };
        let state = ProcessPowerThrottlingState {
            version: PROCESS_POWER_THROTTLING_CURRENT_VERSION,
            control_mask: PROCESS_POWER_THROTTLING_EXECUTION_SPEED,
            state_mask: 0,
        };
        let _ = unsafe { SetPriorityClass(current, NORMAL_PRIORITY_CLASS) };
        let qos_ok = unsafe {
            SetProcessInformation(
                current,
                PROCESS_INFORMATION_POWER_THROTTLING,
                (&raw const state).cast(),
                core::mem::size_of::<ProcessPowerThrottlingState>() as u32,
            ) != 0
        };
        UI_EFFICIENCY_MODE.store(false, Ordering::Release);
        qos_ok
    }

    fn query_exempt_identifiers() -> Vec<String> {
        let sys_root = std::env::var("SystemRoot").unwrap_or_else(|_| r"C:\Windows".to_owned());
        let tool = std::path::PathBuf::from(sys_root)
            .join("System32")
            .join("CheckNetIsolation.exe");
        if !tool.is_file() {
            return Vec::new();
        }
        let Ok(output) = Command::new(tool)
            .args(["LoopbackExempt", "-s"])
            .creation_flags(0x0800_0000)
            .output()
        else {
            return Vec::new();
        };
        let text = String::from_utf8_lossy(&output.stdout).to_ascii_lowercase();
        text.lines()
            .filter_map(|line| {
                let trimmed = line.trim();
                if let Some(rest) = trimmed.strip_prefix("sid:") {
                    Some(rest.trim().to_owned())
                } else {
                    trimmed.strip_prefix("name:").map(|r| r.trim().to_owned())
                }
            })
            .collect()
    }

    pub(super) fn list_uwp() -> Result<Vec<OmniUwpContainer>> {
        let exempted = query_exempt_identifiers();
        let mappings_path =
            r"Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\AppContainer\Mappings";
        let hkcu = RegKey::predef(HKEY_CURRENT_USER);
        let Ok(mappings) = hkcu.open_subkey(mappings_path) else {
            return Ok(Vec::new());
        };
        let mut containers = Vec::new();
        for sid_res in mappings.enum_keys() {
            let Ok(sid) = sid_res else {
                continue;
            };
            if !sid.starts_with("S-1-15-2-") {
                continue;
            }
            let Ok(sub) = mappings.open_subkey(&sid) else {
                continue;
            };
            let moniker: String = sub.get_value("Moniker").unwrap_or_default();
            let display_name: String = sub.get_value("DisplayName").unwrap_or_default();
            if moniker.is_empty() && display_name.is_empty() {
                continue;
            }
            let sid_lower = sid.to_ascii_lowercase();
            let moniker_lower = moniker.to_ascii_lowercase();
            let is_exempt = exempted
                .iter()
                .any(|item| item == &sid_lower || (!moniker_lower.is_empty() && item == &moniker_lower));
            containers.push(OmniUwpContainer {
                sid,
                package_family: if moniker.is_empty() {
                    display_name.clone()
                } else {
                    moniker
                },
                display_name: if display_name.is_empty() || display_name.starts_with("@{") {
                    sub.get_value::<String, _>("Moniker").unwrap_or_default()
                } else {
                    display_name
                },
                loopback_exempt: is_exempt,
            });
        }
        containers.sort_by(|a, b| a.package_family.cmp(&b.package_family));
        Ok(containers)
    }

    pub(super) fn set_uwp_exempt(sid: &str, enable: bool) -> Result<()> {
        let trimmed = sid.trim();
        if !trimmed.starts_with("S-1-15-2-")
            || trimmed.len() > 160
            || !trimmed.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-')
        {
            bail!("UWP_SID_INVALID");
        }
        let sys_root = std::env::var("SystemRoot").unwrap_or_else(|_| r"C:\Windows".to_owned());
        let tool = std::path::PathBuf::from(sys_root)
            .join("System32")
            .join("CheckNetIsolation.exe");
        if !tool.is_file() {
            bail!("CHECKNETISOLATION_NOT_FOUND");
        }
        let action = if enable { "-a" } else { "-d" };
        let status = Command::new(tool)
            .args(["LoopbackExempt", action, &format!("-p={trimmed}")])
            .creation_flags(0x0800_0000)
            .status()
            .context("failed running System32 CheckNetIsolation.exe")?;
        if !status.success() {
            bail!("UWP_LOOPBACK_UPDATE_FAILED");
        }
        Ok(())
    }

    const URL_SCHEMES: [&str; 4] = ["omniproxy", "clash", "clash-verge", "v2rayng"];

    pub(super) fn are_schemes_registered() -> bool {
        let hkcu = RegKey::predef(HKEY_CURRENT_USER);
        let Ok(exe) = std::env::current_exe() else {
            return false;
        };
        let exe_str = exe.to_string_lossy().to_ascii_lowercase();
        hkcu.open_subkey(r"Software\Classes\omniproxy\shell\open\command")
            .and_then(|k| k.get_value::<String, _>(""))
            .is_ok_and(|cmd| cmd.to_ascii_lowercase().contains(&exe_str))
    }

    pub(super) fn register_schemes(enable: bool) -> Result<bool> {
        let hkcu = RegKey::predef(HKEY_CURRENT_USER);
        let (classes, _) = hkcu
            .create_subkey(r"Software\Classes")
            .context("failed opening HKCU\\Software\\Classes")?;
        if !enable {
            for scheme in URL_SCHEMES {
                let _ = classes.delete_subkey_all(scheme);
            }
            return Ok(false);
        }
        let exe = std::env::current_exe().context("failed locating current executable")?;
        let exe_display = exe.display();
        let command_str = format!("\"{exe_display}\" \"%1\"");
        let icon_str = format!("\"{exe_display}\",0");
        for scheme in URL_SCHEMES {
            let (root_key, _) = classes.create_subkey(scheme)?;
            root_key.set_value("", &format!("URL:OmniProxy {scheme} Protocol"))?;
            root_key.set_value("URL Protocol", &"")?;
            let (icon_key, _) = root_key.create_subkey("DefaultIcon")?;
            icon_key.set_value("", &icon_str)?;
            let (cmd_key, _) = root_key.create_subkey(r"shell\open\command")?;
            cmd_key.set_value("", &command_str)?;
        }
        Ok(true)
    }
}

pub(crate) fn flush_windows_dns_cache() -> Result<bool> {
    #[cfg(windows)]
    {
        imp::flush_dns()
    }
    #[cfg(not(windows))]
    {
        Ok(false)
    }
}

pub(crate) fn boost_dataplane_process(pid: u32) -> bool {
    #[cfg(windows)]
    {
        imp::boost_dataplane(pid)
    }
    #[cfg(not(windows))]
    {
        let _ = pid;
        false
    }
}

pub(crate) fn prune_boosted_pids() -> Vec<u32> {
    let mut guard = boosted_slot().lock();
    #[cfg(windows)]
    guard.retain(|&pid| {
        crate::core::process_identity::Process::open(pid)
            .and_then(|p| p.exited(0).map(|exited| !exited))
            .unwrap_or(false)
    });
    guard.clone()
}

pub(crate) fn enter_ui_efficiency_mode() -> bool {
    #[cfg(windows)]
    {
        imp::enter_efficiency()
    }
    #[cfg(not(windows))]
    {
        UI_EFFICIENCY_MODE.store(true, Ordering::Release);
        false
    }
}

pub(crate) fn exit_ui_efficiency_mode() -> bool {
    #[cfg(windows)]
    {
        imp::exit_efficiency()
    }
    #[cfg(not(windows))]
    {
        UI_EFFICIENCY_MODE.store(false, Ordering::Release);
        false
    }
}

pub(crate) fn list_uwp_containers() -> Result<Vec<OmniUwpContainer>> {
    #[cfg(windows)]
    {
        imp::list_uwp()
    }
    #[cfg(not(windows))]
    {
        Ok(Vec::new())
    }
}

pub(crate) fn set_uwp_loopback_exemption(sid: &str, enable: bool) -> Result<()> {
    #[cfg(windows)]
    {
        imp::set_uwp_exempt(sid, enable)
    }
    #[cfg(not(windows))]
    {
        let _ = (sid, enable);
        anyhow::bail!("WINDOWS_ONLY_FEATURE")
    }
}

pub(crate) fn set_windows_url_schemes(enable: bool) -> Result<bool> {
    #[cfg(windows)]
    {
        imp::register_schemes(enable)
    }
    #[cfg(not(windows))]
    {
        let _ = enable;
        Ok(false)
    }
}

fn check_windows_url_schemes() -> bool {
    #[cfg(windows)]
    {
        imp::are_schemes_registered()
    }
    #[cfg(not(windows))]
    {
        false
    }
}

pub(crate) fn record_auto_heal_event(trigger: &str) {
    AUTO_HEAL_COUNT.fetch_add(1, Ordering::Relaxed);
    *LAST_AUTO_HEAL.get_or_init(|| Mutex::new(None)).lock() =
        Some(format!("{trigger}@{}", chrono::Utc::now().format("%H:%M:%S")));
}

pub(crate) async fn get_windows_optimization_status() -> OmniWindowsOptimizationStatus {
    let (worker_pid, rtt_us) = match crate::core::omnicore_bridge::ping_persistent_worker().await {
        Ok((pid, us)) => (Some(pid), us),
        Err(_) => (None, 0),
    };
    let uwp_exempt_count = list_uwp_containers()
        .map(|list| list.into_iter().filter(|c| c.loopback_exempt).count())
        .unwrap_or(0);
    OmniWindowsOptimizationStatus {
        is_windows: cfg!(windows),
        persistent_worker_pid: worker_pid,
        ipc_roundtrip_us: rtt_us,
        ui_efficiency_mode: is_ui_efficiency_mode(),
        boosted_dataplane_pids: prune_boosted_pids(),
        tun_stack_mode: if cfg!(windows) {
            "mixed (system-tcp + gvisor-udp + endpoint-independent-nat)".to_owned()
        } else {
            "gvisor".to_owned()
        },
        webview2_crash_recovery: cfg!(any(windows, target_os = "macos")),
        uwp_exempt_count,
        auto_heal_count: AUTO_HEAL_COUNT.load(Ordering::Relaxed),
        last_auto_heal_trigger: LAST_AUTO_HEAL
            .get_or_init(|| Mutex::new(None))
            .lock()
            .clone(),
        url_schemes_registered: check_windows_url_schemes(),
    }
}

#[cfg(test)]
mod tests {
    use super::{
        enter_ui_efficiency_mode, exit_ui_efficiency_mode, flush_windows_dns_cache, is_ui_efficiency_mode,
        list_uwp_containers,
    };

    #[test]
    fn windows_dns_flush_ecoqos_toggle_and_uwp_enumeration_succeed_cleanly() -> anyhow::Result<()> {
        let flushed = flush_windows_dns_cache()?;
        if cfg!(windows) {
            assert!(flushed);
        }
        let _ = enter_ui_efficiency_mode();
        assert!(is_ui_efficiency_mode());
        let _ = exit_ui_efficiency_mode();
        assert!(!is_ui_efficiency_mode());

        let containers = list_uwp_containers()?;
        let _ = containers.len();
        Ok(())
    }
}
