use std::collections::HashMap;
use std::fs;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::time::{SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};
use tokio::process::Command;

use crate::data_dir;

const MANAGER_CONFIG_FILE: &str = "server-manager.json";
const SERVER_SUBDIR: &str = "server";
pub(crate) const DEFAULT_SERVER_INDEX_URL: &str =
    "https://raw.githubusercontent.com/eucli-projects/compute-pilot/main/catalog.json";
const SERVER_CATALOG_ID: &str = "compute-pilotd";

#[cfg(target_os = "windows")]
const CREATE_NO_WINDOW: u32 = 0x08000000;

#[derive(Clone, Debug, Default, Deserialize, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct ServerManagerConfig {
    #[serde(default)]
    pub(crate) release_index_url: String,
    #[serde(default)]
    pub(crate) custom_binary_path: String,
    #[serde(default)]
    pub(crate) installed_version: Option<String>,
    #[serde(default)]
    pub(crate) last_checked_at: Option<String>,
    #[serde(default)]
    pub(crate) last_known_latest: Option<String>,
}

#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct ResolvedServerBinary {
    pub(crate) path: PathBuf,
    pub(crate) source: &'static str,
}

#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct ServerUpdateCheckResult {
    pub(crate) current_version: String,
    pub(crate) latest_version: String,
    pub(crate) update_available: bool,
    pub(crate) platform_key: String,
    pub(crate) download_url: String,
    pub(crate) sha256: Option<String>,
    pub(crate) size_bytes: Option<u64>,
    pub(crate) notes: Option<String>,
    pub(crate) checked_at: String,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct ReleaseIndexManifest {
    #[serde(default)]
    latest: String,
    #[serde(default)]
    notes: Option<String>,
    #[serde(default)]
    platforms: HashMap<String, PlatformArtifact>,
    #[serde(default)]
    releases: Vec<CatalogReleaseEntry>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct CatalogReleaseEntry {
    id: String,
    version: String,
    #[serde(default)]
    notes: Option<String>,
    #[serde(default)]
    description: Option<String>,
    #[serde(default)]
    platforms: HashMap<String, PlatformArtifact>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct PlatformArtifact {
    url: String,
    #[serde(default)]
    sha256: Option<String>,
    #[serde(default)]
    size_bytes: Option<u64>,
}

pub(crate) fn server_exe_name() -> &'static str {
    if cfg!(target_os = "windows") {
        "compute-pilotd.exe"
    } else {
        "compute-pilotd"
    }
}

pub(crate) fn current_platform_key() -> &'static str {
    match (std::env::consts::OS, std::env::consts::ARCH) {
        ("windows", "x86_64") => "windows-x86_64",
        ("windows", "aarch64") => "windows-aarch64",
        ("macos", "aarch64") => "macos-aarch64",
        ("macos", "x86_64") => "macos-x86_64",
        ("linux", "x86_64") => "linux-x86_64",
        ("linux", "aarch64") => "linux-aarch64",
        _ => "unknown",
    }
}

pub(crate) fn load_config(app: &tauri::AppHandle) -> Result<ServerManagerConfig, String> {
    let path = manager_config_path(app)?;
    if !path.is_file() {
        return Ok(ServerManagerConfig::default());
    }
    let text =
        fs::read_to_string(&path).map_err(|e| format!("读取服务器管理配置失败: {e}"))?;
    serde_json::from_str(&text).map_err(|e| format!("解析服务器管理配置失败: {e}"))
}

pub(crate) fn save_config(
    app: &tauri::AppHandle,
    config: &ServerManagerConfig,
) -> Result<(), String> {
    let path = manager_config_path(app)?;
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent).map_err(|e| format!("创建配置目录失败: {e}"))?;
    }
    let payload = serde_json::to_string_pretty(config)
        .map_err(|e| format!("序列化服务器管理配置失败: {e}"))?;
    fs::write(&path, format!("{payload}\n"))
        .map_err(|e| format!("保存服务器管理配置失败: {e}"))
}

