#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod app_layout;
mod backend_lifecycle;
mod backend_sidecar;
mod control_server;
mod data_dir;
mod external_link_guard;
mod fw_window;
mod launch_config;
mod native_dialog;
mod native_notify;
mod server_updater;
mod shutdown;
mod single_instance;
mod standalone_tray;

use backend_sidecar::{start_backend, BackendEndpoint, BackendState};
use control_server::{
    available_commands, random_token, start_control_server, ControlServerConfig, APP_ID,
};
use data_dir::DataDirStatus;
use fw_window::{
    app_ready, apply_fw_args, fw_initial_command, fw_launch_info, install_window_policy,
    parse_fw_args, report_available_commands, take_shutdown_requested, FwWindowState,
};
use serde::Serialize;
use server_updater::{ServerManagerConfig, ServerUpdateCheckResult};
use shutdown::ShutdownState;
use std::sync::Arc;
use tauri::{Manager, WindowEvent};

#[derive(Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct ManagedServerStatus {
    running: bool,
    server_installed: bool,
    phase: &'static str,
    binary_path: Option<String>,
    binary_source: Option<&'static str>,
    managed_binary_installed: bool,
    running_version: String,
    ws_url: Option<String>,
    http_url: Option<String>,
    runtime_error: Option<String>,
    platform_key: &'static str,
    default_release_index_url: &'static str,
    config: ServerManagerConfig,
}

async fn build_server_status(
    app: &tauri::AppHandle,
    state: &Arc<BackendState>,
) -> ManagedServerStatus {
    let running = state.is_running().await;
    let endpoint = state.current_endpoint();
    let runtime_error = state.runtime_error();
    let resolved = server_updater::resolve_server_binary(app).ok().flatten();
    let server_installed = resolved.is_some();
    let config = server_updater::load_config(app).unwrap_or_default();
    let managed_installed = server_updater::managed_binary_path(app)
        .map(|p| p.is_file())
        .unwrap_or(false);

    let phase = if running && endpoint.is_some() {
        "ready"
    } else if running {
        "starting"
    } else if runtime_error.is_some() {
        "failed"
    } else if !server_installed {
        "not_installed"
    } else {
        "stopped"
    };

    let running_version = endpoint
        .as_ref()
        .map(|ep| ep.server_version.clone())
        .or_else(|| {
            if server_installed {
                config.installed_version.clone()
            } else {
                None
            }
        })
        .unwrap_or_default();

    ManagedServerStatus {
        running,
        server_installed,
        phase,
        binary_path: resolved.as_ref().map(|r| r.path.display().to_string()),
        binary_source: resolved.as_ref().map(|r| r.source),
        managed_binary_installed: managed_installed,
        running_version,
        ws_url: endpoint.as_ref().map(|ep| ep.url.clone()),
        http_url: endpoint.as_ref().map(|ep| ep.http_url.clone()),
        runtime_error,
        platform_key: server_updater::current_platform_key(),
        default_release_index_url: server_updater::DEFAULT_SERVER_INDEX_URL,
        config,
    }
}

