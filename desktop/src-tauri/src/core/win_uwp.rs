#![cfg(target_os = "windows")]

use crate::utils::dirs;
use anyhow::Result;
use deelevate::{PrivilegeLevel, Token};
use runas::Command as RunasCommand;
use std::process::Command as StdCommand;

pub fn invoke_uwptools() -> Result<()> {
    if let Ok(resource_dir) = dirs::app_resources_dir() {
        let tool_path = resource_dir.join("enableLoopback.exe");
        if tool_path.is_file() {
            let token = Token::with_current_process()?;
            let level = token.privilege_level()?;
            match level {
                PrivilegeLevel::NotPrivileged => {
                    let _ = RunasCommand::new(tool_path).status()?;
                }
                _ => {
                    let _ = StdCommand::new(tool_path).status()?;
                }
            }
            return Ok(());
        }
    }

    // Zero-external-binary fallback: exempt common Microsoft Store & Windows system containers natively.
    let containers = crate::core::win_optimize::list_uwp_containers()?;
    for item in containers {
        let lower = item.package_family.to_ascii_lowercase();
        if !item.loopback_exempt
            && (lower.contains("windowsstore")
                || lower.contains("microsoft.storepurchaseapp")
                || lower.contains("microsoft.xbox")
                || lower.contains("microsoft.windowsterminal"))
        {
            let _ = crate::core::win_optimize::set_uwp_loopback_exemption(&item.sid, true);
        }
    }
    Ok(())
}