pub(crate) fn managed_binary_path(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    let base = data_dir::resolve_data_dir(app)?;
    Ok(base.join(SERVER_SUBDIR).join(server_exe_name()))
}

/// 纯轻量外壳仅从当前便携数据目录的 `server/` 托管目录（或显式自定义路径）解析服务端，
/// 严禁随包夹带或自动回退读取程序同级目录的内置服务端，确保全新安装处于干净的未安装态。
pub(crate) fn resolve_server_binary(
    app: &tauri::AppHandle,
) -> Result<Option<ResolvedServerBinary>, String> {
    let config = load_config(app).unwrap_or_default();
    let custom = config.custom_binary_path.trim();
    if !custom.is_empty() {
        let custom_path = PathBuf::from(custom);
        if custom_path.is_file() {
            return Ok(Some(ResolvedServerBinary {
                path: custom_path,
                source: "custom",
            }));
        }
    }

    let managed = managed_binary_path(app)?;
    if managed.is_file() {
        return Ok(Some(ResolvedServerBinary {
            path: managed,
            source: "managed",
        }));
    }

    Ok(None)
}

pub(crate) async fn check_update(
    app: &tauri::AppHandle,
    current_version: &str,
) -> Result<ServerUpdateCheckResult, String> {
    let mut config = load_config(app)?;
    let index_url = if config.release_index_url.trim().is_empty() {
        DEFAULT_SERVER_INDEX_URL.to_string()
    } else {
        config.release_index_url.trim().to_string()
    };
    let body = fetch_text(&index_url).await?;
    let result = parse_release_index(&body, current_version, current_platform_key())?;

    config.last_checked_at = Some(result.checked_at.clone());
    config.last_known_latest = Some(result.latest_version.clone());
    let _ = save_config(app, &config);
    Ok(result)
}

pub(crate) async fn download_update_to_staging(
    app: &tauri::AppHandle,
    download_url: &str,
    expected_sha256: Option<&str>,
    expected_size_bytes: Option<u64>,
) -> Result<(PathBuf, PathBuf), String> {
    let target = managed_binary_path(app)?;
    if let Some(parent) = target.parent() {
        fs::create_dir_all(parent).map_err(|e| format!("创建托管服务端目录失败: {e}"))?;
    }
    let staged = target.with_extension("part");
    let _ = fs::remove_file(&staged);
    download_to_file(download_url, &staged).await?;

    let meta = fs::metadata(&staged).map_err(|e| format!("检查已下载服务端失败: {e}"))?;
    if meta.len() == 0 {
        let _ = fs::remove_file(&staged);
        return Err("下载的服务端文件为空".to_string());
    }
    if let Some(expected_size) = expected_size_bytes.filter(|&n| n > 0) {
        if meta.len() != expected_size {
            let _ = fs::remove_file(&staged);
            return Err(format!(
                "服务端安装包字节长度校验失败: 期望 {expected_size}，实际 {}",
                meta.len()
            ));
        }
    }

    if let Some(expected) = expected_sha256.map(str::trim).filter(|s| !s.is_empty()) {
        let actual = sha256_file(&staged)?;
        if !actual.eq_ignore_ascii_case(expected) {
            let _ = fs::remove_file(&staged);
            return Err(format!(
                "服务端安装包 SHA-256 校验失败: 期望 {expected}，实际 {actual}"
            ));
        }
    }

    Ok((staged, target))
}