#[tauri::command]
async fn backend_endpoint(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<BackendEndpoint, String> {
    let state_inner = state.inner().clone();
    if let Err(error) = start_backend(app, state_inner).await {
        state.set_runtime_error(error.clone());
        return Err(error);
    }
    state.endpoint().await
}

#[tauri::command]
async fn server_status(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<ManagedServerStatus, String> {
    Ok(build_server_status(&app, state.inner()).await)
}

#[tauri::command]
async fn start_server(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<ManagedServerStatus, String> {
    let state_inner = state.inner().clone();
    if let Err(error) = start_backend(app.clone(), state_inner).await {
        state.set_runtime_error(error.clone());
        return Err(error);
    }
    let _ = state.endpoint().await?;
    Ok(build_server_status(&app, state.inner()).await)
}

#[tauri::command]
async fn stop_server(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<ManagedServerStatus, String> {
    state.stop().await;
    state.clear_runtime_state();
    Ok(build_server_status(&app, state.inner()).await)
}

#[tauri::command]
async fn restart_backend(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<DataDirStatus, String> {
    state.stop().await;
    state.clear_runtime_state();
    let state_inner = state.inner().clone();
    if let Err(error) = start_backend(app.clone(), state_inner).await {
        state.set_runtime_error(error.clone());
        return Err(error);
    }
    let _ = state.endpoint().await?;
    data_dir::data_dir_status(&app, None)
}

#[tauri::command]
async fn server_update_config_save(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
    release_index_url: String,
    custom_binary_path: String,
) -> Result<ManagedServerStatus, String> {
    let mut config = server_updater::load_config(&app).unwrap_or_default();
    config.release_index_url = release_index_url.trim().to_string();
    config.custom_binary_path = custom_binary_path.trim().to_string();
    server_updater::save_config(&app, &config)?;
    Ok(build_server_status(&app, state.inner()).await)
}

#[tauri::command]
async fn server_check_update(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<ServerUpdateCheckResult, String> {
    let status = build_server_status(&app, state.inner()).await;
    server_updater::check_update(&app, &status.running_version).await
}

#[tauri::command]
async fn server_download_update(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<ManagedServerStatus, String> {
    let status = build_server_status(&app, state.inner()).await;
    let check = server_updater::check_update(&app, &status.running_version).await?;
    let (staged, target) = server_updater::download_update_to_staging(
        &app,
        &check.download_url,
        check.sha256.as_deref(),
        check.size_bytes,
    )
    .await?;

    state.stop().await;
    state.clear_runtime_state();
    server_updater::commit_staged_binary(&app, &staged, &target, &check.latest_version)?;

    let state_inner = state.inner().clone();
    if let Err(error) = start_backend(app.clone(), state_inner).await {
        state.set_runtime_error(error.clone());
        return Err(error);
    }
    let _ = state.endpoint().await?;
    Ok(build_server_status(&app, state.inner()).await)
}

#[tauri::command]
async fn server_clear_managed_binary(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<ManagedServerStatus, String> {
    state.stop().await;
    state.clear_runtime_state();
    server_updater::clear_managed_binary(&app)?;
    Ok(build_server_status(&app, state.inner()).await)
}

#[tauri::command]
fn data_dir_status(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<DataDirStatus, String> {
    data_dir::data_dir_status(&app, state.runtime_error())
}

#[tauri::command]
async fn pick_data_dir(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<Option<DataDirStatus>, String> {
    let Some(path) = native_dialog::run_file_dialog(&app, |dialog| {
        dialog
            .set_title("选择 Compute Pilot 数据目录")
            .pick_folder()
    })?
    else {
        return Ok(None);
    };
    data_dir::save_data_dir(&app, &path)?;
    state.stop().await;
    state.clear_runtime_state();
    if matches!(server_updater::resolve_server_binary(&app), Ok(Some(_))) {
        let state_inner = state.inner().clone();
        if let Err(error) = start_backend(app.clone(), state_inner).await {
            state.set_runtime_error(error.clone());
            return Err(error);
        }
    }
    Ok(Some(data_dir::data_dir_status(&app, None)?))
}

#[tauri::command]
async fn reset_data_dir(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<BackendState>>,
) -> Result<DataDirStatus, String> {
    data_dir::clear_data_dir(&app)?;
    state.stop().await;
    state.clear_runtime_state();
    if matches!(server_updater::resolve_server_binary(&app), Ok(Some(_))) {
        let state_inner = state.inner().clone();
        if let Err(error) = start_backend(app.clone(), state_inner).await {
            state.set_runtime_error(error.clone());
            return Err(error);
        }
    }
    data_dir::data_dir_status(&app, None)
}

#[tauri::command]
fn hide_to_tray(
    app: tauri::AppHandle,
    state: tauri::State<'_, Arc<FwWindowState>>,
) -> Result<(), String> {
    let window = native_dialog::main_window(&app)?;
    fw_window::hide_to_tray(&window, &state).map_err(|e| format!("隐藏窗口失败: {e}"))
}

fn desktop_identifier() -> &'static str {
    #[cfg(debug_assertions)]
    {
        "com.fastwindow.computepilot.dev"
    }
    #[cfg(not(debug_assertions))]
    {
        "com.fastwindow.computepilot"
    }
}

fn main() {
    launch_config::sanitize_webview_env();
    let fw_args = parse_fw_args();
    let launch = match launch_config::init() {
        Ok(config) => config,
        Err(error) => {
            eprintln!("[compute-pilot-desktop] {error}");
            std::process::exit(1);
        }
    };
    let desktop_identifier = launch.desktop_identifier(desktop_identifier());
    let webview_data_dir = match launch.prepare_webview_data_dir() {
        Ok(dir) => dir,
        Err(error) => {
            eprintln!("[compute-pilot-desktop] {error}");
            std::process::exit(1);
        }
    };
    if single_instance::forward_to_existing_instance(&fw_args, &desktop_identifier) {
        return;
    }

    #[cfg(debug_assertions)]
    let context = tauri::generate_context!("tauri.conf.dev.json");
    #[cfg(not(debug_assertions))]
    let context = tauri::generate_context!("tauri.conf.json");

    let backend_state = Arc::new(BackendState::default());
    let backend_state_setup = backend_state.clone();
    let window_state = Arc::new(FwWindowState::default());
    let window_state_setup = window_state.clone();
    let shutdown_state = ShutdownState::new(
        backend_state.clone(),
        window_state.clone(),
        desktop_identifier.clone(),
    );
    let shutdown_state_setup = shutdown_state.clone();
    let shutdown_state_for_run = shutdown_state.clone();

    tauri::Builder::default()
        .plugin(external_link_guard::plugin())
        .manage(backend_state)
        .manage(window_state)
        .invoke_handler(tauri::generate_handler![
            backend_endpoint,
            server_status,
            start_server,
            stop_server,
            restart_backend,
            server_update_config_save,
            server_check_update,
            server_download_update,
            server_clear_managed_binary,
            data_dir_status,
            pick_data_dir,
            reset_data_dir,
            hide_to_tray,
            native_notify::send_system_notification,
            external_link_guard::open_external_url,
            app_ready,
            fw_initial_command,
            fw_launch_info
        ])
        .setup(move |app| {
            fw_window::create_main_window(app.handle(), Some(&webview_data_dir))?;
            let window = app
                .get_webview_window("main")
                .expect("main window not found");
            let shutdown_for_tray = shutdown_state_setup.clone();
            standalone_tray::install_standalone_tray(
                app,
                &fw_args,
                window_state_setup.clone(),
                Arc::new(move |app| shutdown_for_tray.shutdown(app)),
            )?;

            let standalone_launch = !fw_args.launched;
            let app_handle_for_close = app.handle().clone();
            let window_state_for_close = window_state_setup.clone();
            let shutdown_for_close = shutdown_state_setup.clone();
            window.on_window_event(move |event| {
                if let WindowEvent::CloseRequested { api, .. } = event {
                    if standalone_launch && !take_shutdown_requested(&window_state_for_close) {
                        api.prevent_close();
                        if let Some(window) = app_handle_for_close.get_webview_window("main") {
                            let _ = fw_window::hide_to_tray(&window, &window_state_for_close);
                        }
                    } else {
                        api.prevent_close();
                        shutdown_for_close.shutdown(app_handle_for_close.clone());
                    }
                }
            });

            install_window_policy(&window, &fw_args, window_state_setup.clone());
            apply_fw_args(&window, &fw_args, &window_state_setup);
            start_control_server(
                app.handle().clone(),
                window_state_setup.clone(),
                ControlServerConfig {
                    name: "fw-compute-pilot-desktop-control",
                    app_id: APP_ID,
                    server_id: "fw-control",
                    bind_addr: "127.0.0.1:0",
                    token: random_token("pilot-control"),
                    announce_to_stdout: true,
                },
            )?;
            single_instance::start_single_instance_server(
                app.handle().clone(),
                window_state_setup.clone(),
                &desktop_identifier,
            )?;
            report_available_commands(serde_json::json!(available_commands()));

            let handle = app.handle().clone();
            let state = backend_state_setup.clone();
            tauri::async_runtime::spawn(async move {
                if matches!(server_updater::resolve_server_binary(&handle), Ok(Some(_))) {
                    if let Err(error) = start_backend(handle, state).await {
                        backend_state_setup.set_runtime_error(error.clone());
                        eprintln!("[compute-pilot-desktop] {error}");
                    }
                }
            });
            Ok(())
        })
        .build(context)
        .expect("error while building Compute Pilot desktop app")
        .run(move |app, event| {
            if let tauri::RunEvent::ExitRequested { api, .. } = event {
                if !shutdown_state_for_run.is_shutting_down() {
                    api.prevent_exit();
                    shutdown_state_for_run.shutdown(app.clone());
                }
            }
        });
}
