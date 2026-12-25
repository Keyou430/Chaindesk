use anyhow::Result;
use serde::{Deserialize, Serialize};
use std::{
    path::PathBuf,
    sync::atomic::{AtomicBool, AtomicU32, Ordering},
};

#[cfg(windows)]
use parking_lot::Mutex;

pub const SERVICE_NAME: &str = "OmniProxyService";
pub const SERVICE_PIPE_NAME: &str = r"\\.\pipe\omniproxy-tun-service-v1";
pub const SERVICE_PROTOCOL_VERSION: u32 = 1;

static SERVICE_READY: AtomicBool = AtomicBool::new(false);
static HOSTING_CORE: AtomicBool = AtomicBool::new(false);
static HOSTED_CORE_PID: AtomicU32 = AtomicU32::new(0);

#[cfg(windows)]
static HOSTED_STAGED_CONFIG: Mutex<Option<PathBuf>> = Mutex::new(None);

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniTunServiceStatus {
    pub supported: bool,
    pub installed: bool,
    pub running: bool,
    pub core_running: bool,
    #[serde(default)]
    pub core_pid: Option<u32>,
    pub is_admin: bool,
    pub tun_ready: bool,
    #[serde(default)]
    pub version: Option<String>,
    #[serde(default)]
    pub service_exe_path: Option<String>,
    #[serde(default)]
    pub detail: Option<String>,
}

#[derive(Debug, Clone)]
pub(crate) struct ServiceCoreStart {
    pub pid: u32,
    pub staged_config_path: PathBuf,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct IpcRequest<'a> {
    action: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    token: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    owner_pid: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    config_yaml: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    controller_port: Option<u16>,
    #[serde(skip_serializing_if = "Option::is_none")]
    controller_secret: Option<&'a str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    mixed_port: Option<u16>,
    #[serde(skip_serializing_if = "Option::is_none")]
    exclude_pids: Option<&'a [u32]>,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase")]
struct IpcResponse {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    error: Option<String>,
    #[serde(default)]
    error_code: Option<String>,
    #[serde(default)]
    version: Option<String>,
    #[serde(default)]
    protocol_version: Option<u32>,
    #[serde(default)]
    core_running: bool,
    #[serde(default)]
    core_pid: Option<u32>,
    #[serde(default)]
    staged_config_path: Option<String>,
    #[serde(default)]
    stopped_services: Vec<String>,
    #[serde(default)]
    killed_processes: Vec<String>,
}

#[derive(Debug, Clone, Default)]
pub(crate) struct ServiceConflictCleanupResult {
    pub supported_by_service: bool,
    pub stopped_services: Vec<String>,
    pub killed_processes: Vec<String>,
}

pub(crate) fn service_supports_conflict_cleanup(status: &OmniTunServiceStatus) -> bool {
    status.running && status.version.as_deref().is_some_and(|v| v != "1.0.0")
}

pub(crate) fn is_service_ready_cached() -> bool {
    SERVICE_READY.load(Ordering::Acquire)
}

pub(crate) fn is_hosting_core() -> bool {
    HOSTING_CORE.load(Ordering::Acquire)
}

pub(crate) fn hosted_core_pid() -> Option<u32> {
    let pid = HOSTED_CORE_PID.load(Ordering::Acquire);
    (pid != 0).then_some(pid)
}

pub(crate) fn clear_hosted_core_state() {
    HOSTING_CORE.store(false, Ordering::Release);
    HOSTED_CORE_PID.store(0, Ordering::Release);
    #[cfg(windows)]
    {
        *HOSTED_STAGED_CONFIG.lock() = None;
    }
}

#[cfg(test)]
pub(crate) fn set_service_ready_for_test(ready: bool) {
    SERVICE_READY.store(ready, Ordering::Release);
}

#[cfg(windows)]
mod imp {
    use super::{
        HOSTED_CORE_PID, HOSTED_STAGED_CONFIG, HOSTING_CORE, IpcRequest, IpcResponse, OmniTunServiceStatus,
        SERVICE_NAME, SERVICE_PIPE_NAME, SERVICE_PROTOCOL_VERSION, SERVICE_READY, ServiceCoreStart,
        clear_hosted_core_state,
    };
    use anyhow::{Context as _, Result, bail};
    use clash_verge_service_ipc::OwnerIdentity;
    use std::{
        fs::File,
        io::{BufRead as _, BufReader, Write as _},
        os::windows::{
            ffi::OsStrExt as _,
            io::FromRawHandle as _,
            process::CommandExt as _,
        },
        path::{Path, PathBuf},
        process::Command,
        sync::atomic::Ordering,
        time::{Duration, Instant},
    };
    use windows_service::{
        service::{ServiceAccess, ServiceState},
        service_manager::{ServiceManager, ServiceManagerAccess},
    };
    use windows_sys::Win32::{
        Foundation::{ERROR_FILE_NOT_FOUND, ERROR_PIPE_BUSY, GENERIC_READ, GENERIC_WRITE, GetLastError, INVALID_HANDLE_VALUE},
        Storage::FileSystem::{CreateFileW, FILE_ATTRIBUTE_NORMAL, OPEN_EXISTING},
        System::Pipes::WaitNamedPipeW,
    };

