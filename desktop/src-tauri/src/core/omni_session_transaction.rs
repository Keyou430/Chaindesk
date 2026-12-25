use anyhow::{Result, bail};
use async_trait::async_trait;
use parking_lot::Mutex;
use tokio::time::{Duration, Instant};
use tokio_util::sync::CancellationToken;

pub(super) fn owns_runtime<T>(saved: Option<&std::sync::Arc<T>>, active: Option<&std::sync::Arc<T>>) -> bool {
    // 内容相同不代表同一会话；只有同一份已提交配置仍在使用时，旧控制器才能恢复它。
    matches!((saved, active), (Some(saved), Some(active)) if std::sync::Arc::ptr_eq(saved, active))
}

const RECOVERY_BUDGET: Duration = Duration::from_secs(30);

#[derive(Default)]
pub(super) struct ConnectionControl(Mutex<Option<CancellationToken>>);

impl ConnectionControl {
    pub fn begin(&self) -> Result<ConnectionAttempt<'_>> {
        let mut active = self.0.lock();
        if active.is_some() {
            bail!("OMNI_CONNECTION_BUSY");
        }
        let token = CancellationToken::new();
        *active = Some(token.clone());
        Ok(ConnectionAttempt { control: self, token })
    }

    pub fn cancel(&self) {
        if let Some(token) = self.0.lock().as_ref() {
            token.cancel();
        }
    }
}

pub(super) struct ConnectionAttempt<'a> {
    control: &'a ConnectionControl,
    pub token: CancellationToken,
}

impl ConnectionAttempt<'_> {
    pub async fn check_working_path<F, P>(&self, deadline: Instant, mut probe: F) -> Result<bool>
    where
        F: FnMut() -> P,
        P: std::future::Future<Output = Result<()>>,
    {
        // 预探测和重试等待也占用会话锁，必须共用连接预算并及时响应断开。
        tokio::select! {
            biased;
            _ = self.token.cancelled() => bail!("OMNI_CONNECTION_CANCELLED"),
            _ = tokio::time::sleep_until(deadline) => bail!("OMNI_CONNECTION_TIMEOUT"),
            healthy = async {
                if probe().await.is_ok() { return true; }
                tokio::time::sleep(Duration::from_secs(2)).await;
                probe().await.is_ok()
            } => Ok(healthy),
        }
    }

    pub async fn acquire<'a>(
        &self,
        operation: &'a tokio::sync::Mutex<()>,
        deadline: Instant,
    ) -> Result<tokio::sync::MutexGuard<'a, ()>> {
        tokio::select! {
            biased;
            _ = self.token.cancelled() => bail!("OMNI_CONNECTION_CANCELLED"),
            result = tokio::time::timeout_at(deadline, operation.lock()) => {
                result.map_err(|_| anyhow::anyhow!("OMNI_CONNECTION_TIMEOUT"))
            }
        }
    }
}

impl Drop for ConnectionAttempt<'_> {
    fn drop(&mut self) {
        self.control.0.lock().take();
    }
}

#[async_trait]
pub(super) trait SessionOperation: Send {
    async fn prepare(&mut self) -> Result<()>;
    async fn apply(&mut self) -> Result<()>;
    async fn verify(&mut self) -> Result<()>;
    async fn commit(&mut self) -> Result<()>;
    async fn recover(&mut self, applied: bool) -> Result<()>;
}

#[derive(Debug)]
pub(super) struct TransactionFailure {
    pub cause: anyhow::Error,
    pub recovery: Option<anyhow::Error>,
}

