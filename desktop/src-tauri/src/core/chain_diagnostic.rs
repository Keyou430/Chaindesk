use super::{
    listener::loopback_tcp_listener_owner, manager::create_and_assign_sidecar_job, portable, process_identity::Process,
};
use crate::{
    config::chain::failure,
    utils::{dirs, help},
};
use anyhow::{Context as _, Result};
use clash_verge_logging::{Type, logging};
use parking_lot::Mutex;
use serde_yaml_ng::Mapping;
use std::{
    collections::VecDeque,
    io::{BufRead as _, BufReader, Read},
    os::windows::io::OwnedHandle,
    path::Path,
    process::{Child, Stdio},
    sync::Arc,
    time::Duration,
};

const MAX_DIAGNOSTIC_LOG_LINES: usize = 32;
const MAX_DIAGNOSTIC_LINE_CHARS: usize = 256;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct DiagnosticHint {
    pub code: &'static str,
    pub hop: &'static str,
    pub summary_zh: &'static str,
}

pub(crate) fn classify_diagnostic_lines(lines: &[String]) -> Option<DiagnosticHint> {
    for line in lines.iter().rev() {
        let lower = line.to_ascii_lowercase();
        if lower.contains("x509:")
            || lower.contains("certificate")
            || lower.contains("unknown authority")
            || lower.contains("bad certificate")
        {
            if lower.contains("chain_desk_fixed_exit") {
                return Some(DiagnosticHint {
                    code: "EXIT_TLS_FAILED",
                    hop: "exit",
                    summary_zh: "第 2 跳固定出口 TLS 证书校验失败",
                });
            }
            return Some(DiagnosticHint {
                code: "FRONT_TLS_FAILED",
                hop: "front",
                summary_zh: "前置节点 TLS 证书校验失败，若为机场自签节点请开启“允许机场自签证书节点 (skip-cert-verify)”",
            });
        }
        if lower.contains("chain_desk_fixed_exit") {
            if lower.contains("auth")
                || lower.contains("username")
                || lower.contains("password")
                || lower.contains("socks")
                || lower.contains("rejected")
                || lower.contains("0x05")
            {
                return Some(DiagnosticHint {
                    code: "EXIT_SOCKS5_AUTH_FAILED",
                    hop: "exit",
                    summary_zh: "第 2 跳固定 SOCKS5 出口认证失败，请核对落地账号与密码",
                });
            }
            if lower.contains("timeout")
                || lower.contains("eof")
                || lower.contains("refused")
                || lower.contains("reset")
                || lower.contains("unreachable")
                || lower.contains("dial")
                || lower.contains("closed")
            {
                return Some(DiagnosticHint {
                    code: "EXIT_DIAL_FAILED",
                    hop: "exit",
                    summary_zh: "第 2 跳固定 SOCKS5 出口连接超时或被拒绝，请检查落地 IP/端口或更换允许中转的前置节点",
                });
            }
        }
        if lower.contains("chain_xray_bridge_node") {
            return Some(DiagnosticHint {
                code: "XRAY_BRIDGE_FAILED",
                hop: "xray_bridge",
                summary_zh: "本地 Xray 协处理器桥接建连失败",
            });
        }
        if lower.contains("no such host") || lower.contains("lookup ") || lower.contains("resolve") {
            return Some(DiagnosticHint {
                code: "DNS_RESOLVE_FAILED",
                hop: "dns",
                summary_zh: "节点域名 DNS 解析失败，请检查网络或更换前置节点",
            });
        }
        if lower.contains("chain_desk_node_")
            || lower.contains("chain_desk_front")
            || lower.contains("chain_hop_")
            || lower.contains("i/o timeout")
            || lower.contains("connection refused")
            || lower.contains("connection reset")
            || lower.contains("eof")
        {
            return Some(DiagnosticHint {
                code: "FRONT_DIAL_TIMEOUT",
                hop: "front",
                summary_zh: "前置节点建连超时或被上游断开，请先测速并更换延迟正常的节点",
            });
        }
    }
    None
}

