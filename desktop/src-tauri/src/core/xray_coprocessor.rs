use crate::{
    core::omnicore_bridge::{OmniAntiDpiConfig, OmniBridgeCredentials, OmniNode, invoke_cli_json},
    utils::server::random_token,
};
use anyhow::{Context as _, Result, bail};
use serde::{Deserialize, Serialize};
use std::{
    net::TcpListener,
    path::PathBuf,
    process::Stdio,
    sync::OnceLock,
    time::Duration,
};
#[cfg(windows)]
use std::os::windows::io::OwnedHandle;
use tokio::{
    io::{AsyncReadExt as _, AsyncWriteExt as _},
    net::TcpStream,
    process::{Child, Command},
    sync::Mutex,
};

static ACTIVE_COPROCESSOR: OnceLock<Mutex<Option<XrayCoProcessor>>> = OnceLock::new();

fn active_slot() -> &'static Mutex<Option<XrayCoProcessor>> {
    ACTIVE_COPROCESSOR.get_or_init(|| Mutex::new(None))
}

pub(crate) async fn start_global_coprocessor(
    xray_binary: PathBuf,
    hops: &[OmniNode],
    anti_dpi: Option<&OmniAntiDpiConfig>,
    asset_dir: Option<PathBuf>,
    browser_dialer_addr: Option<String>,
    allow_insecure_tls: bool,
) -> Result<OmniBridgeCredentials> {
    stop_global_coprocessor().await?;
    let instance =
        XrayCoProcessor::start(xray_binary, hops, anti_dpi, asset_dir, browser_dialer_addr, allow_insecure_tls).await?;
    let bridge = instance.bridge.clone();
    *active_slot().lock().await = Some(instance);
    Ok(bridge)
}

pub(crate) async fn stop_global_coprocessor() -> Result<()> {
    let existing = {
        let mut guard = active_slot().lock().await;
        guard.take()
    };
    if let Some(instance) = existing {
        instance.stop().await?;
    }
    Ok(())
}

pub(crate) async fn replace_global_coprocessor(next: Option<XrayCoProcessor>) -> Option<XrayCoProcessor> {
    std::mem::replace(&mut *active_slot().lock().await, next)
}

pub(crate) async fn active_coprocessor_bridge() -> Option<OmniBridgeCredentials> {
    let mut guard = active_slot().lock().await;
    if let Some(ref mut proc) = *guard {
        if proc.is_running() {
            return Some(proc.bridge.clone());
        }
        guard.take();
    }
    None
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct CompileXrayRequest<'a> {
    hops: &'a [OmniNode],
    anti_dpi: Option<&'a OmniAntiDpiConfig>,
    port: i32,
    username: &'a str,
    password: &'a str,
    allow_insecure_tls: bool,
}

#[derive(Deserialize)]
struct CompileXrayResponse {
    config: String,
}

pub(crate) struct XrayCoProcessor {
    child: Child,
    #[cfg(windows)]
    job: Option<OwnedHandle>,
    pub bridge: OmniBridgeCredentials,
}

impl XrayCoProcessor {
    pub async fn start(
        xray_binary: PathBuf,
        hops: &[OmniNode],
        anti_dpi: Option<&OmniAntiDpiConfig>,
        asset_dir: Option<PathBuf>,
        browser_dialer_addr: Option<String>,
        allow_insecure_tls: bool,
    ) -> Result<Self> {
        if !xray_binary.is_file() {
            bail!("XRAY_BINARY_NOT_FOUND");
        }
        #[cfg(windows)]
        crate::core::portable::verify_file(&xray_binary, crate::core::portable::XRAY_SHA256)?;

        for _ in 0..5 {
            let port = reserve_loopback_port()?;
            let username = format!("omni_{}", random_token()?);
            let password = random_token()?;

            let compiled: CompileXrayResponse = invoke_cli_json(
                "compile-xray",
                &CompileXrayRequest {
                    hops,
                    anti_dpi,
                    port: i32::from(port),
                    username: &username,
                    password: &password,
                    allow_insecure_tls,
                },
            )
            .await?;

            let mut cmd = Command::new(&xray_binary);
            cmd.args(["run", "-c", "stdin:"])
                .stdin(Stdio::piped())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .env_clear()
                .kill_on_drop(true);

            for key in ["SYSTEMROOT", "WINDIR", "PATH", "TEMP", "TMP", "HOME"] {
                if let Ok(val) = std::env::var(key) {
                    cmd.env(key, val);
                }
            }
            if let Some(ref assets) = asset_dir {
                cmd.env("xray.location.asset", assets);
                cmd.env("xray.location.cert", assets);
            }
            if let Some(ref dialer) = browser_dialer_addr
                && !dialer.is_empty()
            {
                cmd.env("xray.browser.dialer", dialer);
            }

            #[cfg(windows)]
            cmd.creation_flags(0x0800_0000);

            let mut child = cmd.spawn().context("XRAY_START_FAILED")?;
            #[cfg(windows)]
            let job = {
                let Some(pid) = child.id() else {
                    let _ = child.kill().await;
                    bail!("XRAY_PID_UNAVAILABLE");
                };
                match crate::core::manager::create_and_assign_sidecar_job(pid) {
                    Ok(handle) => Some(handle),
                    Err(err) => {
                        let _ = child.kill().await;
                        let _ = child.wait().await;
                        return Err(err.context("XRAY_JOB_ASSIGN_FAILED"));
                    }
                }
            };

            if let Some(mut stdin) = child.stdin.take() {
                stdin.write_all(compiled.config.as_bytes()).await?;
                stdin.shutdown().await?;
            }

            let bridge = OmniBridgeCredentials {
                host: "127.0.0.1".to_owned(),
                port: i32::from(port),
                username,
                password,
            };

            if wait_bridge_ready(&mut child, &bridge, Duration::from_secs(4)).await {
                #[cfg(windows)]
                if let Some(pid) = child.id() {
                    let _ = crate::core::win_optimize::boost_dataplane_process(pid);
                }
                return Ok(Self {
                    child,
                    #[cfg(windows)]
                    job,
                    bridge,
                });
            }
            #[cfg(windows)]
            drop(job);
            let _ = child.kill().await;
            let _ = child.wait().await;
        }
        bail!("XRAY_BRIDGE_NOT_READY")
    }