pub(super) async fn run_transaction(
    operation: &mut impl SessionOperation,
    cancellation: &CancellationToken,
    deadline: Instant,
) -> std::result::Result<(), TransactionFailure> {
    let mut applied = false;
    let result = tokio::select! {
        biased;
        _ = cancellation.cancelled() => Err(anyhow::anyhow!("OMNI_CONNECTION_CANCELLED")),
        _ = tokio::time::sleep_until(deadline) => Err(anyhow::anyhow!("OMNI_CONNECTION_TIMEOUT")),
        result = async {
            operation.prepare().await?;
            applied = true;
            operation.apply().await?;
            operation.verify().await?;
            operation.commit().await
        } => result,
    };
    match result {
        Ok(()) => Ok(()),
        Err(cause) => {
            let recovery = tokio::time::timeout(RECOVERY_BUDGET, operation.recover(applied))
                .await
                .unwrap_or_else(|_| Err(anyhow::anyhow!("OMNI_RECOVERY_TIMEOUT")))
                .err();
            Err(TransactionFailure { cause, recovery })
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::future::pending;

    #[tokio::test(start_paused = true)]
    async fn preflight_only_requests_reconnection_after_both_probes_fail() {
        for successful_probe in [Some(1), Some(2), None] {
            let control = ConnectionControl::default();
            let attempt = control.begin().unwrap();
            let mut calls = 0;
            let healthy = attempt
                .check_working_path(Instant::now() + Duration::from_secs(40), || {
                    calls += 1;
                    std::future::ready(if Some(calls) == successful_probe {
                        Ok(())
                    } else {
                        Err(anyhow::anyhow!("probe failed"))
                    })
                })
                .await
                .unwrap();
            assert_eq!(healthy, successful_probe.is_some());
            assert_eq!(calls, if successful_probe == Some(1) { 1 } else { 2 });
        }
    }

    #[tokio::test(start_paused = true)]
    async fn preflight_cancellation_interrupts_a_pending_probe_and_releases_the_operation() {
        let mutex = tokio::sync::Mutex::new(());
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        let guard = attempt
            .acquire(&mutex, Instant::now() + Duration::from_secs(40))
            .await
            .unwrap();
        let check = attempt.check_working_path(Instant::now() + Duration::from_secs(40), pending::<Result<()>>);
        let cancel = async {
            tokio::time::sleep(Duration::from_secs(1)).await;
            control.cancel();
        };
        let (result, ()) = tokio::join!(tokio::time::timeout(Duration::from_secs(3), check), cancel);
        assert!(matches!(result, Ok(Err(error)) if error.to_string() == "OMNI_CONNECTION_CANCELLED"));
        drop(guard);
        assert!(mutex.try_lock().is_ok());
    }

    #[tokio::test(start_paused = true)]
    async fn preflight_deadline_includes_both_probes_and_the_retry_wait() {
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        let started = Instant::now();
        let result = attempt
            .check_working_path(started + Duration::from_secs(10), || async {
                tokio::time::sleep(Duration::from_secs(6)).await;
                bail!("probe failed")
            })
            .await;
        assert!(matches!(result, Err(error) if error.to_string() == "OMNI_CONNECTION_TIMEOUT"));
        assert_eq!(started.elapsed(), Duration::from_secs(10));
    }

    #[tokio::test(start_paused = true)]
    async fn preflight_cancellation_interrupts_the_retry_wait() {
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        let check = attempt.check_working_path(Instant::now() + Duration::from_secs(40), || async {
            bail!("probe failed")
        });
        let cancel = async {
            tokio::time::sleep(Duration::from_secs(1)).await;
            control.cancel();
        };
        let (result, ()) = tokio::join!(check, cancel);
        assert!(matches!(result, Err(error) if error.to_string() == "OMNI_CONNECTION_CANCELLED"));
    }

    #[test]
    fn replacing_or_disconnecting_a_mode_revokes_the_previous_runtime_lease() {
        let pro = std::sync::Arc::new("same config");
        let simple = std::sync::Arc::new("same config");
        assert!(owns_runtime(Some(&pro), Some(&pro.clone())));
        assert!(!owns_runtime(Some(&pro), Some(&simple)));
        assert!(!owns_runtime(Some(&pro), None));
        assert!(owns_runtime(Some(&pro), Some(&pro)));
    }

    #[derive(Default)]
    struct Operation {
        events: Vec<&'static str>,
        fail: Option<&'static str>,
        stall: Option<&'static str>,
        cancel_on_verify: Option<CancellationToken>,
        recovered_applied: Option<bool>,
        recovery_fails: bool,
        working_candidate: bool,
        committed: bool,
    }

    impl Operation {
        async fn stage(&mut self, name: &'static str) -> Result<()> {
            self.events.push(name);
            if self.stall == Some(name) {
                pending::<()>().await;
            }
            if self.fail == Some(name) {
                bail!("{name} failed");
            }
            Ok(())
        }
    }

    #[async_trait]
    impl SessionOperation for Operation {
        async fn prepare(&mut self) -> Result<()> {
            self.stage("prepare").await
        }
        async fn apply(&mut self) -> Result<()> {
            self.working_candidate = true;
            self.stage("apply").await
        }
        async fn verify(&mut self) -> Result<()> {
            if let Some(token) = &self.cancel_on_verify {
                token.cancel();
                self.stall = Some("verify");
            }
            self.stage("verify").await
        }
        async fn commit(&mut self) -> Result<()> {
            self.stage("commit").await?;
            self.committed = true;
            Ok(())
        }
        async fn recover(&mut self, applied: bool) -> Result<()> {
            self.events.push("recover");
            self.recovered_applied = Some(applied);
            if self.recovery_fails {
                bail!("previous chain unavailable");
            }
            if applied {
                self.working_candidate = false;
            }
            Ok(())
        }
    }

    async fn run(operation: &mut Operation, token: &CancellationToken) -> std::result::Result<(), TransactionFailure> {
        tokio::time::timeout(
            Duration::from_millis(250),
            run_transaction(operation, token, Instant::now() + Duration::from_millis(10)),
        )
        .await
        .expect("connection did not honor its deadline or cancellation")
    }

    #[tokio::test]
    async fn working_chain_is_verified_before_commit() {
        let mut operation = Operation::default();
        run(&mut operation, &CancellationToken::new()).await.unwrap();
        assert_eq!(operation.events, ["prepare", "apply", "verify", "commit"]);
        assert!(operation.working_candidate && operation.committed);
    }

    #[tokio::test]
    async fn invalid_candidate_preserves_the_untouched_working_session() {
        let mut operation = Operation {
            fail: Some("prepare"),
            ..Operation::default()
        };
        assert!(run(&mut operation, &CancellationToken::new()).await.is_err());
        assert_eq!(operation.events, ["prepare", "recover"]);
        assert_eq!(operation.recovered_applied, Some(false));
        assert!(!operation.working_candidate && !operation.committed);
    }

    #[tokio::test]
    async fn failed_working_probe_restores_previous_session_without_committing() {
        let mut operation = Operation {
            fail: Some("verify"),
            ..Operation::default()
        };
        let error = run(&mut operation, &CancellationToken::new()).await.unwrap_err();
        assert!(error.cause.to_string().contains("verify failed"));
        assert_eq!(operation.events, ["prepare", "apply", "verify", "recover"]);
        assert_eq!(operation.recovered_applied, Some(true));
        assert!(!operation.working_candidate && !operation.committed);
    }

    #[tokio::test]
    async fn cancellation_before_start_does_not_prepare_or_apply_a_candidate() {
        let token = CancellationToken::new();
        token.cancel();
        let mut operation = Operation::default();
        let error = run(&mut operation, &token).await.unwrap_err();
        assert_eq!(error.cause.to_string(), "OMNI_CONNECTION_CANCELLED");
        assert_eq!(operation.events, ["recover"]);
        assert_eq!(operation.recovered_applied, Some(false));
    }

    #[tokio::test]
    async fn cancellation_after_application_rolls_back_instead_of_committing() {
        let token = CancellationToken::new();
        let mut operation = Operation {
            cancel_on_verify: Some(token.clone()),
            ..Operation::default()
        };
        let error = run(&mut operation, &token).await.unwrap_err();
        assert_eq!(error.cause.to_string(), "OMNI_CONNECTION_CANCELLED");
        assert_eq!(operation.events, ["prepare", "apply", "verify", "recover"]);
        assert!(!operation.working_candidate && !operation.committed);
    }

    #[tokio::test]
    async fn deadline_cancels_a_pending_application_and_recovers_it() {
        let mut operation = Operation {
            stall: Some("apply"),
            ..Operation::default()
        };
        let error = run(&mut operation, &CancellationToken::new()).await.unwrap_err();
        assert_eq!(error.cause.to_string(), "OMNI_CONNECTION_TIMEOUT");
        assert_eq!(operation.events, ["prepare", "apply", "recover"]);
        assert_eq!(operation.recovered_applied, Some(true));
        assert!(!operation.working_candidate && !operation.committed);
    }

    #[tokio::test]
    async fn recovery_error_preserves_both_failures() {
        let mut operation = Operation {
            fail: Some("apply"),
            recovery_fails: true,
            ..Operation::default()
        };
        let error = run(&mut operation, &CancellationToken::new()).await.unwrap_err();
        assert_eq!(error.cause.to_string(), "apply failed");
        assert_eq!(error.recovery.unwrap().to_string(), "previous chain unavailable");
        assert!(!operation.committed);
    }

    #[test]
    fn cancellation_does_not_release_operation_ownership_early() {
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        assert!(control.begin().is_err());
        control.cancel();
        assert!(attempt.token.is_cancelled());
        assert!(control.begin().is_err());
        drop(attempt);
        assert!(!control.begin().unwrap().token.is_cancelled());
    }

    #[tokio::test]
    async fn serialization_wait_uses_the_connection_deadline() {
        let mutex = tokio::sync::Mutex::new(());
        let _held = mutex.lock().await;
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        let error = attempt
            .acquire(&mutex, Instant::now() + Duration::from_millis(10))
            .await
            .unwrap_err();
        assert_eq!(error.to_string(), "OMNI_CONNECTION_TIMEOUT");
    }

    #[tokio::test]
    async fn serialization_wait_can_be_cancelled_without_the_operation_lock() {
        let mutex = tokio::sync::Mutex::new(());
        let _held = mutex.lock().await;
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        control.cancel();
        let error = attempt
            .acquire(&mutex, Instant::now() + Duration::from_secs(1))
            .await
            .unwrap_err();
        assert_eq!(error.to_string(), "OMNI_CONNECTION_CANCELLED");
    }

    #[tokio::test]
    async fn busy_configuration_operation_delays_recovery_instead_of_discarding_it() {
        let mutex = std::sync::Arc::new(tokio::sync::Mutex::new(()));
        let held = mutex.clone().lock_owned().await;
        let release = tokio::spawn(async move {
            tokio::time::sleep(Duration::from_millis(5)).await;
            drop(held);
        });
        let control = ConnectionControl::default();
        let attempt = control.begin().unwrap();
        let _acquired = attempt
            .acquire(&mutex, Instant::now() + Duration::from_secs(1))
            .await
            .unwrap();
        release.await.unwrap();
        assert!(!attempt.token.is_cancelled());
    }
}
