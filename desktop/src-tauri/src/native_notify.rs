use std::process::Command;

#[cfg(target_os = "windows")]
use std::os::windows::process::CommandExt;

#[cfg(target_os = "windows")]
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

#[cfg(target_os = "windows")]
const APP_USER_MODEL_ID: &str = "com.fastwindow.computepilot";

#[cfg(target_os = "windows")]
const APP_DISPLAY_NAME: &str = "Compute Pilot";

fn sanitize_notification_field(input: &str, max_chars: usize) -> String {
    let collapsed = input
        .lines()
        .map(str::trim)
        .filter(|line| !line.is_empty())
        .collect::<Vec<_>>()
        .join(" ");
    collapsed.chars().take(max_chars).collect()
}

#[cfg(target_os = "windows")]
fn send_windows_toast(title: &str, body: &str) -> Result<(), String> {
    const PS_SCRIPT: &str = r#"
$ErrorActionPreference = 'Stop'
$appId = $env:CP_NOTIFY_APP_ID
$displayName = $env:CP_NOTIFY_APP_NAME
$title = $env:CP_NOTIFY_TITLE
$body = $env:CP_NOTIFY_BODY

try {
  $regPath = "HKCU:\Software\Classes\AppUserModelId\$appId"
  if (-not (Test-Path $regPath)) {
    New-Item -Path $regPath -Force | Out-Null
  }
  New-ItemProperty -Path $regPath -Name 'DisplayName' -Value $displayName -PropertyType String -Force | Out-Null

  [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
  [Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null

  $escTitle = [System.Security.SecurityElement]::Escape($title)
  $escBody = [System.Security.SecurityElement]::Escape($body)
  $xmlString = "<toast><visual><binding template=`"ToastGeneric`"><text>$escTitle</text><text>$escBody</text></binding></visual></toast>"

  $xml = New-Object Windows.Data.Xml.Dom.XmlDocument
  $xml.LoadXml($xmlString)
  $toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
  [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show($toast)
} catch {
  Add-Type -AssemblyName System.Windows.Forms
  Add-Type -AssemblyName System.Drawing
  $notify = New-Object System.Windows.Forms.NotifyIcon
  $notify.Icon = [System.Drawing.SystemIcons]::Information
  $notify.Visible = $true
  $notify.ShowBalloonTip(5000, $title, $body, [System.Windows.Forms.ToolTipIcon]::Info)
  Start-Sleep -Milliseconds 1200
  $notify.Dispose()
}
"#;

    let output = Command::new("powershell.exe")
        .args([
            "-NoProfile",
            "-NonInteractive",
            "-ExecutionPolicy",
            "Bypass",
            "-Command",
            PS_SCRIPT,
        ])
        .env("CP_NOTIFY_APP_ID", APP_USER_MODEL_ID)
        .env("CP_NOTIFY_APP_NAME", APP_DISPLAY_NAME)
        .env("CP_NOTIFY_TITLE", title)
        .env("CP_NOTIFY_BODY", body)
        .creation_flags(CREATE_NO_WINDOW)
        .output()
        .map_err(|e| format!("发送系统通知失败: {e}"))?;

    if !output.status.success() {
        let stderr = String::from_utf8_lossy(&output.stderr).trim().to_string();
        return Err(if stderr.is_empty() {
            format!("发送系统通知退出码异常: {}", output.status)
        } else {
            format!("发送系统通知失败: {stderr}")
        });
    }
    Ok(())
}

#[cfg(not(target_os = "windows"))]
fn send_windows_toast(_title: &str, _body: &str) -> Result<(), String> {
    let _ = Command::new("true");
    Ok(())
}

#[tauri::command]
pub async fn send_system_notification(title: String, body: String) -> Result<(), String> {
    let clean_title = sanitize_notification_field(&title, 120);
    let clean_body = sanitize_notification_field(&body, 280);
    if clean_body.is_empty() {
        return Ok(());
    }
    let effective_title = if clean_title.is_empty() {
        "Compute Pilot".to_string()
    } else {
        clean_title
    };

    tauri::async_runtime::spawn_blocking(move || send_windows_toast(&effective_title, &clean_body))
        .await
        .map_err(|e| format!("系统通知任务执行异常: {e}"))?
}

#[cfg(test)]
mod tests {
    use super::sanitize_notification_field;

    #[test]
    fn sanitize_collapses_lines_and_truncates_utf8_safely() {
        assert_eq!(
            sanitize_notification_field("  第一行 \n\n  第二行  ", 20),
            "第一行 第二行"
        );
        assert_eq!(sanitize_notification_field("中文测试标题超出截断", 4), "中文测试");
        assert_eq!(sanitize_notification_field("   \n\t  ", 10), "");
    }
}