    const CREATE_NO_WINDOW: u32 = 0x0800_0000;

    fn install_dir() -> PathBuf {
        let base = std::env::var_os("ProgramData")
            .filter(|val| !val.is_empty())
            .map(PathBuf::from)
            .unwrap_or_else(|| PathBuf::from(r"C:\ProgramData"));
        base.join("OmniProxy").join("service")
    }

    fn installed_service_exe() -> PathBuf {
        install_dir().join("omniproxy-service.exe")
    }

    fn client_token_path() -> PathBuf {
        install_dir().join("client-token.txt")
    }

    fn read_client_token() -> Result<String> {
        let path = client_token_path();
        let raw = std::fs::read_to_string(&path)
            .with_context(|| format!("failed to read service client token at {}", path.display()))?;
        let token = raw.trim().to_owned();
        if token.len() < 32 {
            bail!("SERVICE_CLIENT_TOKEN_INVALID");
        }
        Ok(token)
    }

    fn open_pipe_file(pipe_name: &str, timeout_ms: u32) -> Result<File> {
        let wide: Vec<u16> = std::ffi::OsStr::new(pipe_name).encode_wide().chain(Some(0)).collect();
        let mut last_err = 0_u32;
        for attempt in 0..3 {
            let handle = unsafe {
                CreateFileW(
                    wide.as_ptr(),
                    GENERIC_READ | GENERIC_WRITE,
                    0,
                    std::ptr::null(),
                    OPEN_EXISTING,
                    FILE_ATTRIBUTE_NORMAL,
                    std::ptr::null_mut(),
                )
            };
            if handle != INVALID_HANDLE_VALUE {
                return Ok(unsafe { File::from_raw_handle(handle) });
            }
            last_err = unsafe { GetLastError() };
            if last_err == ERROR_PIPE_BUSY && attempt < 2 {
                unsafe {
                    let _ = WaitNamedPipeW(wide.as_ptr(), timeout_ms);
                }
                continue;
            }
            break;
        }
        if last_err == ERROR_FILE_NOT_FOUND {
            bail!("SERVICE_PIPE_NOT_FOUND");
        }
        Err(std::io::Error::from_raw_os_error(last_err.cast_signed()))
            .context("failed to connect to OmniProxyService named pipe")
    }

    fn send_ipc(request: &IpcRequest<'_>, timeout_ms: u32) -> Result<IpcResponse> {
        let mut file = open_pipe_file(SERVICE_PIPE_NAME, timeout_ms)?;
        let mut payload = serde_json::to_vec(request)?;
        payload.push(b'\n');
        file.write_all(&payload)?;
        file.flush()?;

        let mut reader = BufReader::new(file);
        let mut line = String::new();
        let n = reader.read_line(&mut line)?;
        if n == 0 {
            bail!("SERVICE_PIPE_CLOSED");
        }
        let resp: IpcResponse = serde_json::from_str(&line).context("invalid JSON response from OmniProxyService")?;
        Ok(resp)
    }

    fn query_scm_state() -> (bool, bool, Option<String>, Option<String>) {
        let Ok(manager) = ServiceManager::local_computer(None::<&str>, ServiceManagerAccess::CONNECT) else {
            return (false, false, None, Some("无法连接到 Windows 服务管理器".to_owned()));
        };
        let Ok(service) = manager.open_service(SERVICE_NAME, ServiceAccess::QUERY_STATUS | ServiceAccess::QUERY_CONFIG)
        else {
            return (false, false, None, None);
        };
        let exe_path = service
            .query_config()
            .ok()
            .map(|cfg| cfg.executable_path.to_string_lossy().into_owned());
        let running = service
            .query_status()
            .is_ok_and(|st| st.current_state == ServiceState::Running);
        (true, running, exe_path, None)
    }

