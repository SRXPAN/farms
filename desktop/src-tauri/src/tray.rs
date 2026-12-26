//! System tray: the farm keeps running after the window is closed; only «Вийти» stops it.

use std::sync::atomic::{AtomicBool, Ordering::SeqCst};
use std::sync::{Arc, Mutex};
use std::thread;

use tauri::menu::{CheckMenuItem, Menu, MenuEvent, MenuItem, PredefinedMenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, Wry};
use tauri_plugin_autostart::ManagerExt as _;
use tauri_plugin_notification::NotificationExt as _;
use tauri_plugin_opener::OpenerExt as _;

use crate::backend::Backend;
use crate::nav;

const TRAY_ID: &str = "farm";

#[derive(Default)]
pub struct Shell {
    quitting: AtomicBool,
    told: AtomicBool,
    autostart: Mutex<Option<CheckMenuItem<Wry>>>,
}

pub fn build(app: &AppHandle) -> tauri::Result<()> {
    app.manage(Shell::default());
    let autostart_on = app.autolaunch().is_enabled().unwrap_or(false);
    let autostart =
        CheckMenuItem::with_id(app, "autostart", "Автозапуск із Windows", true, autostart_on, None::<&str>)?;
    let menu = Menu::with_items(
        app,
        &[
            &MenuItem::with_id(app, "open", "Відкрити панель", true, None::<&str>)?,
            &MenuItem::with_id(app, "browser", "Відкрити у браузері", true, None::<&str>)?,
            &MenuItem::with_id(app, "folder", "Відкрити папку даних", true, None::<&str>)?,
            &MenuItem::with_id(app, "settings", "Налаштування й оновлення", true, None::<&str>)?,
            &PredefinedMenuItem::separator(app)?,
            &MenuItem::with_id(app, "restart", "Перезапустити ядро", true, None::<&str>)?,
            &autostart,
            &PredefinedMenuItem::separator(app)?,
            &MenuItem::with_id(app, "quit", "Вийти (зупинити ферму)", true, None::<&str>)?,
        ],
    )?;
    if let Some(shell) = app.try_state::<Shell>() {
        *shell.autostart.lock().unwrap_or_else(|e| e.into_inner()) = Some(autostart);
    }
    let mut tray = TrayIconBuilder::with_id(TRAY_ID)
        .tooltip("Frankenstein Content Factory")
        .menu(&menu)
        .show_menu_on_left_click(false)
        .on_menu_event(on_menu)
        .on_tray_icon_event(|tray, event| match event {
            TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. }
            | TrayIconEvent::DoubleClick { button: MouseButton::Left, .. } => show_main(tray.app_handle()),
            _ => {}
        });
    if let Some(icon) = app.default_window_icon() {
        tray = tray.icon(icon.clone());
    }
    tray.build(app)?;
    Ok(())
}

fn backend_of(app: &AppHandle) -> Arc<Backend> {
    Arc::clone(app.state::<Arc<Backend>>().inner())
}

fn on_menu(app: &AppHandle, event: MenuEvent) {
    let backend = backend_of(app);
    match event.id().as_ref() {
        "open" => show_main(app),
        "browser" => match backend.url() {
            Some(url) => {
                let _ = app.opener().open_url(url, None::<&str>);
            }
            None => notify(app, "Панель ще запускається"),
        },
        "folder" => {
            let _ = app.opener().open_path(backend.root().to_string_lossy(), None::<&str>);
        }
        "restart" => {
            if backend.owns_core() {
                backend.restart(app.clone());
            } else {
                notify(app, "Ядро запущене поза програмою. Перезапустіть його там, де запускали.");
            }
        }
        "settings" => {
            show_main(app);
            nav::open_settings_or_build(app, &backend);
        }
        "autostart" => {
            let on = !app.autolaunch().is_enabled().unwrap_or(false);
            if set_autostart(app, on) != on {
                notify(app, "Не вдалося змінити автозапуск");
            }
        }
        "quit" => quit(app),
        _ => {}
    }
}

/// Turn the per-user Run entry on or off; returns the resulting state and syncs the tray checkbox.
pub fn set_autostart(app: &AppHandle, on: bool) -> bool {
    let manager = app.autolaunch();
    let _ = if on { manager.enable() } else { manager.disable() };
    let now = manager.is_enabled().unwrap_or(false);
    if let Some(shell) = app.try_state::<Shell>() {
        if let Some(item) = shell.autostart.lock().unwrap_or_else(|e| e.into_inner()).as_ref() {
            let _ = item.set_checked(now);
        }
    }
    now
}

pub fn quitting(app: &AppHandle) -> bool {
    app.try_state::<Shell>().is_some_and(|s| s.quitting.load(SeqCst))
}

/// Stop the farm gracefully (off the UI thread), then leave.
pub fn quit(app: &AppHandle) {
    let Some(shell) = app.try_state::<Shell>() else { return };
    if shell.quitting.swap(true, SeqCst) {
        return;
    }
    set_tooltip(app, "Frankenstein · зупинка ферми…");
    if app.get_webview_window("main").is_some_and(|w| w.is_visible().unwrap_or(false)) {
        nav::show_splash(app);
    }
    let backend = backend_of(app);
    let app = app.clone();
    thread::spawn(move || {
        backend.stop();
        app.exit(0);
    });
}

pub fn show_main(app: &AppHandle) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.unminimize();
        let _ = w.show();
        let _ = w.set_focus();
    }
}

/// Shown once per session, the first time X hides the window.
pub fn notify_background(app: &AppHandle) {
    if let Some(shell) = app.try_state::<Shell>() {
        if !shell.told.swap(true, SeqCst) {
            notify(app, "Ферма працює у фоні. Вийти можна через меню значка біля годинника.");
        }
    }
}

pub fn notify(app: &AppHandle, body: &str) {
    let _ = app.notification().builder().title("Frankenstein").body(body).show();
}

pub fn set_tooltip(app: &AppHandle, text: &str) {
    if let Some(tray) = app.tray_by_id(TRAY_ID) {
        let _ = tray.set_tooltip(Some(text));
    }
}