pub(crate) fn commit_staged_binary(
    app: &tauri::AppHandle,
    staged: &Path,
    target: &Path,
    installed_version: &str,
) -> Result<(), String> {
    let backup = target.with_extension("prev");
    let _ = fs::remove_file(&backup);
    if target.is_file() {
        fs::rename(target, &backup).map_err(|e| format!("备份旧版服务端失败: {e}"))?;
    }
    if let Err(err) = fs::rename(staged, target) {
        if backup.is_file() {
            let _ = fs::rename(&backup, target);
        }
        return Err(format!("替换新版服务端失败: {err}"));
    }
    let _ = fs::remove_file(&backup);

    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(target, fs::Permissions::from_mode(0o755));
    }

    let mut config = load_config(app).unwrap_or_default();
    config.installed_version = Some(installed_version.trim().to_string());
    config.last_known_latest = Some(installed_version.trim().to_string());
    save_config(app, &config)
}

pub(crate) fn clear_managed_binary(app: &tauri::AppHandle) -> Result<(), String> {
    let target = managed_binary_path(app)?;
    if target.is_file() {
        fs::remove_file(&target).map_err(|e| format!("移除托管新版服务端失败: {e}"))?;
    }
    let mut config = load_config(app).unwrap_or_default();
    config.installed_version = None;
    save_config(app, &config)
}

fn manager_config_path(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    let base = data_dir::resolve_data_dir(app)?;
    Ok(base.join(SERVER_SUBDIR).join(MANAGER_CONFIG_FILE))
}

fn parse_release_index(
    json_text: &str,
    current_version: &str,
    platform_key: &str,
) -> Result<ServerUpdateCheckResult, String> {
    let manifest: ReleaseIndexManifest =
        serde_json::from_str(json_text).map_err(|e| format!("解析发布索引 JSON 失败: {e}"))?;

    // Support both eucli-release aggregate-array catalog.json (`releases`) and legacy `{ latest, platforms }`
    let (latest, notes, artifact) = if !manifest.releases.is_empty() {
        let entry = manifest
            .releases
            .iter()
            .find(|r| r.id == SERVER_CATALOG_ID)
            .or_else(|| manifest.releases.first())
            .ok_or_else(|| format!("发布索引中未找到 {SERVER_CATALOG_ID} 条目"))?;
        let art = entry
            .platforms
            .get(platform_key)
            .ok_or_else(|| format!("发布索引中未找到当前平台产物: {platform_key}"))?;
        let note = entry.notes.clone().or_else(|| entry.description.clone());
        (entry.version.trim().to_string(), note, art)
    } else {
        let ver = manifest.latest.trim().to_string();
        let art = manifest
            .platforms
            .get(platform_key)
            .ok_or_else(|| format!("发布索引中未找到当前平台产物: {platform_key}"))?;
        (ver, manifest.notes.clone(), art)
    };

    if latest.is_empty() {
        return Err("发布索引缺少版本号".to_string());
    }
    let download_url = artifact.url.trim().to_string();
    if download_url.is_empty() {
        return Err(format!("平台 {platform_key} 的下载地址为空"));
    }
    Ok(ServerUpdateCheckResult {
        current_version: current_version.trim().to_string(),
        latest_version: latest.clone(),
        update_available: is_newer_version(current_version, &latest),
        platform_key: platform_key.to_string(),
        download_url,
        sha256: artifact.sha256.clone(),
        size_bytes: artifact.size_bytes,
        notes,
        checked_at: now_unix_iso_like(),
    })
}

pub(crate) fn is_newer_version(current: &str, latest: &str) -> bool {
    let parse = |raw: &str| -> Option<(u64, u64, u64)> {
        let cleaned = raw.trim().trim_start_matches('v').trim_start_matches('V');
        let core = cleaned.split('-').next().unwrap_or(cleaned);
        let mut parts = core.split('.');
        let major = parts.next()?.parse::<u64>().ok()?;
        let minor = parts.next().unwrap_or("0").parse::<u64>().ok()?;
        let patch = parts.next().unwrap_or("0").parse::<u64>().ok()?;
        Some((major, minor, patch))
    };
    match (parse(current), parse(latest)) {
        (Some(cur), Some(lat)) => lat > cur,
        _ => current.trim() != latest.trim(),
    }
}

