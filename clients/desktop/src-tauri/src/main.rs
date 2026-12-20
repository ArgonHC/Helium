//! Helium desktop app. It shows the bundled server picker (clients/connect)
//! and then the chosen server's own web app, so the app always matches the
//! server's version. On top it adds what a browser tab cannot do: global
//! push-to-talk, mute and deafen hotkeys, a tray icon that keeps Helium
//! connected while the window is closed, and system notifications.

#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod hotkeys;
mod keymap;
mod server;

use std::collections::HashSet;
use std::sync::Mutex;
use std::time::{Duration, Instant};

use serde::Serialize;
use tauri::ipc::{CapabilityBuilder, Channel};
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::webview::{DownloadEvent, NewWindowResponse, PermissionKind, PermissionResponse};
use tauri::{AppHandle, Manager, RunEvent, UserAttentionType, WebviewUrl, WebviewWindow, WebviewWindowBuilder, WindowEvent};
use tauri_plugin_notification::NotificationExt;
use tauri_plugin_opener::OpenerExt;
use url::Url;

use hotkeys::{Bindings, HotkeyEvent};

const MAIN: &str = "main";
/// How long other sites may load in the window after the web app started a
/// sign-in with an identity provider or another Helium server.
const SIGN_IN_FLOW: Duration = Duration::from_secs(15 * 60);

struct AppState {
    server: Mutex<Option<Url>>,
    sign_in_until: Mutex<Option<Instant>>,
    /// Origins that were granted the "server" permission set.
    granted: Mutex<HashSet<String>>,
    hotkeys: hotkeys::Watcher,
}

/// URL of a bundled page (the server picker).
fn local_url(page: &str) -> Url {
    let base = if cfg!(windows) { "http://tauri.localhost/" } else { "tauri://localhost/" };
    Url::parse(base).and_then(|b| b.join(page)).expect("valid local URL")
}

fn is_local(url: &Url) -> bool {
    match url.scheme() {
        "tauri" => url.host_str() == Some("localhost"),
        "http" | "https" => url.host_str() == Some("tauri.localhost"),
        _ => false,
    }
}

fn same_origin(a: &Url, b: &Url) -> bool {
    a.origin() == b.origin()
}

fn open_in_browser(app: &AppHandle, url: &Url) {
    if matches!(url.scheme(), "https" | "http" | "mailto") {
        if let Err(err) = app.opener().open_url(url.as_str(), None::<&str>) {
            eprintln!("opening {url} failed: {err}");
        }
    }
}

/// Decides whether the window may load a URL. The bundled picker and the
/// connected server stay in the window (signed file links open in the
/// browser); other sites only during a sign-in, everything else opens in
/// the default browser.
fn allow_navigation(app: &AppHandle, url: &Url) -> bool {
    if is_local(url) || url.as_str() == "about:blank" {
        return true;
    }
    let state = app.state::<AppState>();
    let on_server = state.server.lock().unwrap().as_ref().is_some_and(|s| same_origin(s, url));
    if on_server {
        *state.sign_in_until.lock().unwrap() = None;
        if url.path().starts_with("/api/files/") {
            open_in_browser(app, url);
            return false;
        }
        return true;
    }
    let signing_in = state.sign_in_until.lock().unwrap().is_some_and(|until| Instant::now() < until);
    if signing_in && url.scheme() == "https" {
        return true;
    }
    open_in_browser(app, url);
    false
}

/// Normalizes a server address to an https origin.
fn normalize(input: &str) -> Option<Url> {
    let url = Url::parse(input.trim()).ok()?;
    if url.scheme() != "https" || url.host_str().is_none() || !url.username().is_empty() || url.password().is_some() {
        return None;
    }
    Url::parse(&url.origin().ascii_serialization()).ok()
}

/// Lets the server's web app call the app's commands (permissions/server.toml).
fn grant(app: &AppHandle, origin: &Url) -> Result<(), String> {
    let state = app.state::<AppState>();
    let key = origin.origin().ascii_serialization();
    let mut granted = state.granted.lock().unwrap();
    if granted.contains(&key) {
        return Ok(());
    }
    let capability = CapabilityBuilder::new(format!("server-{}", granted.len()))
        .remote(format!("{key}/*"))
        .local(false)
        .window(MAIN)
        .permission("server");
    app.add_capability(capability).map_err(|e| e.to_string())?;
    granted.insert(key);
    Ok(())
}

