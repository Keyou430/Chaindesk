use anyhow::{Context as _, Result, bail};
use base64::Engine as _;
use parking_lot::Mutex;
use serde::{Deserialize, Serialize, de::DeserializeOwned};
use std::{
    collections::HashMap,
    io::{BufRead as _, BufReader as StdBufReader, Write as _},
    path::PathBuf,
    process::{Child as StdChild, Command as StdCommand, Stdio},
    sync::{
        Arc, OnceLock,
        atomic::{AtomicU64, Ordering},
        mpsc::{self, SyncSender, TrySendError},
    },
    time::{Duration, Instant},
};
#[cfg(windows)]
use std::os::windows::{io::OwnedHandle, process::CommandExt as _};
use tokio::{
    io::{AsyncReadExt as _, AsyncWriteExt as _},
    process::Command,
    sync::oneshot,
};

pub(crate) const BUNDLED_RULE_VERSION: &str =
    "meta-rules-dat-19f81c0fda5b505c0b186bcbc67cc5f8226aafd3";

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniNode {
    pub id: String,
    pub name: String,
    pub protocol: String,
    pub server: String,
    pub port: i32,
    pub options: std::collections::HashMap<String, crate::ipc::JsonValue>,
    pub rejection: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub engine_hint: Option<String>,
    #[serde(default)]
    pub declared_insecure_tls: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniImportResult {
    pub capability_version: i32,
    #[serde(default)]
    pub format: Option<String>,
    pub nodes: Vec<OmniNode>,
    pub duplicates: i32,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSubscriptionMetadata {
    pub upload_bytes: i64,
    pub download_bytes: i64,
    pub total_bytes: i64,
    pub remaining_bytes: i64,
    #[serde(default)]
    pub expire_unix: Option<i64>,
    #[serde(default)]
    pub update_interval_hours: Option<i32>,
    #[serde(default)]
    pub title: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniRemoteImportResult {
    pub capability_version: i32,
    #[serde(default)]
    pub format: Option<String>,
    pub nodes: Vec<OmniNode>,
    pub duplicates: i32,
    pub metadata: OmniSubscriptionMetadata,
    pub flattened_providers: i32,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniNodeDelayResult {
    pub node_id: String,
    pub name: String,
    pub delay_ms: i64,
    pub healthy: bool,
    #[serde(default)]
    pub error_code: Option<String>,
}

#[derive(Debug, Clone, Copy, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniEnhanceOptions {
    pub require_fixed_exit: bool,
    pub allow_udp: bool,
    pub allow_split_direct: bool,
    #[serde(default)]
    pub allow_insecure_tls: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniEnhanceResult {
    pub enhanced_json: String,
    pub logs: Vec<(String, String)>,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniAntiDpiConfig {
    pub enable_fragment: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fragment_packets: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fragment_length: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fragment_delay: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub fragment_max_split: Option<String>,
    pub enable_noise: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub noise_rand: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub noise_delay: Option<String>,
    pub enable_mux: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub mux_concurrency: Option<i32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub xudp_concurrency: Option<i32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub browser_dialer: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniExitEndpoint {
    pub host: String,
    pub port: i32,
    pub username: String,
    pub password: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniBridgeCredentials {
    pub host: String,
    pub port: i32,
    pub username: String,
    pub password: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniCompileInput {
    pub topology: String,
    pub hops: Vec<OmniNode>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub exit: Option<OmniExitEndpoint>,
    pub preset: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rule_version: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub anti_dpi: Option<OmniAntiDpiConfig>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bridge: Option<OmniBridgeCredentials>,
    #[serde(default)]
    pub prefer_xray_direct: bool,
    #[serde(default)]
    pub enable_udp: bool,
    #[serde(default)]
    pub block_quic: bool,
    #[serde(default)]
    pub allow_insecure_tls: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniCompileResult {
    pub engine_mode: String,
    #[serde(default)]
    pub mihomo_config: String,
    #[serde(default)]
    pub xray_config: String,
    pub primary_group: String,
    pub entry_node_name: String,
    pub capability_version: i32,
    #[serde(default)]
    pub xray_hop_count: usize,
}

impl OmniCompileResult {
    pub fn xray_hops<'a>(&self, hops: &'a [OmniNode]) -> Result<&'a [OmniNode]> {
        // 节点分工由 Go 编译器唯一决定，Rust 只校验边界，避免后续节点被两次串联。
        if self.engine_mode != "hybrid_xray_mihomo" || self.xray_hop_count == 0 || self.xray_hop_count > hops.len() {
            bail!("OMNICORE_XRAY_PLAN_INVALID");
        }
        Ok(&hops[..self.xray_hop_count])
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniUnlockResult {
    pub service: String,
    pub category: String,
    pub status: String,
    #[serde(default)]
    pub region: Option<String>,
    pub latency_ms: i64,
    #[serde(default)]
    pub detail: Option<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize, specta::Type)]
#[serde(rename_all = "camelCase")]
pub struct OmniSyncPayload {
    pub schema_version: i32,
    #[serde(default)]
    pub exported_at: String,
    pub mode: String,
    pub preset: String,
    #[serde(default)]
    pub selected_hops: Vec<String>,
    #[serde(default)]
    pub nodes: Vec<OmniNode>,
    #[serde(default)]
    pub exit_host: String,
    #[serde(default)]
    pub exit_port: i32,
    #[serde(default)]
    pub exit_username: String,
    #[serde(default)]
    pub exit_password: String,
    #[serde(default)]
    pub expected_ipv4: String,
    #[serde(default)]
    pub anti_dpi: Option<OmniAntiDpiConfig>,
    #[serde(default)]
    pub per_app_mode: String,
    #[serde(default)]
    pub per_app_packages: Vec<String>,
    #[serde(default)]
    pub enable_udp: bool,
    #[serde(default)]
    pub allow_insecure_tls: bool,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ErrorEnvelope {
    error_code: Option<String>,
}

pub(crate) fn locate_cli_binary() -> Result<PathBuf> {
    if let Ok(explicit) = std::env::var("OMNICORE_CLI_PATH") {
        let path = PathBuf::from(explicit);
        if path.is_file() {
            return Ok(path);
        }
    }
    let exe_name = if cfg!(windows) { "omnicore-cli.exe" } else { "omnicore-cli" };
    if let Ok(current_exe) = std::env::current_exe()
        && let Some(dir) = current_exe.parent()
    {
        for candidate in [
            dir.join("resources").join(exe_name),
            dir.join(exe_name),
        ] {
            if candidate.is_file() {
                return Ok(candidate);
            }
        }
    }
    #[cfg(debug_assertions)]
    {
        let workspace_candidate = PathBuf::from(env!("CARGO_MANIFEST_DIR"))
            .join("resources")
            .join(exe_name);
        if workspace_candidate.is_file() {
            return Ok(workspace_candidate);
        }
    }
    bail!("OMNICORE_CLI_NOT_FOUND")
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct WorkerRpcRequest<'a> {
    id: u64,
    cmd: &'a str,
    #[serde(skip_serializing_if = "Option::is_none")]
    payload: Option<&'a serde_json::value::RawValue>,
    #[serde(skip_serializing_if = "Option::is_none")]
    raw_base64: Option<String>,
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct WorkerRpcResponse {
    id: u64,
    ok: bool,
    #[serde(default)]
    result: serde_json::Value,
    #[serde(default)]
    error_code: Option<String>,
}

#[derive(Deserialize)]
struct WorkerPingResp {
    pid: u32,
}

type PendingMap = Arc<Mutex<HashMap<u64, oneshot::Sender<Result<serde_json::Value>>>>>;

const DEFAULT_BUDGET: Duration = Duration::from_secs(25);
const IPC_GRACE: Duration = Duration::from_secs(3);
const MAX_WORKER_REQUESTS: usize = 8;

enum WorkerWrite {
    Request(u64, Vec<u8>),
    Cancel(u64),
}

struct PendingRpc {
    id: u64,
    pending: PendingMap,
    writer: SyncSender<WorkerWrite>,
}

impl Drop for PendingRpc {
    fn drop(&mut self) {
        // 正常响应由读线程先移除。超时和上层取消只清理原进程里的请求，绝不阻塞调用方。
        if self.pending.lock().remove(&self.id).is_some() {
            let _ = self.writer.try_send(WorkerWrite::Cancel(self.id));
        }
    }
}

struct OmniCoreWorker {
    child: StdChild,
    writer: SyncSender<WorkerWrite>,
    pending: PendingMap,
    #[cfg(windows)]
    _job: Option<OwnedHandle>,
}

static NEXT_RPC_ID: AtomicU64 = AtomicU64::new(1);
static WORKER_SLOT: OnceLock<Mutex<Option<OmniCoreWorker>>> = OnceLock::new();

fn worker_slot() -> &'static Mutex<Option<OmniCoreWorker>> {
    WORKER_SLOT.get_or_init(|| Mutex::new(None))
}

impl OmniCoreWorker {
    fn spawn_new() -> Result<Self> {
        let cli_path = locate_cli_binary()?;
        let mut cmd = StdCommand::new(&cli_path);
        cmd.arg("serve-stdio")
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::null());

        #[cfg(windows)]
        cmd.creation_flags(0x0800_0000); // CREATE_NO_WINDOW

        let mut child = cmd.spawn().context("failed to spawn persistent omnicore-cli worker")?;
        #[cfg(windows)]
        let job = crate::core::manager::create_and_assign_sidecar_job(child.id()).ok();

        let mut stdin = child.stdin.take().context("worker stdin unavailable")?;
        let stdout = child.stdout.take().context("worker stdout unavailable")?;
        let pending: PendingMap = Arc::new(Mutex::new(HashMap::new()));
        let reader_pending = Arc::clone(&pending);
        let writer_pending = Arc::clone(&pending);
        // 管道写满时只阻塞专用写线程。队列为每个在途请求预留一条取消消息的空间。
        let (writer, writes) = mpsc::sync_channel(MAX_WORKER_REQUESTS * 2);
        std::thread::Builder::new()
            .name("omnicore-stdio-writer".to_owned())
            .spawn(move || {
                while let Ok(message) = writes.recv() {
                    let line = match message {
                        WorkerWrite::Request(id, line) => {
                            if !writer_pending.lock().contains_key(&id) {
                                continue;
                            }
                            line
                        }
                        WorkerWrite::Cancel(id) => format!("{{\"id\":{id},\"cmd\":\"cancel\"}}\n").into_bytes(),
                    };
                    if stdin.write_all(&line).and_then(|()| stdin.flush()).is_err() {
                        drop(writes);
                        for (_, sender) in writer_pending.lock().drain() {
                            let _ = sender.send(Err(anyhow::anyhow!("OMNICORE_WORKER_PIPE_BROKEN")));
                        }
                        break;
                    }
                }
            })
            .context("failed spawning omnicore writer thread")?;

        // Use a dedicated OS reader thread rather than Tokio's BlockingPool so `Runtime::drop`
        // never blocks at shutdown or at the end of `#[tokio::test]` while the singleton stays warm.
        std::thread::Builder::new()
            .name("omnicore-stdio-reader".to_owned())
            .spawn(move || {
                let mut reader = StdBufReader::new(stdout);
                let mut line = String::new();
                loop {
                    line.clear();
                    match reader.read_line(&mut line) {
                        Ok(0) | Err(_) => break,
                        Ok(_) => {
                            if let Ok(resp) = serde_json::from_str::<WorkerRpcResponse>(line.trim_end())
                                && let Some(sender) = reader_pending.lock().remove(&resp.id)
                            {
                                if resp.ok {
                                    let _ = sender.send(Ok(resp.result));
                                } else {
                                    let code = resp.error_code.unwrap_or_else(|| "OMNICORE_RPC_FAILED".to_owned());
                                    let _ = sender.send(Err(anyhow::anyhow!("{code}")));
                                }
                            }
                        }
                    }
                }
                let mut remaining = reader_pending.lock();
                for (_, sender) in remaining.drain() {
                    let _ = sender.send(Err(anyhow::anyhow!("OMNICORE_WORKER_EOF")));
                }
            })
            .context("failed spawning omnicore reader thread")?;

        Ok(Self {
            child,
            writer,
            pending,
            #[cfg(windows)]
            _job: job,
        })
    }

    fn is_alive(&mut self) -> bool {
        matches!(self.child.try_wait(), Ok(None))
    }
}

async fn send_worker_rpc(
    subcommand: &str,
    json_payload: Option<&[u8]>,
    raw_bytes: Option<&[u8]>,
) -> Result<serde_json::Value> {
    let req_id = NEXT_RPC_ID.fetch_add(1, Ordering::Relaxed);
    let raw_val = match json_payload {
        Some(bytes) if !bytes.is_empty() => Some(
            serde_json::value::RawValue::from_string(
                String::from_utf8(bytes.to_vec()).context("OMNICORE_UTF8_INVALID")?,
            )
            .context("OMNICORE_RAW_JSON_INVALID")?,
        ),
        _ => None,
    };
    let raw_b64 = raw_bytes.map(|b| base64::engine::general_purpose::STANDARD.encode(b));

    let mut line = serde_json::to_vec(&WorkerRpcRequest {
        id: req_id,
        cmd: subcommand,
        payload: raw_val.as_deref(),
        raw_base64: raw_b64,
    })
    .context("OMNICORE_ENCODE_FAILED")?;
    line.push(b'\n');

    let (_registration, rx) = {
        let mut guard = worker_slot().lock();
        let needs_spawn = guard.as_mut().is_none_or(|w| !w.is_alive());
        if needs_spawn {
            *guard = Some(OmniCoreWorker::spawn_new()?);
        }
        let worker = guard.as_mut().context("worker missing")?;
        let (tx, rx) = oneshot::channel();
        {
            let mut pending = worker.pending.lock();
            if pending.len() >= MAX_WORKER_REQUESTS {
                bail!("RPC_BUSY");
            }
            pending.insert(req_id, tx);
        }
        if let Err(err) = worker.writer.try_send(WorkerWrite::Request(req_id, line)) {
            worker.pending.lock().remove(&req_id);
            if matches!(err, TrySendError::Full(_)) {
                bail!("RPC_BUSY");
            }
            if let Some(mut dead) = guard.take() {
                let _ = dead.child.kill();
                let _ = dead.child.wait();
            }
            bail!("OMNICORE_WORKER_PIPE_BROKEN");
        }
        let registration = PendingRpc {
            id: req_id,
            pending: Arc::clone(&worker.pending),
            writer: worker.writer.clone(),
        };
        (registration, rx)
    };

    rx.await.context("OMNICORE_WORKER_CLOSED")?
}

pub(crate) async fn ping_persistent_worker() -> Result<(u32, u64)> {
    let ping = || async {
        tokio::time::timeout(DEFAULT_BUDGET + IPC_GRACE, send_worker_rpc("ping-worker", Some(b"{}"), None))
            .await
            .context("OMNICORE_CLI_TIMEOUT")?
    };
    // Ensure warm worker first so we measure true steady-state IPC latency.
    let _ = ping().await?;
    let started = Instant::now();
    let val = ping().await?;
    let rtt_us = u64::try_from(started.elapsed().as_micros()).unwrap_or(u64::MAX);
    let parsed: WorkerPingResp = serde_json::from_value(val).context("OMNICORE_PING_DECODE_FAILED")?;
    Ok((parsed.pid, rtt_us))
}

async fn invoke_cli_oneshot<R: DeserializeOwned>(subcommand: &str, stdin_bytes: &[u8]) -> Result<R> {
    let cli_path = locate_cli_binary()?;
    let mut cmd = Command::new(&cli_path);
    cmd.arg(subcommand)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .kill_on_drop(true);

    #[cfg(windows)]
    cmd.creation_flags(0x0800_0000); // CREATE_NO_WINDOW

    let mut child = cmd.spawn().context("failed to spawn omnicore-cli")?;
    if let Some(mut stdin) = child.stdin.take() {
        stdin
            .write_all(stdin_bytes)
            .await
            .context("failed writing payload to omnicore-cli")?;
        stdin.shutdown().await.context("failed closing omnicore-cli stdin")?;
    }

    let mut stdout_buf = Vec::new();
    if let Some(mut stdout) = child.stdout.take() {
        stdout
            .read_to_end(&mut stdout_buf)
            .await
            .context("failed reading omnicore-cli stdout")?;
    }
    child.wait().await.context("failed waiting for omnicore-cli")?;

    if let Ok(err_env) = serde_json::from_slice::<ErrorEnvelope>(&stdout_buf)
        && let Some(code) = err_env.error_code
        && !code.is_empty()
    {
        bail!("{code}");
    }

    serde_json::from_slice::<R>(&stdout_buf).context("OMNICORE_INVALID_RESPONSE")
}

async fn invoke_cli<R: DeserializeOwned>(
    subcommand: &str,
    input: &[u8],
    raw: bool,
    budget: Duration,
) -> Result<R> {
    // 常驻进程、管道故障重试和单次进程共用同一截止时间，回退不能重置预算。
    tokio::time::timeout(budget + IPC_GRACE, async {
        if std::env::var_os("OMNICORE_DISABLE_WORKER").is_none() {
            for _ in 0..2 {
                match send_worker_rpc(subcommand, (!raw).then_some(input), raw.then_some(input)).await {
                    Ok(val) => return serde_json::from_value(val).context("OMNICORE_INVALID_RESPONSE"),
                    Err(err) if err.to_string().starts_with("OMNICORE_WORKER_") => continue,
                    Err(err) => return Err(err),
                }
            }
        }
        invoke_cli_oneshot(subcommand, input).await
    })
    .await
    .context("OMNICORE_CLI_TIMEOUT")?
}

pub(crate) async fn invoke_cli_raw<R: DeserializeOwned>(subcommand: &str, stdin_bytes: &[u8]) -> Result<R> {
    invoke_cli(subcommand, stdin_bytes, true, DEFAULT_BUDGET).await
}

pub(crate) async fn invoke_cli_json<I: Serialize, R: DeserializeOwned>(subcommand: &str, payload: &I) -> Result<R> {
    let budget = match subcommand {
        "update-rules-signed" => Duration::from_secs(45),
        _ => DEFAULT_BUDGET,
    };
    invoke_cli_json_with_budget(subcommand, payload, budget).await
}

pub(crate) async fn invoke_cli_json_with_budget<I: Serialize, R: DeserializeOwned>(
    subcommand: &str,
    payload: &I,
    budget: Duration,
) -> Result<R> {
    let encoded = serde_json::to_vec(payload).context("OMNICORE_ENCODE_FAILED")?;
    invoke_cli(subcommand, &encoded, false, budget).await
}

#[cfg(test)]
mod tests {
    use super::{OmniCompileInput, OmniCompileResult, OmniImportResult, OmniSyncPayload, invoke_cli_json, invoke_cli_raw};

    #[tokio::test]
    async fn cancelling_rpc_removes_the_waiter_before_a_reply_arrives() -> anyhow::Result<()> {
        let listener = std::net::TcpListener::bind("127.0.0.1:0")?;
        let payload = format!(r#"{{"url":"https://{}/sub"}}"#, listener.local_addr()?);
        let call = super::send_worker_rpc("import-remote", Some(payload.as_bytes()), None);
        assert!(tokio::time::timeout(std::time::Duration::from_millis(100), call).await.is_err());
        let worker = super::worker_slot().lock();
        let pending = worker.as_ref().unwrap().pending.lock();
        assert!(pending.values().all(|sender| !sender.is_closed()), "abandoned RPC still registered");
        Ok(())
    }

    #[tokio::test]
    #[ignore = "uses six real five-second timeouts against an unresponsive loopback endpoint"]
    async fn slow_batch_returns_all_results_after_six_waves() -> anyhow::Result<()> {
        let listener = std::net::TcpListener::bind("127.0.0.1:0")?;
        let port = listener.local_addr()?.port();
        let yaml = format!("proxies:\n  - {{name: slow, type: socks5, server: 127.0.0.1, port: {port}, tls: true}}\n");
        let imported: OmniImportResult = invoke_cli_raw("import", yaml.as_bytes()).await?;
        let nodes = vec![imported.nodes[0].clone(); 41];
        let start = std::time::Instant::now();
        let results = crate::cmd::omni_batch_ping(nodes, Some("http://127.0.0.1/".to_owned()), None)
            .await
            .map_err(|err| anyhow::anyhow!(err.detail))?;
        assert!(start.elapsed() >= std::time::Duration::from_secs(29));
        assert_eq!(results.len(), 41);
        assert!(results.iter().all(|result| !result.healthy));
        Ok(())
    }

    #[tokio::test]
    async fn rust_bridge_invokes_go_omnicore_cli_end_to_end() -> anyhow::Result<()> {
        let uri = "anytls://pass123@any.example.com:443?sni=any.example.com#BridgeNode";
        let imported: OmniImportResult = invoke_cli_raw("import", uri.as_bytes()).await?;
        assert_eq!(imported.format.as_deref(), Some("uri-list"));
        assert_eq!(imported.nodes.len(), 1);
        assert!(imported.nodes[0].rejection.is_empty());

        let compiled: OmniCompileResult = invoke_cli_json(
            "compile-omni",
            &OmniCompileInput {
                topology: "single".to_owned(),
                hops: imported.nodes.clone(),
                exit: None,
                preset: "allProxy".to_owned(),
                rule_version: None,
                anti_dpi: None,
                bridge: None,
                prefer_xray_direct: false,
                enable_udp: false,
                block_quic: false,
                allow_insecure_tls: false,
            },
        )
        .await?;
        assert_eq!(compiled.engine_mode, "mihomo_only");
        assert!(!compiled.mihomo_config.is_empty());

        #[derive(serde::Serialize)]
        struct SealReq {
            payload: OmniSyncPayload,
            passphrase: String,
        }
        #[derive(serde::Deserialize)]
        struct SealResp {
            bundle: String,
        }
        #[derive(serde::Serialize)]
        struct OpenReq {
            bundle: String,
            passphrase: String,
        }

        let payload = OmniSyncPayload {
            schema_version: 1,
            exported_at: String::new(),
            mode: "single".to_owned(),
            preset: "allProxy".to_owned(),
            selected_hops: vec![imported.nodes[0].id.clone()],
            nodes: imported.nodes,
            exit_host: String::new(),
            exit_port: 1080,
            exit_username: String::new(),
            exit_password: String::new(),
            expected_ipv4: String::new(),
            anti_dpi: None,
            per_app_mode: "off".to_owned(),
            per_app_packages: Vec::new(),
            enable_udp: false,
            allow_insecure_tls: false,
        };
        let sealed: SealResp = invoke_cli_json(
            "sync-seal",
            &SealReq {
                payload,
                passphrase: "rust-go-interop-secret".to_owned(),
            },
        )
        .await?;
        let opened: OmniSyncPayload = invoke_cli_json(
            "sync-open",
            &OpenReq {
                bundle: sealed.bundle,
                passphrase: "rust-go-interop-secret".to_owned(),
            },
        )
        .await?;
        assert_eq!(opened.nodes.len(), 1);
        Ok(())
    }
}
