//! Console tools for updates (go, uv, git, PowerShell): no window, inside their own Job Object so
//! quitting the app never leaves a build behind, with stdout and stderr streamed line by line.

use std::io::{BufRead, BufReader, Read};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::mpsc;
use std::thread;
use std::time::Duration;

use crate::winproc::{self, Job};

/// Run `cmd`, handing every output line to `sink`; Err carries a short Ukrainian reason.
pub fn run(cmd: &mut Command, what: &str, sink: &mut dyn FnMut(&str)) -> Result<(), String> {
    cmd.stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::piped());
    winproc::hide_console(cmd);
    let job = Job::new().map_err(|e| format!("{what}: Job Object: {e}"))?;
    let mut child = cmd.spawn().map_err(|e| format!("{what}: не вдалося запустити ({e})"))?;
    if let Err(e) = job.assign(&child) {
        let _ = child.kill();
        let _ = child.wait();
        return Err(format!("{what}: Job Object: {e}"));
    }
    let (tx, rx) = mpsc::channel::<String>();
    let readers: Vec<_> = [
        child.stdout.take().map(|s| Box::new(s) as Box<dyn Read + Send>),
        child.stderr.take().map(|s| Box::new(s) as Box<dyn Read + Send>),
    ]
    .into_iter()
    .flatten()
    .map(|stream| {
        let tx = tx.clone();
        thread::spawn(move || {
            for line in BufReader::new(stream).split(b'\n').map_while(Result::ok) {
                let text = String::from_utf8_lossy(&line).trim_end().to_string();
                if !text.is_empty() && tx.send(text).is_err() {
                    break;
                }
            }
        })
    })
    .collect();
    drop(tx);
    for line in rx {
        sink(&line);
    }
    for reader in readers {
        let _ = reader.join();
    }
    let status = child.wait().map_err(|e| format!("{what}: {e}"))?;
    if status.success() {
        Ok(())
    } else {
        Err(format!("{what} завершився з кодом {}", status.code().map_or_else(|| "?".into(), |c| c.to_string())))
    }
}

/// Output of a short read-only tool, or None when it fails or is still running after `timeout`.
/// The Job Object ends it together with its children, so nothing keeps the pipe open.
pub fn output(cmd: &mut Command, timeout: Duration) -> Option<String> {
    cmd.stdin(Stdio::null()).stdout(Stdio::piped()).stderr(Stdio::null());
    winproc::hide_console(cmd);
    let job = Job::new().ok()?;
    let mut child = cmd.spawn().ok()?;
    if job.assign(&child).is_err() {
        let _ = child.kill();
        let _ = child.wait();
        return None;
    }
    let mut stdout = child.stdout.take()?;
    let (tx, rx) = mpsc::channel();
    thread::spawn(move || {
        let mut raw = Vec::new();
        let ok = stdout.read_to_end(&mut raw).is_ok();
        let _ = tx.send(ok.then_some(raw));
    });
    let raw = rx.recv_timeout(timeout).ok().flatten();
    if raw.is_none() {
        let _ = child.kill();
    }
    let status = child.wait().ok()?;
    status.success().then(|| String::from_utf8_lossy(&raw.unwrap_or_default()).trim_end().to_string())
}

/// Find `<name>.exe` on PATH, then in the given fallback locations.
pub fn which(name: &str, fallbacks: &[PathBuf]) -> Option<PathBuf> {
    let exe = format!("{name}.exe");
    let on_path = std::env::var_os("PATH").map(|p| std::env::split_paths(&p).collect::<Vec<_>>()).unwrap_or_default();
    on_path.into_iter().map(|dir| dir.join(&exe)).chain(fallbacks.iter().cloned()).find(|p| p.is_file())
}

pub fn go(source: &Path) -> Option<PathBuf> {
    let program_files =
        std::env::var_os("ProgramFiles").map(PathBuf::from).unwrap_or_else(|| "C:\\Program Files".into());
    which(
        "go",
        &[
            program_files.join("Go").join("bin").join("go.exe"),
            source.join("tools").join("go").join("bin").join("go.exe"),
        ],
    )
}

pub fn uv(source: &Path) -> Option<PathBuf> {
    // The farm ships its own uv in tools\uv; prefer it over whatever is on PATH.
    let bundled = source.join("tools").join("uv").join("uv.exe");
    if bundled.is_file() {
        return Some(bundled);
    }
    which("uv", &[])
}

pub fn git() -> Option<PathBuf> {
    let program_files =
        std::env::var_os("ProgramFiles").map(PathBuf::from).unwrap_or_else(|| "C:\\Program Files".into());
    which("git", &[program_files.join("Git").join("cmd").join("git.exe")])
}

/// Go with the farm's local caches, exactly like the CLAUDE.md gate and start_factory.bat.
pub fn go_command(go: &Path, source: &Path) -> Command {
    let cache = source.join(".cache");
    let mut cmd = Command::new(go);
    cmd.current_dir(source)
        .env("GOCACHE", cache.join("go-build"))
        .env("GOMODCACHE", cache.join("gomod"))
        .env("GOPATH", cache.join("gopath"))
        .env("GOTOOLCHAIN", "local");
    cmd
}

#[cfg(all(test, windows))]
mod tests {
    use super::*;

    #[test]
    fn streams_both_outputs_and_reports_exit_code() {
        let mut lines = Vec::new();
        let mut cmd = Command::new("cmd.exe");
        cmd.args(["/c", "echo one& echo two 1>&2& exit /b 0"]);
        run(&mut cmd, "cmd", &mut |l| lines.push(l.to_string())).unwrap();
        lines.sort();
        assert_eq!(lines, vec!["one", "two"]);
        let mut failing = Command::new("cmd.exe");
        failing.args(["/c", "exit /b 3"]);
        let err = run(&mut failing, "Збірка", &mut |_| {}).unwrap_err();
        assert_eq!(err, "Збірка завершився з кодом 3");
    }

    #[test]
    fn output_never_waits_longer_than_the_timeout() {
        let mut quick = Command::new("cmd.exe");
        quick.args(["/c", "echo ready"]);
        assert_eq!(output(&mut quick, Duration::from_secs(10)).as_deref(), Some("ready"));
        let started = std::time::Instant::now();
        let mut stuck = Command::new("cmd.exe");
        stuck.args(["/c", "ping -n 20 127.0.0.1"]);
        assert!(output(&mut stuck, Duration::from_millis(400)).is_none());
        assert!(started.elapsed() < Duration::from_secs(5), "a stuck tool held the caller");
    }

    #[test]
    fn which_finds_cmd_and_fallbacks() {
        assert!(which("cmd", &[]).is_some());
        let fallback = std::env::temp_dir().join(format!("frankenstein-which-{}.exe", std::process::id()));
        std::fs::write(&fallback, b"x").unwrap();
        assert_eq!(which("definitely-not-a-tool-42", std::slice::from_ref(&fallback)), Some(fallback.clone()));
        std::fs::remove_file(fallback).unwrap();
    }
}
