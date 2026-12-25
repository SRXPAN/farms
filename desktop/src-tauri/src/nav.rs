//! What the main window shows: the local splash, the local settings page or the loopback Workbench.

use tauri::{AppHandle, Manager, Url};

pub const SPLASH: &str = "splash.html";
pub const SETTINGS: &str = "settings.html";

/// Pages bundled into Frankenstein.exe (the only ones with IPC).
pub fn local(page: &str) -> Url {
    let base = if cfg!(windows) { "http://tauri.localhost/" } else { "tauri://localhost/" };
    Url::parse(&format!("{base}{page}")).expect("static local page URL")
}

pub fn is_local_shell(url: &Url) -> bool {
    url.scheme() == "tauri" || url.host_str() == Some("tauri.localhost")
}

/// ?shell=1 tells the Workbench it runs inside the app, so it can offer «Оновити програму».
pub fn workbench(base: &str) -> Option<Url> {
    let mut url = Url::parse(base).ok()?;
    url.set_query(Some("shell=1"));
    Some(url)
}

fn go(app: &AppHandle, url: Url) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.navigate(url);
    }
}

/// Bring the splash back (crash, restart, stop) unless it is already shown.
pub fn show_splash(app: &AppHandle) {
    let on_splash = app
        .get_webview_window("main")
        .and_then(|w| w.url().ok())
        .is_some_and(|u| is_local_shell(&u) && u.path().ends_with(SPLASH));
    if !on_splash {
        go(app, local(SPLASH));
    }
}

pub fn show_settings(app: &AppHandle) {
    go(app, local(SETTINGS));
}

/// Back to the Workbench, or to the splash while the core is not ready.
pub fn show_workbench(app: &AppHandle, url: Option<String>) {
    match url.as_deref().and_then(workbench) {
        Some(target) => go(app, target),
        None => show_splash(app),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn workbench_url_carries_the_shell_flag_and_keeps_the_port() {
        assert_eq!(workbench("http://127.0.0.1:8081/").unwrap().as_str(), "http://127.0.0.1:8081/?shell=1");
        assert!(workbench("not a url").is_none());
        assert!(is_local_shell(&local(SETTINGS)));
        assert!(local(SETTINGS).path().ends_with(SETTINGS));
    }
}
