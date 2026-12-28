//! What the main window shows: the local splash, the local settings page or the loopback Workbench.

use tauri::{AppHandle, Emitter, Manager, Url};

use crate::backend::Backend;
use crate::theme::{self, ThemeState};

pub const SPLASH: &str = "splash.html";
pub const SETTINGS: &str = "settings.html";

/// Pages bundled into Frankenstein.exe.
pub fn local(page: &str) -> Url {
    let base = if cfg!(windows) { "http://tauri.localhost/" } else { "tauri://localhost/" };
    Url::parse(&format!("{base}{page}")).expect("static local page URL")
}

/// Bundled page URL carrying the normalized theme so initial paint matches immediately.
pub fn local_themed(page: &str, theme: &str) -> Url {
    let mut url = local(page);
    url.set_query(Some(&format!("theme={}", theme::normalize(theme))));
    url
}

pub fn is_local_shell(url: &Url) -> bool {
    url.scheme() == "tauri" || url.host_str() == Some("tauri.localhost")
}

pub fn is_loopback(url: &Url) -> bool {
    url.scheme() == "http" && matches!(url.host_str(), Some("127.0.0.1" | "localhost"))
}

pub fn same_loopback_origin(current: &Url, target: &Url) -> bool {
    is_loopback(current)
        && is_loopback(target)
        && current.host_str() == target.host_str()
        && current.port_or_known_default() == target.port_or_known_default()
}

/// ?shell=1 tells the Workbench it runs inside the app, so it can offer «Оновити програму».
pub fn workbench(base: &str) -> Option<Url> {
    let mut url = Url::parse(base).ok()?;
    url.set_query(Some("shell=1"));
    Some(url)
}

/// Workbench URL targeting the embedded «Налаштування -> Збірка та оновлення» view.
pub fn workbench_build_url(base: &str) -> Option<Url> {
    let mut url = workbench(base)?;
    url.set_fragment(Some("system/build"));
    Some(url)
}

/// Decide where to navigate when the core finishes starting; `None` means emit `core-restarted`.
pub fn restarted_target(current: Option<&Url>, target: &Url) -> Option<Url> {
    if let Some(cur) = current {
        if same_loopback_origin(cur, target) {
            return None;
        }
        if is_loopback(cur) {
            let mut dest = target.clone();
            dest.set_fragment(cur.fragment());
            return Some(dest);
        }
    }
    Some(target.clone())
}

fn current_theme(app: &AppHandle) -> String {
    app.try_state::<ThemeState>().map(|s| s.read()).unwrap_or_else(|| "dark".into())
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
        go(app, local_themed(SPLASH, &current_theme(app)));
    }
}

pub fn show_settings(app: &AppHandle) {
    go(app, local_themed(SETTINGS, &current_theme(app)));
}

/// Open the embedded build tab when the core is ready, otherwise fall back to settings.html.
pub fn open_settings_or_build(app: &AppHandle, backend: &Backend) {
    if backend.status().phase == "ready" {
        if let Some(target) = backend.url().as_deref().and_then(workbench_build_url) {
            let cur = app.get_webview_window("main").and_then(|w| w.url().ok());
            if cur.as_ref().is_some_and(|u| same_loopback_origin(u, &target)) {
                let _ = app.emit("open-system-build", ());
            } else {
                go(app, target);
            }
            return;
        }
    }
    show_settings(app);
}

/// Back to the Workbench, or to the splash while the core is not ready.
pub fn show_workbench(app: &AppHandle, url: Option<String>) {
    match url.as_deref().and_then(workbench) {
        Some(target) => go(app, target),
        None => show_splash(app),
    }
}

/// Emit `core-restarted` without reloading when already on the same loopback origin.
/// Returns `true` if the event was emitted instead of navigating.
pub fn show_workbench_or_emit(app: &AppHandle, url: &str) -> bool {
    let Some(target) = workbench(url) else {
        show_splash(app);
        return false;
    };
    let cur = app.get_webview_window("main").and_then(|w| w.url().ok());
    match restarted_target(cur.as_ref(), &target) {
        None => {
            let _ = app.emit("core-restarted", serde_json::json!({ "url": url, "port": target.port() }));
            true
        }
        Some(dest) => {
            go(app, dest);
            false
        }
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

    #[test]
    fn local_themed_appends_normalized_theme_query() {
        let light = local_themed(SPLASH, "light");
        assert!(is_local_shell(&light));
        assert!(light.path().ends_with(SPLASH));
        assert_eq!(light.query(), Some("theme=light"));
        assert_eq!(local_themed(SETTINGS, "invalid").query(), Some("theme=dark"));
        assert_eq!(local_themed(SETTINGS, "system").query(), Some("theme=system"));
    }

    #[test]
    fn workbench_build_url_sets_shell_and_fragment() {
        assert_eq!(
            workbench_build_url("http://127.0.0.1:8081/").unwrap().as_str(),
            "http://127.0.0.1:8081/?shell=1#system/build"
        );
        assert!(workbench_build_url("bad").is_none());
    }

    #[test]
    fn same_loopback_origin_checks_scheme_host_and_port() {
        let u = |s: &str| Url::parse(s).unwrap();
        assert!(same_loopback_origin(&u("http://127.0.0.1:8081/#videos"), &u("http://127.0.0.1:8081/?shell=1")));
        assert!(same_loopback_origin(&u("http://localhost:8080/a"), &u("http://localhost:8080/b")));
        assert!(!same_loopback_origin(&u("http://127.0.0.1:8081/"), &u("http://127.0.0.1:8082/")));
        assert!(!same_loopback_origin(&u("http://127.0.0.1:8081/"), &u("http://localhost:8081/")));
        assert!(!same_loopback_origin(&u("https://127.0.0.1:8081/"), &u("http://127.0.0.1:8081/")));
        assert!(!same_loopback_origin(&u("http://tauri.localhost/splash.html"), &u("http://127.0.0.1:8081/")));
    }

    #[test]
    fn restarted_target_skips_same_origin_and_preserves_fragment_on_port_change() {
        let target = workbench("http://127.0.0.1:8082/").unwrap();
        let same = Url::parse("http://127.0.0.1:8082/?shell=1#system/build").unwrap();
        let other_port = Url::parse("http://127.0.0.1:8081/?shell=1#system/build").unwrap();
        let splash = local_themed(SPLASH, "dark");

        assert!(restarted_target(Some(&same), &target).is_none());
        assert_eq!(
            restarted_target(Some(&other_port), &target).unwrap().as_str(),
            "http://127.0.0.1:8082/?shell=1#system/build"
        );
        assert_eq!(restarted_target(Some(&splash), &target).unwrap().as_str(), "http://127.0.0.1:8082/?shell=1");
        assert_eq!(restarted_target(None, &target).unwrap().as_str(), "http://127.0.0.1:8082/?shell=1");
    }
}
