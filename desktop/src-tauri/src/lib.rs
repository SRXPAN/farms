//! Frankenstein Content Factory desktop shell: one native window around the existing Go
//! Workbench. All business logic stays in factory.exe; this crate only starts, shows and stops it.

#[cfg(test)]
mod acl_tests;
mod backend;
mod corebin;
mod freshness;
mod nav;
mod paths;
mod probe;
mod release;
mod runner;
mod settings;
mod theme;
mod tray;
mod updater;
mod winproc;

use std::sync::Arc;

use tauri::webview::NewWindowResponse;
use tauri::{AppHandle, Manager, RunEvent, State, Url, WebviewUrl, WebviewWindowBuilder, WindowEvent};
use tauri_plugin_opener::OpenerExt as _;

use backend::Backend;

const MINIMIZED: &str = "--minimized";
/// `Frankenstein.exe --quit` asks the running copy to stop the farm, exactly like the tray item.
const QUIT: &str = "--quit";

#[tauri::command]
fn backend_status(backend: State<'_, Arc<Backend>>) -> backend::Status {
    backend.status()
}

#[tauri::command]
fn retry_backend(app: AppHandle, backend: State<'_, Arc<Backend>>) {
    backend.inner().restart(app);
}

#[tauri::command]
fn open_logs(app: AppHandle, backend: State<'_, Arc<Backend>>) {
    let dir = backend.log_dir();
    let _ = std::fs::create_dir_all(&dir);
    let _ = app.opener().open_path(dir.to_string_lossy(), None::<&str>);
}

/// The window may show the local splash and the loopback Workbench; everything else
/// (platform pages, guides, screenshots in a new tab) opens in the system browser.
fn stays_inside(url: &Url) -> bool {
    nav::is_local_shell(url)
        || url.scheme() == "about"
        || matches!(url.host_str(), Some("127.0.0.1" | "localhost")) && url.scheme() == "http"
}

fn open_outside(app: &AppHandle, url: &Url) {
    if matches!(url.scheme(), "http" | "https") {
        let _ = app.opener().open_url(url.as_str(), None::<&str>);
    }
}

fn build_window(app: &AppHandle, visible: bool, initial_theme: &str) -> tauri::Result<()> {
    let nav = app.clone();
    let popup = app.clone();
    let splash = format!("splash.html?theme={}", theme::normalize(initial_theme));
    WebviewWindowBuilder::new(app, "main", WebviewUrl::App(splash.into()))
        .title("Frankenstein Content Factory")
        .inner_size(1360.0, 860.0)
        .min_inner_size(1100.0, 720.0)
        .center()
        .background_color(theme::bg_color(initial_theme))
        .visible(visible)
        .on_navigation(move |url| {
            let inside = stays_inside(url);
            if !inside {
                open_outside(&nav, url);
            }
            inside
        })
        .on_new_window(move |url, _features| {
            open_outside(&popup, &url);
            NewWindowResponse::Deny
        })
        .build()?;
    Ok(())
}

pub fn run() {
    let minimized = std::env::args().any(|a| a == MINIMIZED);
    let quit_only = std::env::args().any(|a| a == QUIT);
    let app = tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, argv, _cwd| {
            if argv.iter().any(|a| a == QUIT) {
                tray::quit(app);
            } else if !argv.iter().any(|a| a == MINIMIZED) {
                tray::show_main(app);
            }
        }))
        .plugin(tauri_plugin_autostart::init(tauri_plugin_autostart::MacosLauncher::LaunchAgent, Some(vec![MINIMIZED])))
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_opener::init())
        .invoke_handler(tauri::generate_handler![
            backend_status,
            retry_backend,
            open_logs,
            settings::settings_info,
            settings::update_job,
            settings::update_core,
            settings::update_rollback,
            settings::update_shell,
            settings::open_installer,
            settings::open_folder,
            settings::set_autostart,
            settings::open_workbench,
            release::install_update,
            theme::get_ui_theme,
            theme::set_ui_theme,
        ])
        .setup(move |app| {
            if quit_only {
                // A running copy would have received --quit through the single-instance plugin
                // and this process would already be gone; reaching setup means nothing runs.
                std::process::exit(0);
            }
            let after_update = std::env::args().any(|a| a == release::AFTER_UPDATE);
            let data_dir =
                app.path().app_local_data_dir().unwrap_or_else(|_| std::env::temp_dir().join("frankenstein"));
            let core_dir = data_dir.join("core");
            let theme_state = theme::ThemeState::new(data_dir);
            let initial_theme = theme_state.read();
            app.manage(theme_state);
            let layout = paths::Layout::detect(core_dir);
            if !after_update && release::unfinished(&layout) {
                std::process::exit(0);
            }
            let backend = Arc::new(Backend::new(layout));
            app.manage(Arc::clone(&backend));
            let updater = Arc::new(updater::Updater::default());
            updater.set_app(app.handle().clone());
            app.manage(updater);
            tray::build(app.handle())?;
            build_window(app.handle(), !minimized, &initial_theme)?;
            backend.start(app.handle().clone());
            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                let app = window.app_handle();
                if window.label() == "main" && !tray::quitting(app) {
                    api.prevent_close();
                    let _ = window.hide();
                    tray::notify_background(app);
                }
            }
        })
        .build(tauri::generate_context!())
        .expect("Frankenstein: не вдалося створити вікно програми");
    app.run(|app, event| {
        if let RunEvent::Exit = event {
            if let Some(backend) = app.try_state::<Arc<Backend>>() {
                backend.kill_now();
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_splash_and_loopback_stay_in_the_window() {
        let inside = |s: &str| stays_inside(&Url::parse(s).unwrap());
        assert!(inside("http://tauri.localhost/splash.html"));
        assert!(inside("http://127.0.0.1:8081/#videos"));
        assert!(inside("http://localhost:8080/"));
        assert!(!inside("https://www.youtube.com/@example"));
        assert!(!inside("https://127.0.0.1.evil.example/"));
        assert!(!inside("file:///C:/Windows/"));
    }
}
