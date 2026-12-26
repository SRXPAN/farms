//! What changed since the last build: newest source file of the core and of the shell, Git state,
//! and Python adapters whose locked dependencies are newer than their last sync.

use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::time::{Duration, SystemTime};

use serde::Serialize;

use crate::runner;

/// Sources compiled into factory.exe (Go code, embedded Workbench, migrations, embedded docs).
pub const CORE_SOURCES: &[&str] = &["cmd", "internal", "migrations", "docs", "go.mod", "go.sum"];
/// Sources compiled into Frankenstein.exe.
pub const SHELL_SOURCES: &[&str] = &[
    "desktop/src-tauri/src",
    "desktop/src-tauri/Cargo.toml",
    "desktop/src-tauri/tauri.conf.json",
    "desktop/src-tauri/capabilities",
    "desktop/src-tauri/icons",
    "desktop/src-tauri/build.rs",
    "desktop/src-tauri/nsis",
    "desktop/ui",
];
const SKIP_DIRS: &[&str] = &[".cache", ".git", ".venv", "target", "node_modules", "__pycache__", "gen", "resources"];
/// A locked or huge repository must not hold the build tab: without Git its lines are simply absent.
const GIT_TIMEOUT: Duration = Duration::from_millis(1500);
/// Written into an adapter's .venv after a successful `uv sync --locked`.
pub const SYNC_MARK: &str = ".frankenstein-sync";

pub fn mtime(path: &Path) -> Option<SystemTime> {
    fs::metadata(path).ok()?.modified().ok()
}

pub fn unix(t: Option<SystemTime>) -> Option<u64> {
    t?.duration_since(SystemTime::UNIX_EPOCH).ok().map(|d| d.as_secs())
}

/// The most recently modified file under `base/<rel>` for every listed path, skipping build caches.
pub fn newest(base: &Path, rels: &[&str]) -> Option<(SystemTime, PathBuf)> {
    let mut best: Option<(SystemTime, PathBuf)> = None;
    let mut stack: Vec<PathBuf> = rels.iter().map(|r| base.join(r)).collect();
    while let Some(path) = stack.pop() {
        let Ok(meta) = fs::metadata(&path) else { continue };
        if meta.is_dir() {
            let skip = path.file_name().is_some_and(|n| SKIP_DIRS.contains(&n.to_string_lossy().as_ref()));
            if !skip {
                if let Ok(entries) = fs::read_dir(&path) {
                    stack.extend(entries.flatten().map(|e| e.path()));
                }
            }
        } else if let Ok(t) = meta.modified() {
            if best.as_ref().is_none_or(|(b, _)| t > *b) {
                best = Some((t, path));
            }
        }
    }
    best.map(|(t, p)| (t, p.strip_prefix(base).map(Path::to_path_buf).unwrap_or(p)))
}

#[derive(Clone, Serialize)]
pub struct CommitNote {
    pub hash: String,
    pub date: String,
    pub subject: String,
}

#[derive(Clone, Serialize)]
pub struct GitInfo {
    pub head: String,
    pub subject: String,
    pub dirty: usize,
}

fn git_out(git: &Path, source: &Path, args: &[&str]) -> Option<String> {
    let mut cmd = Command::new(git);
    cmd.current_dir(source).args(args).env("GIT_OPTIONAL_LOCKS", "0").env("GIT_TERMINAL_PROMPT", "0");
    runner::output(&mut cmd, GIT_TIMEOUT)
}

/// Commit and uncommitted file count, shown next to the running core; None without Git.
pub fn git(source: &Path) -> Option<GitInfo> {
    let git = runner::git()?;
    let line = git_out(&git, source, &["log", "-1", "--format=%h%x09%s"])?;
    let (head, subject) = line.split_once('\t').unwrap_or((&line, ""));
    let dirty = git_out(&git, source, &["status", "--porcelain"]).map_or(0, |s| s.lines().count());
    Some(GitInfo { head: head.to_string(), subject: subject.to_string(), dirty })
}

/// Recent commits shown inside the desktop updater card.
pub fn recent_commits(source: &Path, limit: usize) -> Vec<CommitNote> {
    let Some(git) = runner::git() else { return Vec::new() };
    let n = format!("-n{}", limit.clamp(1, 20));
    let Some(raw) = git_out(&git, source, &["log", &n, "--format=%h%x09%cs%x09%s"]) else {
        return Vec::new();
    };
    raw.lines()
        .filter_map(|line| {
            let mut parts = line.splitn(3, '\t');
            Some(CommitNote {
                hash: parts.next()?.to_string(),
                date: parts.next()?.to_string(),
                subject: parts.next()?.to_string(),
            })
        })
        .collect()
}

