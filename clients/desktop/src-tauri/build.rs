fn main() {
    // Commands are checked against capabilities for the local server picker
    // and for the connected server's web app (see permissions/server.toml).
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(tauri_build::AppManifest::new().commands(&[
        "connect_server",
        "change_server",
        "shell_info",
        "allow_external_navigation",
        "notify",
        "attach",
        "set_hotkeys",
        "hotkey_status",
        "request_hotkey_permission",
    ])))
    .expect("failed to run the Tauri build script");
}