async fn fetch_text(url: &str) -> Result<String, String> {
    if let Some(local) = decode_file_url(url) {
        return fs::read_to_string(&local)
            .map_err(|e| format!("读取本地发布索引失败 ({}): {e}", local.display()));
    }
    validate_download_url(url)?;
    let mut cmd = Command::new(curl_bin());
    cmd.args([
        "-fsSL",
        "--connect-timeout",
        "15",
        "--max-time",
        "45",
        url,
    ]);
    hide_console(&mut cmd);
    let output = cmd
        .output()
        .await
        .map_err(|e| format!("执行 curl 获取发布索引失败: {e}"))?;
    if !output.status.success() {
        let err = String::from_utf8_lossy(&output.stderr).trim().to_string();
        return Err(format!("获取发布索引失败: {err}"));
    }
    String::from_utf8(output.stdout).map_err(|e| format!("发布索引内容不是有效 UTF-8: {e}"))
}

async fn download_to_file(url: &str, dest: &Path) -> Result<(), String> {
    if let Some(local) = decode_file_url(url) {
        fs::copy(&local, dest)
            .map_err(|e| format!("复制本地安装包失败 ({}): {e}", local.display()))?;
        return Ok(());
    }
    validate_download_url(url)?;
    let mut cmd = Command::new(curl_bin());
    cmd.args([
        "-fsSL",
        "--connect-timeout",
        "20",
        "--max-time",
        "300",
        "-o",
    ]);
    cmd.arg(dest);
    cmd.arg(url);
    hide_console(&mut cmd);
    let output = cmd
        .output()
        .await
        .map_err(|e| format!("执行 curl 下载服务端失败: {e}"))?;
    if !output.status.success() {
        let err = String::from_utf8_lossy(&output.stderr).trim().to_string();
        return Err(format!("下载服务端失败: {err}"));
    }
    Ok(())
}

fn validate_download_url(url: &str) -> Result<(), String> {
    let trimmed = url.trim();
    if trimmed.starts_with("https://")
        || trimmed.starts_with("http://127.0.0.1:")
        || trimmed.starts_with("http://localhost:")
    {
        return Ok(());
    }
    Err("下载地址仅允许 https://、本机 http://127.0.0.1 或 file://".to_string())
}

fn decode_file_url(url: &str) -> Option<PathBuf> {
    let rest = url.trim().strip_prefix("file://")?;
    let trimmed = rest.strip_prefix("localhost").unwrap_or(rest);
    if cfg!(target_os = "windows") {
        let stripped = trimmed.strip_prefix('/').unwrap_or(trimmed);
        Some(PathBuf::from(stripped.replace('/', "\\")))
    } else {
        Some(PathBuf::from(trimmed))
    }
}

fn curl_bin() -> &'static str {
    if cfg!(target_os = "windows") {
        "curl.exe"
    } else {
        "curl"
    }
}

fn hide_console(cmd: &mut Command) {
    #[cfg(target_os = "windows")]
    {
        cmd.creation_flags(CREATE_NO_WINDOW);
    }
    #[cfg(not(target_os = "windows"))]
    {
        let _ = cmd;
    }
}

fn now_unix_iso_like() -> String {
    let secs = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    format!("unix:{secs}")
}

pub(crate) fn sha256_file(path: &Path) -> Result<String, String> {
    let mut file = fs::File::open(path).map_err(|e| format!("打开文件计算校验和失败: {e}"))?;
    let mut hasher = Sha256::new();
    let mut buf = [0u8; 32 * 1024];
    loop {
        let n = file
            .read(&mut buf)
            .map_err(|e| format!("读取文件计算校验和失败: {e}"))?;
        if n == 0 {
            break;
        }
        hasher.update(&buf[..n]);
    }
    Ok(hasher.finalize_hex())
}

struct Sha256 {
    state: [u32; 8],
    buffer: [u8; 64],
    buffer_len: usize,
    total_bits: u64,
}