fn spawn_log_reader<R: Read + Send + 'static>(stream: Option<R>, sink: Arc<Mutex<VecDeque<String>>>) {
    let Some(stream) = stream else {
        return;
    };
    let _ = std::thread::Builder::new()
        .name("diagnostic-log-drain".into())
        .spawn(move || {
            let reader = BufReader::new(stream);
            for line in reader.lines().map_while(std::result::Result::ok) {
                let sanitized: String = line.chars().take(MAX_DIAGNOSTIC_LINE_CHARS).collect();
                let mut guard = sink.lock();
                if guard.len() >= MAX_DIAGNOSTIC_LOG_LINES {
                    guard.pop_front();
                }
                guard.push_back(sanitized);
            }
        });
}

struct OwnedCore {
    child: Child,
    process: Process,
    job: Option<OwnedHandle>,
    log_lines: Arc<Mutex<VecDeque<String>>>,
}

impl OwnedCore {
    fn spawn(controller: &portable::Controller, path: &Path, validate: bool) -> Result<Self> {
        let mut command = portable::native_command()?;
        command.args([
            "-d",
            dirs::path_to_str(&controller.directory)?,
            "-f",
            dirs::path_to_str(path)?,
        ]);
        if validate {
            command.arg("-t");
        } else {
            command.stdout(Stdio::piped()).stderr(Stdio::piped());
        }
        let mut child = command
            .spawn()
            .context("could not start the isolated diagnostic core")?;
        let log_lines = Arc::new(Mutex::new(VecDeque::with_capacity(MAX_DIAGNOSTIC_LOG_LINES)));
        if !validate {
            spawn_log_reader(child.stdout.take(), Arc::clone(&log_lines));
            spawn_log_reader(child.stderr.take(), Arc::clone(&log_lines));
        }
        let owned = (|| {
            let process = Process::open(child.id())?;
            let job = create_and_assign_sidecar_job(child.id())?;
            Ok((process, job))
        })();
        match owned {
            Ok((process, job)) => Ok(Self {
                child,
                process,
                job: Some(job),
                log_lines,
            }),
            Err(error) => {
                let _ = child.kill();
                let _ = child.wait();
                Err(error)
            }
        }
    }

    fn stop(&mut self) -> bool {
        self.job.take();
        if self.process.exited(5000).unwrap_or(false) {
            let _ = self.child.wait();
            true
        } else {
            false
        }
    }

    async fn validation_status(&mut self) -> Result<bool> {
        tokio::time::timeout(Duration::from_secs(5), async {
            loop {
                if let Some(status) = self.child.try_wait()? {
                    return Ok::<_, anyhow::Error>(status.success());
                }
                tokio::time::sleep(Duration::from_millis(25)).await;
            }
        })
        .await
        .unwrap_or(Ok(false))
    }
}

pub(crate) async fn validate_existing(path: &Path) -> Result<bool> {
    OwnedCore::spawn(portable::controller()?, path, true)?
        .validation_status()
        .await
}

impl Drop for OwnedCore {
    fn drop(&mut self) {
        self.stop();
    }
}

pub(crate) struct Diagnostic {
    core: Option<OwnedCore>,
    controller: portable::Controller,
    pub port: u16,
}

impl Diagnostic {
    pub async fn start(config: Mapping) -> Result<Self> {
        use crate::utils::retry::{RetryError, RetryPolicy, retry};
        retry(
            RetryPolicy::fixed(
                std::num::NonZeroUsize::new(5).unwrap_or(std::num::NonZeroUsize::MIN),
                Duration::from_millis(100),
            ),
            |_| {
                let config = config.clone();
                async move {
                    Self::start_once(config).await.map_err(|error| {
                        if error.is::<portable::PortConflict>() {
                            RetryError::Retry(error)
                        } else {
                            RetryError::Stop(error)
                        }
                    })
                }
            },
        )
        .await
    }

