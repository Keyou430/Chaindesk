pub mod auto_backup;
pub mod autostart;
pub mod backup;
#[cfg(windows)]
pub(crate) mod chain_diagnostic;
pub(crate) mod chain_probe;
pub mod hotkey;
pub mod lightweight;
pub mod listener;
pub mod logger;
pub mod manager;
#[cfg(target_os = "macos")]
pub mod network_watch;
pub mod notify;
pub(crate) mod omni_audit;
pub(crate) mod omni_conflict;
pub(crate) mod omni_enhance;
pub(crate) mod omni_precheck;
pub(crate) mod omni_session;
mod omni_session_transaction;
pub(crate) mod omni_tun;
pub(crate) mod omni_tun_service;
pub(crate) mod omnicore_bridge;
pub(crate) mod owner_identity;
#[cfg(windows)]
pub(crate) mod portable;
#[cfg(windows)]
pub(crate) mod portable_network;
#[cfg(windows)]
pub(crate) mod portable_proxy;
#[cfg(windows)]
pub(crate) mod process_identity;
pub mod proxy_control;
pub(crate) mod proxy_intent;
pub mod proxy_view;
#[cfg(windows)]
pub(crate) mod proxy_watchdog;
pub mod runstate;
pub(crate) mod runtime_bundle;
pub mod service;
pub mod sysopt;
pub mod timer;
pub mod tray;
pub mod updater;
pub mod validate;
pub(crate) mod win_optimize;
#[cfg(windows)]
pub(crate) mod win_power_network;
pub mod win_uwp;
pub(crate) mod xray_coprocessor;

pub use self::{manager::CoreManager, timer::Timer, updater::SilentUpdater};
pub use notify::{handle, notification};