fn main_window(app: &AppHandle) -> Result<WebviewWindow, String> {
    app.get_webview_window(MAIN).ok_or_else(|| "the main window is missing".to_string())
}

fn show_main(app: &AppHandle) {
    if let Some(w) = app.get_webview_window(MAIN) {
        let _ = w.unminimize();
        let _ = w.show();
        let _ = w.set_focus();
    }
}

// ---------------------------------------------------------------------------
// Commands

#[derive(Serialize)]
struct ShellInfo {
    platform: &'static str,
    version: String,
    server: Option<String>,
}

#[tauri::command]
fn shell_info(app: AppHandle, state: tauri::State<'_, AppState>) -> ShellInfo {
    ShellInfo {
        platform: "desktop",
        version: app.package_info().version.to_string(),
        server: state.server.lock().unwrap().as_ref().map(|u| u.origin().ascii_serialization()),
    }
}

/// Called by the server picker after it checked the address.
#[tauri::command]
fn connect_server(app: AppHandle, state: tauri::State<'_, AppState>, url: String) -> Result<(), String> {
    let origin = normalize(&url).ok_or("The server address must be an https URL.")?;
    grant(&app, &origin)?;
    *state.server.lock().unwrap() = Some(origin.clone());
    server::save(&app, Some(&origin));
    main_window(&app)?.navigate(origin).map_err(|e| e.to_string())
}

/// Returns to the server picker.
#[tauri::command]
fn change_server(app: AppHandle, state: tauri::State<'_, AppState>) -> Result<(), String> {
    state.hotkeys.clear();
    *state.server.lock().unwrap() = None;
    server::save(&app, None);
    main_window(&app)?.navigate(local_url("index.html")).map_err(|e| e.to_string())
}

#[tauri::command]
fn allow_external_navigation(state: tauri::State<'_, AppState>) {
    *state.sign_in_until.lock().unwrap() = Some(Instant::now() + SIGN_IN_FLOW);
}

#[tauri::command]
fn notify(app: AppHandle, title: String, body: String) -> Result<(), String> {
    let title: String = title.chars().take(200).collect();
    let body: String = body.chars().take(500).collect();
    app.notification().builder().title(title).body(body).show().map_err(|e| e.to_string())?;
    if let Some(w) = app.get_webview_window(MAIN) {
        if !w.is_focused().unwrap_or(false) {
            let _ = w.request_user_attention(Some(UserAttentionType::Informational));
        }
    }
    Ok(())
}

/// Connects a page to the hotkey events; a new page replaces the old one.
#[tauri::command]
fn attach(state: tauri::State<'_, AppState>, events: Channel<HotkeyEvent>) {
    state.hotkeys.clear();
    state.hotkeys.set_sink(move |event| {
        let _ = events.send(event);
    });
}

#[tauri::command]
fn set_hotkeys(state: tauri::State<'_, AppState>, hotkeys: Bindings) {
    state.hotkeys.set(&hotkeys);
}

#[tauri::command]
fn hotkey_status() -> hotkeys::Status {
    hotkeys::status()
}

#[tauri::command]
fn request_hotkey_permission() -> hotkeys::Status {
    hotkeys::request_permission()
}

// ---------------------------------------------------------------------------
// Window and tray

fn german() -> bool {
    sys_locale::get_locale().is_some_and(|l| l.to_lowercase().starts_with("de"))
}

