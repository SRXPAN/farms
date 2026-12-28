//! A prepared update of an installed copy. The core downloads, checks and tries it on a copy of the farm; this module
//! stops the core, hands the farm to the helper (a copy of the old core) and closes the window when the files change.

use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::Arc;
use std::thread;
use std::time::Duration;

use serde_json::Value;
use tauri::{AppHandle, State};

use crate::backend::Backend;
use crate::paths::Layout;
use crate::{nav, probe, winproc};

/// The helper starts the window with this word: the switch goes on and must not be taken for an interrupted one.
pub const AFTER_UPDATE: &str = "--after-update";

#[derive(Debug, PartialEq, Clone, Copy)]
enum Stage {
    /// Prepared, nothing has begun.
    Ready,
    /// The farm is in the hands of the helper, the text says what it does.
    Busy(&'static str),
    /// Files are about to change: this window has to be gone.
    Leave,
    /// Done, refused, returned or never prepared.
    Idle,
}

fn phase(journal: &str) -> String {
    let value = serde_json::from_str::<Value>(journal).ok();
    value.as_ref().and_then(|v| v.get("phase")).and_then(Value::as_str).unwrap_or_default().into()
}

fn stage(journal: &str) -> Stage {
    match phase(journal).as_str() {
        "ready" => Stage::Ready,
        "backup" => Stage::Busy("Роблю копію бази…"),
        "trial" => Stage::Busy("Пробую нову версію на копії ферми…"),
        "save" => Stage::Busy("Зберігаю попередню версію…"),
        "close" | "swap" | "verify" | "rollback" => Stage::Leave,
        _ => Stage::Idle,
    }
}

fn journal(root: &Path) -> String {
    std::fs::read_to_string(root.join("updates").join("journal.json")).unwrap_or_default()
}

fn read(root: &Path) -> Stage {
    stage(&journal(root))
}

/// This window belongs to a version that still has to prove itself. When its core fails, the window leaves at once and
/// the helper brings the old version back instead of waiting for an answer.
pub fn proving(root: &Path) -> bool {
    phase(&journal(root)) == "verify"
}

fn helper(root: &Path) -> Option<PathBuf> {
    Some(root.join("updates").join("helper").join("factory.exe")).filter(|p| p.is_file())
}

fn run_helper(root: &Path, action: &str) -> Result<Child, String> {
    let exe = helper(root).ok_or("Підготовку оновлення втрачено. Підготуйте його ще раз")?;
    let mut cmd = Command::new(&exe);
    cmd.arg("update").arg(action).arg("--root").arg(root).arg("--wait").arg(std::process::id().to_string());
    cmd.current_dir(root).stdin(Stdio::null());
    let log = std::fs::create_dir_all(root.join("logs")).and_then(|()| {
        std::fs::OpenOptions::new().create(true).append(true).open(root.join("logs").join("update.log"))
    });
    match log.and_then(|file| Ok((file.try_clone()?, file))) {
        Ok((out, err)) => cmd.stdout(Stdio::from(out)).stderr(Stdio::from(err)),
        Err(_) => cmd.stdout(Stdio::null()).stderr(Stdio::null()),
    };
    winproc::hide_console(&mut cmd);
    cmd.spawn().map_err(|e| format!("Не вдалося почати оновлення: {e}"))
}

/// A power cut or a crash has interrupted a switch: the helper brings the old version back and opens the window again.
/// True means that this process has to leave at once.
pub fn unfinished(layout: &Layout) -> bool {
    layout.package.is_some()
        && matches!(read(&layout.root), Stage::Busy(_) | Stage::Leave)
        && run_helper(&layout.root, "resume").is_ok()
}

/// The page has paused the farm and asks to switch. Everything that can be refused is refused before the core stops.
#[tauri::command(async)]
pub fn install_update(app: AppHandle, backend: State<'_, Arc<Backend>>) -> Result<(), String> {
    let root = backend.layout().root.clone();
    if backend.layout().package.is_none() {
        return Err("Цю копію збирає розробник".into());
    }
    if !backend.owns_core() {
        return Err("Ядро запущене поза програмою. Зупиніть його там, де запускали".into());
    }
    if read(&root) != Stage::Ready || helper(&root).is_none() {
        return Err("Оновлення не підготовлено".into());
    }
    if !backend.port().is_some_and(armed) {
        return Err("Ферма ще завершує роботу".into());
    }
    let backend = Arc::clone(&backend);
    thread::spawn(move || switch(&app, &backend, &root));
    Ok(())
}

/// The farm is paused: no job runs and none may start.
fn armed(port: u16) -> bool {
    probe::request(port, "GET", "/api/updates", &[], Duration::from_secs(5)).is_ok_and(|r| paused(&r.body))
}

fn paused(body: &str) -> bool {
    serde_json::from_str::<Value>(body).is_ok_and(|v| v["pause"]["armed"].as_bool() == Some(true))
}

fn switch(app: &AppHandle, backend: &Arc<Backend>, root: &Path) {
    nav::show_splash(app);
    backend.stop();
    backend.updating("Готую оновлення…");
    let mut child = match run_helper(root, "switch") {
        Ok(child) => child,
        Err(_) => return backend.start(app.clone()),
    };
    loop {
        thread::sleep(Duration::from_millis(300));
        let ended = !matches!(child.try_wait(), Ok(None));
        match read(root) {
            Stage::Leave => return app.exit(0),
            Stage::Busy(text) if !ended => backend.updating(text),
            _ if ended => return backend.start(app.clone()), // refused: the old version works on, the page says why
            _ => {}
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_window_leaves_only_when_files_change() {
        assert_eq!(stage(r#"{"phase":"ready"}"#), Stage::Ready);
        assert!(matches!(stage(r#"{"phase":"trial"}"#), Stage::Busy(_)));
        for phase in ["close", "swap", "verify", "rollback"] {
            assert_eq!(stage(&format!(r#"{{"phase":"{phase}"}}"#)), Stage::Leave);
        }
        for text in
            [r#"{"phase":"done"}"#, r#"{"phase":"refused"}"#, r#"{"phase":"returned"}"#, "{}", "", "{\"phase\":"]
        {
            assert_eq!(stage(text), Stage::Idle, "{text}");
        }
    }

    #[test]
    fn a_farm_at_work_is_not_paused() {
        assert!(paused(r#"{"pause":{"on":true,"armed":true}}"#));
        assert!(!paused(r#"{"pause":{"on":true,"armed":false,"waits":"створення відео"}}"#));
        assert!(!paused("<html>"));
    }
}