    pub fn is_running(&mut self) -> bool {
        matches!(self.child.try_wait(), Ok(None))
    }

    pub async fn stop(mut self) -> Result<()> {
        #[cfg(windows)]
        {
            self.job.take();
        }
        let _ = self.child.kill().await;
        let _ = self.child.wait().await;
        Ok(())
    }
}

fn reserve_loopback_port() -> Result<u16> {
    Ok(TcpListener::bind(("127.0.0.1", 0))
        .context("XRAY_PORT_ALLOC_FAILED")?
        .local_addr()?
        .port())
}

async fn wait_bridge_ready(child: &mut Child, bridge: &OmniBridgeCredentials, budget: Duration) -> bool {
    let start = tokio::time::Instant::now();
    while start.elapsed() < budget {
        if let Ok(Some(_)) = child.try_wait() {
            return false;
        }
        if verify_socks5_rfc1929(bridge).await {
            return true;
        }
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    false
}

pub(crate) async fn verify_socks5_rfc1929(bridge: &OmniBridgeCredentials) -> bool {
    let Ok(port) = u16::try_from(bridge.port) else {
        return false;
    };
    let Ok(Ok(mut stream)) = tokio::time::timeout(
        Duration::from_millis(400),
        TcpStream::connect((bridge.host.as_str(), port)),
    )
    .await
    else {
        return false;
    };

    if stream.write_all(&[0x05, 0x01, 0x02]).await.is_err() {
        return false;
    }
    let mut method_reply = [0_u8; 2];
    if stream.read_exact(&mut method_reply).await.is_err() || method_reply != [0x05, 0x02] {
        return false;
    }
    let u = bridge.username.as_bytes();
    let p = bridge.password.as_bytes();
    let Ok(u_len) = u8::try_from(u.len()) else {
        return false;
    };
    let Ok(p_len) = u8::try_from(p.len()) else {
        return false;
    };
    let mut packet = Vec::with_capacity(3 + u.len() + p.len());
    packet.push(0x01);
    packet.push(u_len);
    packet.extend_from_slice(u);
    packet.push(p_len);
    packet.extend_from_slice(p);
    if stream.write_all(&packet).await.is_err() {
        return false;
    }
    let mut auth_reply = [0_u8; 2];
    stream.read_exact(&mut auth_reply).await.is_ok() && auth_reply == [0x01, 0x00]
}

#[cfg(test)]
mod tests {
    use super::{OmniBridgeCredentials, verify_socks5_rfc1929};
    use tokio::{
        io::{AsyncReadExt as _, AsyncWriteExt as _},
        net::TcpListener,
    };

    #[tokio::test]
    async fn verifies_authenticated_loopback_socks5_bridge() -> anyhow::Result<()> {
        let listener = TcpListener::bind(("127.0.0.1", 0)).await?;
        let port = i32::from(listener.local_addr()?.port());
        tokio::spawn(async move {
            while let Ok((mut conn, _)) = listener.accept().await {
                tokio::spawn(async move {
                    let mut hdr = [0_u8; 3];
                    if conn.read_exact(&mut hdr).await.is_err() {
                        return;
                    }
                    let _ = conn.write_all(&[0x05, 0x02]).await;
                    let mut u_hdr = [0_u8; 2];
                    if conn.read_exact(&mut u_hdr).await.is_err() {
                        return;
                    }
                    let mut u = vec![0_u8; usize::from(u_hdr[1])];
                    if conn.read_exact(&mut u).await.is_err() {
                        return;
                    }
                    let mut p_len = [0_u8; 1];
                    if conn.read_exact(&mut p_len).await.is_err() {
                        return;
                    }
                    let mut p = vec![0_u8; usize::from(p_len[0])];
                    if conn.read_exact(&mut p).await.is_err() {
                        return;
                    }
                    let status = u8::from(!(u == b"omni_u" && p == b"omni_p"));
                    let _ = conn.write_all(&[0x01, status]).await;
                });
            }
        });

        assert!(
            verify_socks5_rfc1929(&OmniBridgeCredentials {
                host: "127.0.0.1".to_owned(),
                port,
                username: "omni_u".to_owned(),
                password: "omni_p".to_owned(),
            })
            .await
        );
        assert!(
            !verify_socks5_rfc1929(&OmniBridgeCredentials {
                host: "127.0.0.1".to_owned(),
                port,
                username: "omni_u".to_owned(),
                password: "wrong".to_owned(),
            })
            .await
        );
        Ok(())
    }
}