fn build_window(app: &AppHandle, server: Option<&Url>) -> tauri::Result<WebviewWindow> {
    // With a known server the picker connects on its own (and shows the
    // error with a retry when the server cannot be reached).
    let page = match server {
        Some(s) => {
            let origin: String = url::form_urlencoded::byte_serialize(s.origin().ascii_serialization().as_bytes()).collect();
            format!("index.html?resume={origin}")
        }
        None => "index.html".to_string(),
    };
    let nav = app.clone();
    let popup = app.clone();
    let downloads = app.clone();
    WebviewWindowBuilder::new(app, MAIN, WebviewUrl::App(page.into()))
        .title("Helium")
        .inner_size(1280.0, 800.0)
        .min_inner_size(420.0, 560.0)
        .background_color(tauri::window::Color(11, 13, 18, 255))
        .on_navigation(move |url| allow_navigation(&nav, url))
        .on_new_window(move |url, _features| {
            open_in_browser(&popup, &url);
            NewWindowResponse::Deny
        })
        .on_download(move |_webview, event| match event {
            DownloadEvent::Requested { destination, .. } => {
                if let (Ok(dir), Some(name)) = (downloads.path().download_dir(), destination.file_name().map(ToOwned::to_owned)) {
                    *destination = dir.join(name);
                }
                true
            }
            DownloadEvent::Finished { path, success, .. } => {
                if success {
                    let name = path.as_ref().and_then(|p| p.file_name()).map(|n| n.to_string_lossy().into_owned()).unwrap_or_default();
                    let title = if german() { "Download abgeschlossen" } else { "Download finished" };
                    let _ = downloads.notification().builder().title(title).body(name).show();
                }
                true
            }
            _ => true,
        })
        .on_permission_request(|webview, kind| {
            // Microphone, camera and screen sharing for the connected server only.
            let allowed = matches!(kind, PermissionKind::Microphone | PermissionKind::Camera | PermissionKind::DisplayCapture);
            let state = webview.state::<AppState>();
            let on_server = match (webview.url(), state.server.lock().unwrap().as_ref()) {
                (Ok(current), Some(server)) => same_origin(&current, server),
                _ => false,
            };
            if allowed && on_server {
                PermissionResponse::Allow
            } else {
                PermissionResponse::Default
            }
        })
        .build()
}

fn build_tray(app: &AppHandle) -> tauri::Result<()> {
    let de = german();
    let show = MenuItem::with_id(app, "show", if de { "Helium öffnen" } else { "Open Helium" }, true, None::<&str>)?;
    let quit = MenuItem::with_id(app, "quit", if de { "Helium beenden" } else { "Quit Helium" }, true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&show, &quit])?;
    let mut tray = TrayIconBuilder::with_id("main").tooltip("Helium").menu(&menu).show_menu_on_left_click(false);
    if let Some(icon) = app.default_window_icon() {
        tray = tray.icon(icon.clone());
    }
    tray.on_menu_event(|app, event| match event.id.as_ref() {
        "show" => show_main(app),
        "quit" => app.exit(0),
        _ => {}
    })
    .on_tray_icon_event(|tray, event| {
        if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
            show_main(tray.app_handle());
        }
    })
    .build(app)?;
    Ok(())
}

fn main() {
    let app = tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| show_main(app)))
        .plugin(tauri_plugin_window_state::Builder::default().build())
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_opener::init())
        .manage(AppState {
            server: Mutex::new(None),
            sign_in_until: Mutex::new(None),
            granted: Mutex::new(HashSet::new()),
            hotkeys: hotkeys::Watcher::start(),
        })
        .invoke_handler(tauri::generate_handler![
            connect_server,
            change_server,
            shell_info,
            allow_external_navigation,
            notify,
            attach,
            set_hotkeys,
            hotkey_status,
            request_hotkey_permission,
        ])
        .setup(|app| {
            let handle = app.handle();
            let saved = server::load(handle);
            if let Some(origin) = &saved {
                grant(handle, origin)?;
                *app.state::<AppState>().server.lock().unwrap() = Some(origin.clone());
            }
            build_window(handle, saved.as_ref())?;
            build_tray(handle)?;
            Ok(())
        })
        .on_window_event(|window, event| {
            // Closing the window keeps Helium running in the tray.
            if let WindowEvent::CloseRequested { api, .. } = event {
                if window.label() == MAIN {
                    api.prevent_close();
                    let _ = window.hide();
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("failed to build the Helium app");

    app.run(|app, event| match event {
        // Clicking the Dock icon brings the hidden window back.
        #[cfg(target_os = "macos")]
        RunEvent::Reopen { .. } => show_main(app),
        RunEvent::ExitRequested { .. } => app.state::<AppState>().hotkeys.clear(),
        _ => {}
    });
}