    pub(super) fn query_status_sync() -> OmniTunServiceStatus {
        let is_admin = crate::core::runstate::RUN_STATE.state().is_admin;
        let (installed, scm_running, exe_path, scm_detail) = query_scm_state();

        let mut running = false;
        let mut core_running = false;
        let mut core_pid = None;
        let mut version = None;
        let mut detail = scm_detail;

        if installed && scm_running {
            match send_ipc(
                &IpcRequest {
                    action: "ping",
                    token: None,
                    owner_pid: None,
                    config_yaml: None,
                    controller_port: None,
                    controller_secret: None,
                    mixed_port: None,
                    exclude_pids: None,
                },
                1500,
            ) {
                Ok(resp) if resp.ok && resp.protocol_version == Some(SERVICE_PROTOCOL_VERSION) => {
                    running = true;
                    core_running = resp.core_running;
                    core_pid = resp.core_pid.filter(|&p| p != 0);
                    version = resp.version;
                }
                Ok(resp) => {
                    detail = Some(
                        resp.error
                            .unwrap_or_else(|| "OmniProxyService 协议版本不匹配，请点击修复/重装".to_owned()),
                    );
                }
                Err(err) => {
                    detail = Some(format!("OmniProxyService 管道未就绪: {err:#}"));
                }
            }
        } else if installed && !scm_running && detail.is_none() {
            detail = Some("OmniProxyService 已安装但未运行，可点击「安装/修复」重新启动".to_owned());
        }

        let ready = installed && running;
        SERVICE_READY.store(ready, Ordering::Release);

        OmniTunServiceStatus {
            supported: true,
            installed,
            running,
            core_running,
            core_pid,
            is_admin,
            tun_ready: is_admin || ready,
            version,
            service_exe_path: exe_path,
            detail,
        }
    }

    fn locate_bundled_service_exe() -> Result<PathBuf> {
        let mut candidates = Vec::new();
        if let Ok(paths) = crate::utils::portable::paths() {
            candidates.push(paths.root.join("resources").join("omniproxy-service.exe"));
        }
        if let Ok(exe) = std::env::current_exe()
            && let Some(dir) = exe.parent()
        {
            candidates.push(dir.join("resources").join("omniproxy-service.exe"));
            candidates.push(dir.join("omniproxy-service.exe"));
        }
        #[cfg(debug_assertions)]
        candidates.push(
            PathBuf::from(env!("CARGO_MANIFEST_DIR"))
                .join("resources")
                .join("omniproxy-service.exe"),
        );
        candidates
            .into_iter()
            .find(|p| p.is_file())
            .context("OMNIPROXY_SERVICE_BINARY_NOT_FOUND")
    }

    fn run_service_cli(exe: &Path, args: &[String], is_admin: bool, error_log_path: Option<&Path>) -> Result<()> {
        let format_failure = |prefix: String| -> String {
            if let Some(log_path) = error_log_path
                && let Ok(detail) = std::fs::read_to_string(log_path)
            {
                let trimmed = detail.trim();
                let _ = std::fs::remove_file(log_path);
                if !trimmed.is_empty() {
                    return format!("{prefix}: {trimmed}");
                }
            }
            if let Some(log_path) = error_log_path {
                let _ = std::fs::remove_file(log_path);
            }
            prefix
        };

        if is_admin {
            let status = Command::new(exe)
                .args(args)
                .creation_flags(CREATE_NO_WINDOW)
                .status()
                .with_context(|| format!("failed to run {}", exe.display()))?;
            if !status.success() {
                bail!("{}", format_failure(format!("omniproxy-service exited with code {:?}", status.code())));
            }
            if let Some(log_path) = error_log_path {
                let _ = std::fs::remove_file(log_path);
            }
            return Ok(());
        }

        let mut cmd = runas::Command::new(exe);
        for arg in args {
            cmd.arg(arg);
        }
        let status = cmd
            .show(false)
            .status()
            .context("UAC 提权请求被取消或启动失败")?;
        if !status.success() {
            bail!("{}", format_failure(format!("管理员操作失败，退出码 {:?}", status.code())));
        }
        if let Some(log_path) = error_log_path {
            let _ = std::fs::remove_file(log_path);
        }
        Ok(())
    }

