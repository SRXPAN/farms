/// Every command of `generate_handler!`. Tauri builds an `allow-<command>` permission for each one, and
/// capabilities/*.json hands them out. Without this list a page of http://127.0.0.1 gets no command at all.
const COMMANDS: &[&str] = &[
    "backend_status",
    "retry_backend",
    "open_logs",
    "settings_info",
    "update_job",
    "update_core",
    "update_rollback",
    "update_shell",
    "open_installer",
    "open_folder",
    "set_autostart",
    "open_workbench",
    "install_update",
    "get_ui_theme",
    "set_ui_theme",
];

fn main() {
    for icon in ["icons/icon.ico", "icons/32x32.png", "icons/128x128.png", "icons/128x128@2x.png", "icons/icon.png"] {
        println!("cargo:rerun-if-changed={icon}");
    }
    let manifest = tauri_build::AppManifest::new().commands(COMMANDS);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest)).expect("tauri build");
}
