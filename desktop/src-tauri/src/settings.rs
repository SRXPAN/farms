//! IPC of the settings/build view: what changed since the running build, update jobs, autostart,
//! theme and folders. Accessible from bundled pages and the loopback Workbench origin.

use std::path::PathBuf;
use std::sync::Arc;

use serde::Serialize;
use tauri::{AppHandle, Manager, State};
use tauri_plugin_autostart::ManagerExt as _;
use tauri_plugin_opener::OpenerExt as _;

use crate::backend::Backend;
use crate::freshness::{self, Adapter, CommitNote, GitInfo};
use crate::theme::ThemeState;
use crate::updater::{Job, Options, Updater};
use crate::{corebin, nav, probe, tray};

#[derive(Serialize)]
pub struct Info {
    source: Option<String>,
    /// An installed copy takes signed ready versions, a checkout builds its own.
    installed: bool,
    root: String,
    owns_core: bool,
    phase: String,
    core_version: Option<String>,
    core_commit: Option<String>,
    core_path: Option<String>,
    core_built: Option<u64>,
    /// Newest core source file, only when it is newer than bin\factory.exe.
    code_changed: Option<u64>,
    code_file: Option<String>,
    /// bin\factory.exe was rebuilt after the running core started (a restart is enough).
    build_newer: bool,
    git: Option<GitInfo>,
    recent_commits: Vec<CommitNote>,
    adapters: Vec<Adapter>,
    shell_version: &'static str,
    shell_changed: Option<u64>,
    shell_file: Option<String>,
    installer: Option<String>,
    installer_built: Option<u64>,
    prev: bool,
    autostart: bool,
    ui_theme: String,
}

fn installer_path(backend: &Backend) -> Option<PathBuf> {
    let source = corebin::source_root(backend.layout())?;
    Some(source.join("dist").join("desktop").join("Frankenstein-Setup.exe")).filter(|p| p.is_file())
}

/// Reads files, the registry, Git and the core over HTTP, so it never runs on the window's own thread.
#[tauri::command(async)]
pub fn settings_info(app: AppHandle, backend: State<'_, Arc<Backend>>) -> Info {
    let layout = backend.layout();
    let status = backend.status();
    let source = corebin::source_root(layout);
    let health = backend.port().and_then(probe::health);
    let core_now = status.core_path.as_deref().map(PathBuf::from).and_then(|p| freshness::unix(freshness::mtime(&p)));
    let mut info = Info {
        source: source.as_ref().map(|s| s.to_string_lossy().into_owned()),
        installed: layout.package.is_some(),
        root: layout.root.to_string_lossy().into_owned(),
        owns_core: backend.owns_core(),
        phase: status.phase.clone(),
        core_version: health.as_ref().map(|h| h.version.clone()).filter(|v| !v.is_empty()),
        core_commit: health.as_ref().map(|h| h.commit.clone()).filter(|c| !c.is_empty()),
        core_path: status.core_path.clone(),
        core_built: status.core_built,
        code_changed: None,
        code_file: None,
        build_newer: status.core_built.is_some() && core_now != status.core_built,
        git: None,
        recent_commits: Vec::new(),
        adapters: Vec::new(),
        shell_version: env!("CARGO_PKG_VERSION"),
        shell_changed: None,
        shell_file: None,
        installer: installer_path(&backend).map(|p| p.to_string_lossy().into_owned()),
        installer_built: installer_path(&backend).and_then(|p| freshness::unix(freshness::mtime(&p))),
        prev: layout.core_dir.join(corebin::PREV_NAME).is_file(),
        autostart: app.autolaunch().is_enabled().unwrap_or(false),
        ui_theme: app.try_state::<ThemeState>().map(|s| s.read()).unwrap_or_else(|| "dark".into()),
    };
    if let Some(src) = &source {
        let built = freshness::mtime(&src.join("bin").join("factory.exe"));
        if let Some((t, file)) = freshness::newest(src, freshness::CORE_SOURCES) {
            if built.is_none_or(|b| t > b) {
                info.code_changed = freshness::unix(Some(t));
                info.code_file = Some(file.to_string_lossy().into_owned());
            }
        }
        let shell_built = std::env::current_exe().ok().and_then(|p| freshness::mtime(&p));
        if let Some((t, file)) = freshness::newest(src, freshness::SHELL_SOURCES) {
            if shell_built.is_some_and(|b| t > b) {
                info.shell_changed = freshness::unix(Some(t));
                info.shell_file = Some(file.to_string_lossy().into_owned());
            }
        }
        info.git = freshness::git(src);
        info.recent_commits = freshness::recent_commits(src, 6);
        info.adapters = freshness::adapters(src);
    }
    info
}

#[tauri::command]
pub fn update_job(updater: State<'_, Arc<Updater>>) -> Job {
    updater.snapshot()
}

#[tauri::command]
pub fn update_core(
    app: AppHandle,
    backend: State<'_, Arc<Backend>>,
    updater: State<'_, Arc<Updater>>,
    options: Options,
) -> Result<(), String> {
    updater.update_core(app, Arc::clone(&backend), options)
}

#[tauri::command]
pub fn update_rollback(
    app: AppHandle,
    backend: State<'_, Arc<Backend>>,
    updater: State<'_, Arc<Updater>>,
) -> Result<(), String> {
    updater.rollback(app, Arc::clone(&backend))
}

#[tauri::command]
pub fn update_shell(backend: State<'_, Arc<Backend>>, updater: State<'_, Arc<Updater>>) -> Result<(), String> {
    updater.build_shell(Arc::clone(&backend))
}

/// Runs only the installer the build script produced, never a path chosen by the page.
#[tauri::command]
pub fn open_installer(app: AppHandle, backend: State<'_, Arc<Backend>>) -> Result<(), String> {
    let setup = installer_path(&backend).ok_or("Інсталятор ще не зібрано")?;
    app.opener().open_path(setup.to_string_lossy(), None::<&str>).map_err(|e| e.to_string())
}

#[tauri::command]
pub fn open_folder(app: AppHandle, backend: State<'_, Arc<Backend>>, which: String) {
    let dir = if which == "logs" { backend.log_dir() } else { backend.root().to_path_buf() };
    let _ = std::fs::create_dir_all(&dir);
    let _ = app.opener().open_path(dir.to_string_lossy(), None::<&str>);
}

#[tauri::command]
pub fn set_autostart(app: AppHandle, on: bool) -> bool {
    tray::set_autostart(&app, on)
}

#[tauri::command]
pub fn open_workbench(app: AppHandle, backend: State<'_, Arc<Backend>>) {
    nav::show_workbench(&app, backend.url());
}