    pub(super) fn install_service_sync() -> Result<OmniTunServiceStatus> {
        let source_dir = crate::utils::portable::paths()?.root.clone();
        let OwnerIdentity::Windows { sid } = crate::core::owner_identity::current_owner_identity()? else {
            bail!("UNSUPPORTED_OWNER_IDENTITY");
        };
        let exe = locate_bundled_service_exe()?;
        let is_admin = crate::core::runstate::RUN_STATE.state().is_admin;
        let error_log = std::env::temp_dir().join(format!("omniproxy-svc-install-{}.log", std::process::id()));
        let args = vec![
            "install".to_owned(),
            "--source-dir".to_owned(),
            source_dir.to_string_lossy().into_owned(),
            "--owner-sid".to_owned(),
            sid,
            "--error-log".to_owned(),
            error_log.to_string_lossy().into_owned(),
        ];
        run_service_cli(&exe, &args, is_admin, Some(&error_log))?;

        let deadline = Instant::now() + Duration::from_secs(5);
        loop {
            let status = query_status_sync();
            if status.installed && status.running {
                return Ok(status);
            }
            if Instant::now() >= deadline {
                return Ok(status);
            }
            std::thread::sleep(Duration::from_millis(250));
        }
    }

    pub(super) fn uninstall_service_sync() -> Result<OmniTunServiceStatus> {
        let installed = installed_service_exe();
        let exe = if installed.is_file() {
            installed
        } else {
            locate_bundled_service_exe()?
        };
        let is_admin = crate::core::runstate::RUN_STATE.state().is_admin;
        let error_log = std::env::temp_dir().join(format!("omniproxy-svc-uninstall-{}.log", std::process::id()));
        let args = vec![
            "uninstall".to_owned(),
            "--error-log".to_owned(),
            error_log.to_string_lossy().into_owned(),
        ];
        run_service_cli(&exe, &args, is_admin, Some(&error_log))?;

        SERVICE_READY.store(false, Ordering::Release);
        clear_hosted_core_state();

        let deadline = Instant::now() + Duration::from_secs(3);
        loop {
            let status = query_status_sync();
            if !status.installed {
                return Ok(status);
            }
            if Instant::now() >= deadline {
                return Ok(status);
            }
            std::thread::sleep(Duration::from_millis(200));
        }
    }

    pub(super) fn start_core_sync(
        yaml: &str,
        controller_port: u16,
        controller_secret: &str,
        mixed_port: u16,
    ) -> Result<ServiceCoreStart> {
        let token = read_client_token()?;
        let resp = send_ipc(
            &IpcRequest {
                action: "start",
                token: Some(&token),
                owner_pid: Some(std::process::id()),
                config_yaml: Some(yaml),
                controller_port: Some(controller_port),
                controller_secret: Some(controller_secret),
                mixed_port: Some(mixed_port),
                exclude_pids: None,
            },
            3000,
        )?;
        if !resp.ok {
            let code = resp.error_code.unwrap_or_else(|| "SERVICE_START_FAILED".to_owned());
            let msg = resp.error.unwrap_or_else(|| "unknown service error".to_owned());
            bail!("{code}: {msg}");
        }
        let pid = resp.core_pid.filter(|&p| p != 0).context("SERVICE_CORE_PID_MISSING")?;
        let staged = PathBuf::from(
            resp.staged_config_path
                .filter(|s| !s.is_empty())
                .context("SERVICE_STAGED_CONFIG_MISSING")?,
        );
        HOSTING_CORE.store(true, Ordering::Release);
        HOSTED_CORE_PID.store(pid, Ordering::Release);
        *HOSTED_STAGED_CONFIG.lock() = Some(staged.clone());
        Ok(ServiceCoreStart {
            pid,
            staged_config_path: staged,
        })
    }

    pub(super) fn stage_config_sync(yaml: &str) -> Result<PathBuf> {
        let token = read_client_token()?;
        let resp = send_ipc(
            &IpcRequest {
                action: "stage",
                token: Some(&token),
                owner_pid: None,
                config_yaml: Some(yaml),
                controller_port: None,
                controller_secret: None,
                mixed_port: None,
                exclude_pids: None,
            },
            3000,
        )?;
        if !resp.ok {
            let code = resp.error_code.unwrap_or_else(|| "SERVICE_STAGE_FAILED".to_owned());
            let msg = resp.error.unwrap_or_else(|| "unknown service error".to_owned());
            bail!("{code}: {msg}");
        }
        let staged = PathBuf::from(
            resp.staged_config_path
                .filter(|s| !s.is_empty())
                .context("SERVICE_STAGED_CONFIG_MISSING")?,
        );
        *HOSTED_STAGED_CONFIG.lock() = Some(staged.clone());
        Ok(staged)
    }

