#![cfg(windows)]

use crate::{
    core::{omni_session, portable_network::NetworkWatch},
    process::AsyncHandler,
};
use clash_verge_logging::{Type, logging};
use std::{
    ffi::c_void,
    sync::{
        OnceLock,
        atomic::{AtomicBool, Ordering},
    },
    time::Duration,
};

const DEVICE_NOTIFY_CALLBACK: u32 = 2;
const PBT_APMSUSPEND: u32 = 4;
const PBT_APMRESUMESUSPEND: u32 = 7;
const PBT_APMRESUMEAUTOMATIC: u32 = 18;

#[repr(C)]
struct DeviceNotifySubscribeParameters {
    callback: unsafe extern "system" fn(*const c_void, u32, *const c_void) -> u32,
    context: *mut c_void,
}

#[link(name = "powrprof")]
unsafe extern "system" {
    fn PowerRegisterSuspendResumeNotification(
        flags: u32,
        recipient: *const DeviceNotifySubscribeParameters,
        registration_handle: *mut *mut c_void,
    ) -> u32;
}

static RESUME_SIGNAL: AtomicBool = AtomicBool::new(false);
static GUARDIAN_STARTED: OnceLock<()> = OnceLock::new();

unsafe extern "system" fn power_callback(_context: *const c_void, event_type: u32, _setting: *const c_void) -> u32 {
    match event_type {
        PBT_APMSUSPEND => {
            RESUME_SIGNAL.store(false, Ordering::Release);
        }
        PBT_APMRESUMEAUTOMATIC | PBT_APMRESUMESUSPEND => {
            RESUME_SIGNAL.store(true, Ordering::Release);
        }
        _ => {}
    }
    0
}

fn register_power_resume_observer() -> bool {
    let params = Box::leak(Box::new(DeviceNotifySubscribeParameters {
        callback: power_callback,
        context: std::ptr::null_mut(),
    }));
    let mut handle: *mut c_void = std::ptr::null_mut();
    let rc = unsafe { PowerRegisterSuspendResumeNotification(DEVICE_NOTIFY_CALLBACK, params, &mut handle) };
    rc == 0 && !handle.is_null()
}

pub(crate) fn start_background_guardian() {
    if GUARDIAN_STARTED.set(()).is_err() {
        return;
    }
    let power_ok = register_power_resume_observer();
    logging!(
        info,
        Type::System,
        "Windows 电源休眠/现代待机唤醒与网卡切换守护已启动 (power_notify={power_ok})"
    );

    AsyncHandler::spawn(|| async move {
        let net_watch = NetworkWatch::start().ok();
        // Drain any initial registration notification.
        if let Some(ref w) = net_watch {
            let _ = w.take_changed();
        }
        let mut interval = tokio::time::interval(Duration::from_secs(2));
        interval.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);

        loop {
            interval.tick().await;
            if crate::core::handle::Handle::global().is_exiting() {
                break;
            }
            let woke = RESUME_SIGNAL.swap(false, Ordering::AcqRel);
            let net_changed = net_watch.as_ref().is_some_and(NetworkWatch::take_changed);
            if !woke && !net_changed {
                continue;
            }
            let trigger = if woke { "power_resume" } else { "interface_change" };
            // Allow Windows Wi-Fi / DHCP / NCSI 2.5s to settle before probing and flushing DNS.
            tokio::time::sleep(Duration::from_millis(2500)).await;
            let _ = RESUME_SIGNAL.swap(false, Ordering::AcqRel);
            if let Some(ref w) = net_watch {
                let _ = w.take_changed();
            }
            if !woke && omni_session::is_own_network_mutation_recent() {
                logging!(
                    debug,
                    Type::Core,
                    "忽略自身隧道/代理变更引发的 Windows interface_change 事件"
                );
                continue;
            }
            if let Err(err) = omni_session::heal_active_session_on_network_or_wake(trigger).await {
                logging!(warn, Type::Core, "Windows 唤醒/切网自动自愈未完成 ({trigger}): {err:#}");
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::register_power_resume_observer;

    #[test]
    fn registers_windows_modern_standby_suspend_resume_callback() {
        assert!(register_power_resume_observer());
    }
}
