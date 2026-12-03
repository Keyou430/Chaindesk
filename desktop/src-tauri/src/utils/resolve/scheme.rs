#[cfg(not(windows))]
use crate::{
    config::{Config, PrfItem, profiles},
    core::{CoreManager, handle, notify::NoticeStatus, timer::Timer},
};
use anyhow::Result;
use clash_verge_logging::{Type, logging};
#[cfg(not(windows))]
use clash_verge_logging::logging_error;
use parking_lot::Mutex;
use percent_encoding::percent_decode_str;
use smartstring::alias::String;
use std::sync::OnceLock;
use tauri::Url;

use crate::utils::{help, window_manager::WindowManager};

static PENDING_DEEP_LINKS: OnceLock<Mutex<Vec<std::string::String>>> = OnceLock::new();

fn pending_slot() -> &'static Mutex<Vec<std::string::String>> {
    PENDING_DEEP_LINKS.get_or_init(|| Mutex::new(Vec::new()))
}

pub(crate) fn is_supported_deep_link(arg: &str) -> bool {
    let lower = arg.trim().to_ascii_lowercase();
    [
        "omniproxy://",
        "clash://",
        "clash-verge://",
        "v2rayng://",
        "vless://",
        "vmess://",
        "ss://",
        "ssr://",
        "trojan://",
        "hy2://",
        "hysteria2://",
        "tuic://",
        "anytls://",
    ]
    .iter()
    .any(|prefix| lower.starts_with(prefix))
}

pub(crate) fn take_pending_deep_links() -> Vec<std::string::String> {
    let mut guard = pending_slot().lock();
    std::mem::take(&mut *guard)
}

fn push_pending_deep_link(item: std::string::String) {
    let mut guard = pending_slot().lock();
    if guard.len() >= 32 {
        guard.remove(0);
    }
    guard.push(item);
}

pub(crate) async fn resolve_scheme(param: &str) -> Result<()> {
    let param_str = if param.starts_with('[') && param.len() > 4 {
        param
            .get(2..param.len() - 2)
            .ok_or_else(|| anyhow::anyhow!("Invalid string slice boundaries"))?
    } else {
        param.trim()
    };
    let masked_deep_link = help::mask_url(param_str);
    logging!(debug, Type::Config, "received deep link: {masked_deep_link}");

    let lower = param_str.to_ascii_lowercase();
    if [
        "vless://",
        "vmess://",
        "ss://",
        "ssr://",
        "trojan://",
        "hy2://",
        "hysteria2://",
        "tuic://",
        "anytls://",
    ]
    .iter()
    .any(|prefix| lower.starts_with(prefix))
    {
        push_pending_deep_link(param_str.to_owned());
        WindowManager::show_main_window().await;
        return Ok(());
    }

    let link_parsed = Url::parse(param_str)
        .map_err(|e| anyhow::anyhow!("failed to parse deep link: {e:?}, param: {masked_deep_link}"))?;

    let Some((url, name)) = extract_subscription_info(&link_parsed) else {
        logging!(
            warn,
            Type::Config,
            "missing url parameter in deep link: {masked_deep_link}"
        );
        return Ok(());
    };

    push_pending_deep_link(url.clone());
    WindowManager::show_main_window().await;

    #[cfg(not(windows))]
    import_subscription(&url, name.as_ref()).await;
    #[cfg(windows)]
    let _ = name;
    Ok(())
}

fn extract_subscription_info(link_parsed: &Url) -> Option<(std::string::String, Option<String>)> {
    if !matches!(link_parsed.scheme(), "clash" | "clash-verge" | "v2rayng" | "omniproxy") {
        return None;
    }

    let name = link_parsed
        .query_pairs()
        .find(|(key, _)| key == "name" || key == "remarks")
        .map(|(_, value)| value.into_owned().into());
    let url = extract_subscription_url(link_parsed)?;
    Some((url, name))
}

fn extract_subscription_url(link_parsed: &Url) -> Option<std::string::String> {
    let query = link_parsed.query()?;
    let prefix = "url=";
    let pos = query.find(prefix)?;
    let raw_url = query[pos + prefix.len()..].trim();
    Some(decode_subscription_url(raw_url))
}

fn decode_subscription_url(raw_url: &str) -> std::string::String {
    // Avoid double-decoding nested subscription URLs; decode only when needed.
    if Url::parse(raw_url).is_ok() {
        return raw_url.to_string();
    }

    let mut candidate = raw_url.to_string();
    for _ in 0..2 {
        let next = percent_decode_str(&candidate).decode_utf8_lossy().to_string();
        if next == candidate {
            break;
        }
        candidate = next;
        if Url::parse(&candidate).is_ok() {
            break;
        }
    }
    candidate
}

#[cfg(not(windows))]
async fn import_subscription(url: &str, name: Option<&String>) {
    let had_current_profile = {
        let profiles = Config::profiles().await;
        profiles.latest_arc().current.is_some()
    };

    let Some(mut item) = fetch_profile_item(url, name).await else {
        return;
    };

    let uid = item.uid.clone().unwrap_or_default();
    if let Err(e) = profiles::profiles_append_item_safe(&mut item).await {
        logging!(error, Type::Config, "failed to import subscription url: {:?}", e);
        Config::profiles().await.discard();
        handle::Handle::notice(NoticeStatus::ImportSubUrlError, e.to_string());
        return;
    }

    if let Err(e) = profiles::profiles_save_file_safe().await {
        logging!(error, Type::Config, "failed to save imported subscription: {e:#}");
        handle::Handle::notice(NoticeStatus::ImportSubUrlError, e.to_string());
        return;
    }
    logging_error!(Type::Timer, Timer::global().refresh().await);
    handle::Handle::notice(
        NoticeStatus::ImportSubUrlOk,
        "", // 空 msg 传入，我们不希望导致 后端-前端-后端 死循环，这里只做提醒。
    );

    post_import_updates(&uid, had_current_profile).await;
}

#[cfg(not(windows))]
async fn fetch_profile_item(url: &str, name: Option<&String>) -> Option<PrfItem> {
    match PrfItem::from_url(url, name, None, None).await {
        Ok(item) => Some(item),
        Err(e) => {
            logging!(error, Type::Config, "failed to parse profile from url: {:?}", e);
            handle::Handle::notice(NoticeStatus::ImportSubUrlError, e.to_string());
            None
        }
    }
}

#[cfg(not(windows))]
async fn post_import_updates(uid: &String, had_current_profile: bool) {
    handle::Handle::refresh_verge();
    handle::Handle::notify_profile_changed(uid);

    let should_update_core = if uid.is_empty() || had_current_profile {
        false
    } else {
        let profiles = Config::profiles().await;
        profiles.latest_arc().current.as_ref() == Some(uid)
    };

    if should_update_core {
        refresh_core_config().await;
    }
}

#[cfg(not(windows))]
async fn refresh_core_config() {
    logging!(
        info,
        Type::Config,
        "Deep link import set current profile; refreshing core config"
    );
    match CoreManager::global().update_config_forced().await {
        Ok(outcome) if outcome.is_valid() => handle::Handle::refresh_clash(),
        Ok(outcome) => {
            let message = outcome.to_string();
            logging!(warn, Type::Config, "Apply config failed: {}", message);
            handle::Handle::notice(NoticeStatus::ConfigValidateError, message);
        }
        Err(err) => {
            logging!(error, Type::Config, "Apply config error: {err:#}");
            handle::Handle::notice(NoticeStatus::UpdateFailed, format!("{err}"));
        }
    }
}
