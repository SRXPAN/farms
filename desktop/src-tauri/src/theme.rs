//! Persisted UI theme preference ("light", "dark", "system").
//! "system" resolves inside the WebView via matchMedia; window background fallback stays dark.

use std::fs;
use std::path::PathBuf;
use std::sync::Mutex;

use tauri::window::Color;
use tauri::{AppHandle, Emitter, Manager, State};

const FILE_NAME: &str = "ui_theme.txt";
const DEFAULT_THEME: &str = "dark";

pub fn normalize(raw: &str) -> &'static str {
    match raw.trim().to_ascii_lowercase().as_str() {
        "light" => "light",
        "dark" => "dark",
        "system" => "system",
        _ => DEFAULT_THEME,
    }
}

/// Returns true only when the explicit theme is "light"; "system" resolves in the WebView.
pub fn effective_is_light(theme: &str) -> bool {
    normalize(theme) == "light"
}

pub fn bg_color(theme: &str) -> Color {
    if effective_is_light(theme) {
        Color(0xff, 0xff, 0xff, 0xff)
    } else {
        Color(0x0f, 0x0f, 0x0f, 0xff)
    }
}

pub struct ThemeState {
    path: PathBuf,
    current: Mutex<String>,
}

impl ThemeState {
    pub fn new(app_local_data_dir: PathBuf) -> Self {
        let path = app_local_data_dir.join(FILE_NAME);
        let initial = fs::read_to_string(&path).map(|s| normalize(&s)).unwrap_or(DEFAULT_THEME);
        Self { path, current: Mutex::new(initial.into()) }
    }

    pub fn read(&self) -> String {
        self.current.lock().unwrap_or_else(|e| e.into_inner()).clone()
    }

    pub fn save(&self, raw: &str) -> String {
        let saved = normalize(raw);
        if let Some(parent) = self.path.parent() {
            let _ = fs::create_dir_all(parent);
        }
        let _ = fs::write(&self.path, saved);
        *self.current.lock().unwrap_or_else(|e| e.into_inner()) = saved.into();
        saved.into()
    }
}

pub fn apply_window(app: &AppHandle, theme: &str) {
    if let Some(w) = app.get_webview_window("main") {
        let _ = w.set_background_color(Some(bg_color(theme)));
    }
}

#[tauri::command]
pub fn get_ui_theme(state: State<'_, ThemeState>) -> String {
    state.read()
}

#[tauri::command]
pub fn set_ui_theme(app: AppHandle, state: State<'_, ThemeState>, theme: String) -> String {
    let saved = state.save(&theme);
    apply_window(&app, &saved);
    let _ = app.emit("ui-theme-changed", &saved);
    saved
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::time::{SystemTime, UNIX_EPOCH};

    #[test]
    fn normalize_and_bg_color_match_contract() {
        assert_eq!(normalize("light"), "light");
        assert_eq!(normalize(" LIGHT "), "light");
        assert_eq!(normalize("dark"), "dark");
        assert_eq!(normalize("system"), "system");
        assert_eq!(normalize("sepia"), "dark");
        assert_eq!(normalize(""), "dark");
        assert!(effective_is_light("light"));
        assert!(!effective_is_light("dark"));
        assert!(!effective_is_light("system"));
        assert_eq!(bg_color("light"), Color(0xff, 0xff, 0xff, 0xff));
        assert_eq!(bg_color("dark"), Color(0x0f, 0x0f, 0x0f, 0xff));
        assert_eq!(bg_color("system"), Color(0x0f, 0x0f, 0x0f, 0xff));
    }

    #[test]
    fn persistence_round_trip_in_temp_dir() {
        let stamp = SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default().as_nanos();
        let dir = std::env::temp_dir().join(format!("frankenstein-theme-rt-{}-{stamp}", std::process::id()));
        let state = ThemeState::new(dir.clone());
        assert_eq!(state.read(), "dark");
        assert_eq!(state.save("light"), "light");
        assert_eq!(ThemeState::new(dir.clone()).read(), "light");
        assert_eq!(state.save("unknown"), "dark");
        assert_eq!(ThemeState::new(dir.clone()).read(), "dark");
        let _ = fs::remove_dir_all(dir);
    }
}