    pub(super) fn stop_core_sync() -> Result<()> {
        let token = match read_client_token() {
            Ok(t) => t,
            Err(_) => {
                clear_hosted_core_state();
                return Ok(());
            }
        };
        let result = send_ipc(
            &IpcRequest {
                action: "stop",
                token: Some(&token),
                owner_pid: None,
                config_yaml: None,
                controller_port: None,
                controller_secret: None,
                mixed_port: None,
                exclude_pids: None,
            },
            3000,
        );
        clear_hosted_core_state();
        match result {
            Ok(resp) if resp.ok => Ok(()),
            Ok(resp) => {
                let code = resp.error_code.unwrap_or_else(|| "SERVICE_STOP_FAILED".to_owned());
                let msg = resp.error.unwrap_or_else(|| "unknown service error".to_owned());
                bail!("{code}: {msg}");
            }
            Err(err) if err.to_string().contains("SERVICE_PIPE_NOT_FOUND") => Ok(()),
            Err(err) => Err(err),
        }
    }

    pub(super) fn check_hosted_core_alive_sync(expected_pid: u32) -> bool {
        matches!(
            send_ipc(
                &IpcRequest {
                    action: "ping",
                    token: None,
                    owner_pid: None,
                    config_yaml: None,
                    controller_port: None,
                    controller_secret: None,
                    mixed_port: None,
                    exclude_pids: None,
                },
                1500,
            ),
            Ok(resp) if resp.ok && resp.core_running && resp.core_pid == Some(expected_pid)
        )
    }

    pub(super) fn cleanup_conflicts_sync(exclude_pids: &[u32]) -> Result<super::ServiceConflictCleanupResult> {
        let token = read_client_token()?;
        let resp = send_ipc(
            &IpcRequest {
                action: "cleanup_conflicts",
                token: Some(&token),
                owner_pid: None,
                config_yaml: None,
                controller_port: None,
                controller_secret: None,
                mixed_port: None,
                exclude_pids: Some(exclude_pids),
            },
            10_000,
        )?;
        if !resp.ok {
            if resp.error_code.as_deref() == Some("UNKNOWN_ACTION") {
                return Ok(super::ServiceConflictCleanupResult {
                    supported_by_service: false,
                    stopped_services: Vec::new(),
                    killed_processes: Vec::new(),
                });
            }
            let code = resp.error_code.unwrap_or_else(|| "SERVICE_CLEANUP_FAILED".to_owned());
            let msg = resp.error.unwrap_or_else(|| "unknown service error".to_owned());
            bail!("{code}: {msg}");
        }
        Ok(super::ServiceConflictCleanupResult {
            supported_by_service: true,
            stopped_services: resp.stopped_services,
            killed_processes: resp.killed_processes,
        })
    }
}

pub(crate) fn query_status() -> OmniTunServiceStatus {
    #[cfg(windows)]
    {
        imp::query_status_sync()
    }
    #[cfg(not(windows))]
    {
        let is_root = unsafe { libc::geteuid() == 0 };
        OmniTunServiceStatus {
            supported: false,
            installed: false,
            running: false,
            core_running: false,
            core_pid: None,
            is_admin: is_root,
            tun_ready: is_root,
            version: None,
            service_exe_path: None,
            detail: Some("当前平台不使用 Windows 后台 TUN 服务".to_owned()),
        }
    }
}

pub(crate) async fn query_status_async() -> OmniTunServiceStatus {
    tokio::task::spawn_blocking(query_status)
        .await
        .unwrap_or_else(|_| OmniTunServiceStatus {
            supported: cfg!(windows),
            installed: false,
            running: false,
            core_running: false,
            core_pid: None,
            is_admin: false,
            tun_ready: false,
            version: None,
            service_exe_path: None,
            detail: Some("查询服务状态任务异常退出".to_owned()),
        })
}

pub(crate) async fn refresh_service_ready() -> bool {
    let status = query_status_async().await;
    status.installed && status.running
}

pub(crate) async fn install_service() -> Result<OmniTunServiceStatus> {
    #[cfg(windows)]
    {
        tokio::task::spawn_blocking(imp::install_service_sync).await?
    }
    #[cfg(not(windows))]
    {
        anyhow::bail!("OMNIPROXY_SERVICE_UNSUPPORTED")
    }
}

pub(crate) async fn uninstall_service() -> Result<OmniTunServiceStatus> {
    #[cfg(windows)]
    {
        let _ = stop_core().await;
        tokio::task::spawn_blocking(imp::uninstall_service_sync).await?
    }
    #[cfg(not(windows))]
    {
        anyhow::bail!("OMNIPROXY_SERVICE_UNSUPPORTED")
    }
}

pub(crate) async fn start_core(
    yaml: &str,
    controller_port: u16,
    controller_secret: &str,
    mixed_port: u16,
) -> Result<ServiceCoreStart> {
    #[cfg(windows)]
    {
        let yaml_owned = yaml.to_owned();
        let secret_owned = controller_secret.to_owned();
        tokio::task::spawn_blocking(move || {
            imp::start_core_sync(&yaml_owned, controller_port, &secret_owned, mixed_port)
        })
        .await?
    }
    #[cfg(not(windows))]
    {
        let _ = (yaml, controller_port, controller_secret, mixed_port);
        anyhow::bail!("OMNIPROXY_SERVICE_UNSUPPORTED")
    }
}

pub(crate) async fn stage_config(yaml: &str) -> Result<PathBuf> {
    #[cfg(windows)]
    {
        let yaml_owned = yaml.to_owned();
        tokio::task::spawn_blocking(move || imp::stage_config_sync(&yaml_owned)).await?
    }
    #[cfg(not(windows))]
    {
        let _ = yaml;
        anyhow::bail!("OMNIPROXY_SERVICE_UNSUPPORTED")
    }
}

pub(crate) async fn stop_core() -> Result<()> {
    #[cfg(windows)]
    {
        tokio::task::spawn_blocking(imp::stop_core_sync).await?
    }
    #[cfg(not(windows))]
    {
        Ok(())
    }
}

pub(crate) async fn check_hosted_core_alive(expected_pid: u32) -> bool {
    #[cfg(windows)]
    {
        tokio::task::spawn_blocking(move || imp::check_hosted_core_alive_sync(expected_pid))
            .await
            .unwrap_or(false)
    }
    #[cfg(not(windows))]
    {
        let _ = expected_pid;
        false
    }
}

pub(crate) async fn cleanup_conflicts(exclude_pids: Vec<u32>) -> Result<ServiceConflictCleanupResult> {
    #[cfg(windows)]
    {
        tokio::task::spawn_blocking(move || imp::cleanup_conflicts_sync(&exclude_pids)).await?
    }
    #[cfg(not(windows))]
    {
        let _ = exclude_pids;
        Ok(ServiceConflictCleanupResult::default())
    }
}

#[cfg(test)]
mod tests {
    use super::{
        HOSTED_CORE_PID, HOSTING_CORE, IpcRequest, IpcResponse, SERVICE_PROTOCOL_VERSION, clear_hosted_core_state,
        hosted_core_pid, is_hosting_core, is_service_ready_cached, set_service_ready_for_test,
    };
    use std::sync::atomic::Ordering;