    async fn start_once(mut config: Mapping) -> Result<Self> {
        let started = std::time::Instant::now();
        let controller = portable::create_controller()?;
        logging!(
            info,
            Type::Core,
            "{}",
            serde_json::json!({"event":"CHAIN_DIAGNOSTIC_STAGE", "stage":"prepared", "elapsedMs":started.elapsed().as_millis()})
        );
        let port = portable::available_port()?;
        let mut diagnostic = Self {
            core: None,
            controller,
            port,
        };
        portable::constrain_with_controller(&mut config, &diagnostic.controller);
        config.insert("log-level".into(), "warning".into());
        config.insert("mixed-port".into(), port.into());
        let path = diagnostic.controller.directory.join("diagnostic.yaml");
        help::save_private_bytes(&path, serde_yaml_ng::to_string(&config)?.as_bytes())?;
        diagnostic.core = Some(OwnedCore::spawn(&diagnostic.controller, &path, true)?);
        let validator = diagnostic.core.as_mut().context("diagnostic validator is missing")?;
        portable::record_process(&diagnostic.controller, &validator.process.identity)?;
        let valid = validator.validation_status().await?;
        logging!(
            info,
            Type::Core,
            "{}",
            serde_json::json!({"event":"CHAIN_DIAGNOSTIC_STAGE", "stage":"validated", "elapsedMs":started.elapsed().as_millis(), "valid":valid})
        );
        diagnostic.core.take();
        if !valid {
            return Err(failure(
                "CORE_CONFIG_INVALID",
                "The isolated core rejected the generated configuration.",
            ));
        }
        diagnostic.core = Some(OwnedCore::spawn(&diagnostic.controller, &path, false)?);
        portable::record_process(
            &diagnostic.controller,
            &diagnostic
                .core
                .as_ref()
                .context("diagnostic core is missing")?
                .process
                .identity,
        )?;
        let pid = diagnostic
            .core
            .as_ref()
            .context("diagnostic core is missing")?
            .child
            .id();
        let client = reqwest::Client::builder()
            .no_proxy()
            .timeout(Duration::from_millis(500))
            .build()?;
        let ready = tokio::time::timeout(Duration::from_secs(5), async {
            loop {
                for listener in [port, diagnostic.controller.port()] {
                    if loopback_tcp_listener_owner(listener)?.is_some_and(|owner| owner != pid) {
                        return Err(portable::PortConflict.into());
                    }
                }
                if diagnostic
                    .core
                    .as_mut()
                    .context("diagnostic core is missing")?
                    .child
                    .try_wait()?
                    .is_some()
                {
                    return Err(failure(
                        "CORE_START_FAILED",
                        "The isolated diagnostic core exited before readiness.",
                    ));
                }
                if loopback_tcp_listener_owner(port)? == Some(pid)
                    && loopback_tcp_listener_owner(diagnostic.controller.port())? == Some(pid)
                    && client
                        .get(format!("http://127.0.0.1:{}/version", diagnostic.controller.port()))
                        .bearer_auth(&diagnostic.controller.secret)
                        .send()
                        .await
                        .is_ok_and(|response| response.status().is_success())
                {
                    break;
                }
                tokio::time::sleep(Duration::from_millis(50)).await;
            }
            // The version API and listeners precede the core's inbound Running state.
            client
                .put(format!(
                    "http://127.0.0.1:{}/configs?force=true",
                    diagnostic.controller.port()
                ))
                .bearer_auth(&diagnostic.controller.secret)
                .timeout(Duration::from_secs(5))
                .json(&serde_json::json!({"path": dirs::path_to_str(&path)?}))
                .send()
                .await?
                .error_for_status()?;
            Ok(())
        })
        .await
        .map_err(|_| {
            failure(
                "CORE_START_FAILED",
                "The isolated diagnostic core did not become ready.",
            )
        })?;
        ready?;
        logging!(
            info,
            Type::Core,
            "{}",
            serde_json::json!({"event":"CHAIN_DIAGNOSTIC_STAGE", "stage":"ready", "elapsedMs":started.elapsed().as_millis()})
        );
        Ok(diagnostic)
    }

    pub fn diagnose_failure_hint(&self) -> Option<DiagnosticHint> {
        let core = self.core.as_ref()?;
        let lines: Vec<String> = core.log_lines.lock().iter().cloned().collect();
        classify_diagnostic_lines(&lines)
    }
}

impl Drop for Diagnostic {
    fn drop(&mut self) {
        if self.core.take().is_none_or(|mut core| core.stop()) {
            let _ = std::fs::remove_dir_all(&self.controller.directory);
        }
    }
}