impl Sha256 {
    const K: [u32; 64] = [
        0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4,
        0xab1c5ed5, 0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe,
        0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f,
        0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7,
        0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc,
        0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85, 0xa2bfe8a1, 0xa81a664b,
        0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116,
        0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
        0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7,
        0xc67178f2,
    ];

    fn new() -> Self {
        Self {
            state: [
                0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c,
                0x1f83d9ab, 0x5be0cd19,
            ],
            buffer: [0u8; 64],
            buffer_len: 0,
            total_bits: 0,
        }
    }

    fn update(&mut self, mut data: &[u8]) {
        self.total_bits = self.total_bits.wrapping_add((data.len() as u64) * 8);
        if self.buffer_len > 0 {
            let take = (64 - self.buffer_len).min(data.len());
            self.buffer[self.buffer_len..self.buffer_len + take].copy_from_slice(&data[..take]);
            self.buffer_len += take;
            data = &data[take..];
            if self.buffer_len == 64 {
                let block = self.buffer;
                self.compress(&block);
                self.buffer_len = 0;
            }
        }
        while data.len() >= 64 {
            let mut block = [0u8; 64];
            block.copy_from_slice(&data[..64]);
            self.compress(&block);
            data = &data[64..];
        }
        if !data.is_empty() {
            self.buffer[..data.len()].copy_from_slice(data);
            self.buffer_len = data.len();
        }
    }

    fn compress(&mut self, block: &[u8; 64]) {
        let mut w = [0u32; 64];
        for i in 0..16 {
            w[i] = u32::from_be_bytes([
                block[i * 4],
                block[i * 4 + 1],
                block[i * 4 + 2],
                block[i * 4 + 3],
            ]);
        }
        for i in 16..64 {
            let s0 = w[i - 15].rotate_right(7) ^ w[i - 15].rotate_right(18) ^ (w[i - 15] >> 3);
            let s1 = w[i - 2].rotate_right(17) ^ w[i - 2].rotate_right(19) ^ (w[i - 2] >> 10);
            w[i] = w[i - 16]
                .wrapping_add(s0)
                .wrapping_add(w[i - 7])
                .wrapping_add(s1);
        }

        let [mut a, mut b, mut c, mut d, mut e, mut f, mut g, mut h] = self.state;
        for (i, &wi) in w.iter().enumerate() {
            let s1 = e.rotate_right(6) ^ e.rotate_right(11) ^ e.rotate_right(25);
            let ch = (e & f) ^ ((!e) & g);
            let temp1 = h
                .wrapping_add(s1)
                .wrapping_add(ch)
                .wrapping_add(Self::K[i])
                .wrapping_add(wi);
            let s0 = a.rotate_right(2) ^ a.rotate_right(13) ^ a.rotate_right(22);
            let maj = (a & b) ^ (a & c) ^ (b & c);
            let temp2 = s0.wrapping_add(maj);

            h = g;
            g = f;
            f = e;
            e = d.wrapping_add(temp1);
            d = c;
            c = b;
            b = a;
            a = temp1.wrapping_add(temp2);
        }

        let next = [a, b, c, d, e, f, g, h];
        for (dst, add) in self.state.iter_mut().zip(next.iter()) {
            *dst = dst.wrapping_add(*add);
        }
    }