#[derive(Clone, Serialize)]
pub struct Adapter {
    pub name: String,
    #[serde(skip)]
    pub dir: PathBuf,
    pub stale: bool,
}

/// adapters\<stage>\<name> with a uv.lock; stale when it has no .venv or its lock or pyproject is
/// newer than the last sync (uv install into site-packages or the app's own sync).
pub fn adapters(source: &Path) -> Vec<Adapter> {
    let mut found = Vec::new();
    let Ok(stages) = fs::read_dir(source.join("adapters")) else { return found };
    for stage in stages.flatten().filter(|e| e.path().is_dir()) {
        let Ok(names) = fs::read_dir(stage.path()) else { continue };
        for dir in names.flatten().map(|e| e.path()).filter(|p| p.join("uv.lock").is_file()) {
            let deps = [mtime(&dir.join("uv.lock")), mtime(&dir.join("pyproject.toml"))].into_iter().flatten().max();
            // uv rewrites site-packages on every install, so an environment set up outside the app
            // counts as synced from that moment; the app's own sync leaves SYNC_MARK.
            let venv = dir.join(".venv");
            let synced = [mtime(&venv.join(SYNC_MARK)), mtime(&venv.join("Lib").join("site-packages"))]
                .into_iter()
                .flatten()
                .max();
            let stale = !dir.join(".venv").is_dir() || synced.is_none() || deps > synced;
            let name = format!(
                "{}/{}",
                stage.file_name().to_string_lossy(),
                dir.file_name().unwrap_or_default().to_string_lossy()
            );
            found.push(Adapter { name, dir, stale });
        }
    }
    found.sort_by(|a, b| a.name.cmp(&b.name));
    found
}

pub fn mark_synced(dir: &Path) {
    let _ = fs::write(dir.join(".venv").join(SYNC_MARK), b"synced by Frankenstein\n");
}

#[cfg(test)]
mod tests {
    use super::*;

    fn scratch(name: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("frankenstein-fresh-{}-{name}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    fn write(path: &Path) {
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(path, b"x").unwrap();
    }

    #[test]
    fn newest_skips_caches_and_reports_relative_path() {
        let dir = scratch("newest");
        write(&dir.join("internal").join("a.go"));
        std::thread::sleep(Duration::from_millis(30));
        write(&dir.join("internal").join("server").join("web").join("app.js"));
        std::thread::sleep(Duration::from_millis(30));
        write(&dir.join("internal").join(".cache").join("ignored.go"));
        let (_, rel) = newest(&dir, &["internal", "missing"]).unwrap();
        assert_eq!(rel, Path::new("internal").join("server").join("web").join("app.js"));
        assert!(newest(&dir, &["missing"]).is_none());
        fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn adapters_are_stale_until_synced_and_again_after_lock_changes() {
        let dir = scratch("adapters");
        let tts = dir.join("adapters").join("mutator").join("tts");
        write(&tts.join("uv.lock"));
        write(&dir.join("adapters").join("mutator").join("notes").join("README.md"));
        assert!(adapters(&dir)[0].stale, "no .venv yet");
        fs::create_dir_all(tts.join(".venv")).unwrap();
        assert!(adapters(&dir)[0].stale, ".venv without packages or mark");
        std::thread::sleep(Duration::from_millis(30));
        fs::create_dir_all(tts.join(".venv").join("Lib").join("site-packages")).unwrap();
        assert!(!adapters(&dir)[0].stale, "an environment installed by uv outside the app is synced");
        std::thread::sleep(Duration::from_millis(30));
        write(&tts.join("uv.lock"));
        assert!(adapters(&dir)[0].stale, "lock changed after the install");
        std::thread::sleep(Duration::from_millis(30));
        mark_synced(&tts);
        let list = adapters(&dir);
        assert_eq!((list.len(), list[0].name.as_str(), list[0].stale), (1, "mutator/tts", false));
        std::thread::sleep(Duration::from_millis(30));
        write(&tts.join("uv.lock"));
        assert!(adapters(&dir)[0].stale);
        fs::remove_dir_all(dir).unwrap();
    }
}