    #[test]
    fn ipc_serde_and_state_helpers_roundtrip() -> anyhow::Result<()> {
        let req = IpcRequest {
            action: "start",
            token: Some("abc"),
            owner_pid: Some(42),
            config_yaml: Some("mixed-port: 7897"),
            controller_port: Some(19090),
            controller_secret: Some("0123456789abcdef"),
            mixed_port: Some(7897),
            exclude_pids: None,
        };
        let encoded = serde_json::to_string(&req)?;
        assert!(encoded.contains("\"action\":\"start\""));
        assert!(encoded.contains("\"ownerPid\":42"));
        assert!(encoded.contains("\"configYaml\":\"mixed-port: 7897\""));

        let resp: IpcResponse = serde_json::from_str(
            r#"{"ok":true,"version":"1.0.0","protocolVersion":1,"coreRunning":true,"corePid":999,"stagedConfigPath":"C:\\ProgramData\\OmniProxy\\service\\runtime\\config.yaml"}"#,
        )?;
        assert!(resp.ok);
        assert_eq!(resp.protocol_version, Some(SERVICE_PROTOCOL_VERSION));
        assert!(resp.core_running);
        assert_eq!(resp.core_pid, Some(999));

        set_service_ready_for_test(true);
        assert!(is_service_ready_cached());
        set_service_ready_for_test(false);
        assert!(!is_service_ready_cached());

        HOSTING_CORE.store(true, Ordering::Release);
        HOSTED_CORE_PID.store(1234, Ordering::Release);
        assert!(is_hosting_core());
        assert_eq!(hosted_core_pid(), Some(1234));
        clear_hosted_core_state();
        assert!(!is_hosting_core());
        assert_eq!(hosted_core_pid(), None);
        Ok(())
    }
}