    fn finalize_hex(mut self) -> String {
        let total_bits = self.total_bits;
        self.buffer[self.buffer_len] = 0x80;
        self.buffer_len += 1;
        if self.buffer_len > 56 {
            for byte in &mut self.buffer[self.buffer_len..] {
                *byte = 0;
            }
            let block = self.buffer;
            self.compress(&block);
            self.buffer_len = 0;
        }
        for byte in &mut self.buffer[self.buffer_len..56] {
            *byte = 0;
        }
        self.buffer[56..64].copy_from_slice(&total_bits.to_be_bytes());
        let block = self.buffer;
        self.compress(&block);

        let mut hex = String::with_capacity(64);
        for word in self.state {
            use std::fmt::Write;
            let _ = write!(&mut hex, "{word:08x}");
        }
        hex
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sha256_matches_nist_vectors() {
        let mut h1 = Sha256::new();
        h1.update(b"abc");
        assert_eq!(
            h1.finalize_hex(),
            "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
        );

        let mut h2 = Sha256::new();
        h2.update(b"");
        assert_eq!(
            h2.finalize_hex(),
            "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
        );
    }

    #[test]
    fn semver_comparison_works() {
        assert!(is_newer_version("0.3.0", "0.3.1"));
        assert!(is_newer_version("v0.3.0", "v0.4.0"));
        assert!(!is_newer_version("0.3.0", "0.3.0"));
        assert!(!is_newer_version("0.4.0", "0.3.9"));
    }

    #[test]
    fn parse_release_index_selects_platform_and_compares_version() {
        let payload = r#"{
            "latest": "0.3.2",
            "notes": "Add multi-provider support",
            "platforms": {
                "windows-x86_64": {
                    "url": "https://github.com/example/compute-pilot/releases/download/v0.3.2/compute-pilotd.exe",
                    "sha256": "deadbeef"
                }
            }
        }"#;
        let parsed = parse_release_index(payload, "0.3.0", "windows-x86_64").unwrap();
        assert!(parsed.update_available);
        assert_eq!(parsed.latest_version, "0.3.2");
        assert_eq!(parsed.sha256.as_deref(), Some("deadbeef"));
        assert_eq!(parsed.notes.as_deref(), Some("Add multi-provider support"));
    }

    #[test]
    fn parse_eucli_release_catalog_json_works() {
        let payload = r#"{
            "generatedAt": "2026-12-14T10:00:00Z",
            "releases": [
                {
                    "id": "compute-pilotd",
                    "name": "Compute Pilot Server",
                    "version": "0.4.1",
                    "description": "Standalone microkernel server",
                    "platforms": {
                        "windows-x86_64": {
                            "fileName": "compute-pilotd-windows-x86_64.exe",
                            "url": "https://github.com/eucli-projects/compute-pilot/releases/download/compute-pilotd-v0.4.1/compute-pilotd-windows-x86_64.exe",
                            "sha256": "cafebabe",
                            "sizeBytes": 123456
                        }
                    }
                }
            ]
        }"#;
        let parsed = parse_release_index(payload, "0.4.0", "windows-x86_64").unwrap();
        assert!(parsed.update_available);
        assert_eq!(parsed.latest_version, "0.4.1");
        assert_eq!(parsed.sha256.as_deref(), Some("cafebabe"));
    }

    #[test]
    fn rejects_untrusted_http_download_url() {
        assert!(validate_download_url("https://github.com/org/repo/releases/download/v1/bin").is_ok());
        assert!(validate_download_url("http://127.0.0.1:8080/index.json").is_ok());
        assert!(validate_download_url("http://example.com/insecure.exe").is_err());
    }

    #[test]
    fn default_server_index_points_to_static_catalog() {
        assert_eq!(
            DEFAULT_SERVER_INDEX_URL,
            "https://raw.githubusercontent.com/eucli-projects/compute-pilot/main/catalog.json"
        );
    }

    #[test]
    fn clean_install_empty_version_always_detects_remote_release() {
        assert!(is_newer_version("", "0.4.1"));
        assert!(is_newer_version("   ", "0.4.0"));
    }

    #[test]
    fn production_server_updater_never_uses_global_appdata_or_bundled_fallback() {
        let src = include_str!("server_updater.rs");
        let prod = src.split("#[cfg(test)]").next().unwrap_or("");
        assert!(!prod.contains("app_config_dir"), "server_updater.rs 禁止读写全局 app_config_dir");
        assert!(!prod.contains("app_data_dir"), "server_updater.rs 禁止读写全局 app_data_dir");
        assert!(!prod.contains("resource_dir"), "server_updater.rs 禁止回退读取随包夹带服务端");
    }
}
