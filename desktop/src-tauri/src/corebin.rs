//! The core binary on disk: run a private copy (so bin\factory.exe is never locked and agents can
//! rebuild it), swap a freshly built one in even while another process runs it, keep one previous
//! version for rollback, and locate the checkout the app can rebuild from.

use std::fs;
use std::io;
use std::path::{Path, PathBuf};
use std::time::{SystemTime, UNIX_EPOCH};

use crate::paths::Layout;

pub const RUN_NAME: &str = "factory.exe";
pub const PREV_NAME: &str = "factory.prev.exe";

/// A checkout with go.mod and cmd\factory: the farm root first, then the folder the app runs from.
pub fn source_root(layout: &Layout) -> Option<PathBuf> {
    [&layout.root, &layout.home].into_iter().find(|d| is_source(d)).cloned()
}

pub fn is_source(dir: &Path) -> bool {
    dir.join("go.mod").is_file() && dir.join("cmd").join("factory").is_dir()
}

fn stamp(path: &Path) -> Option<(u64, SystemTime)> {
    let meta = fs::metadata(path).ok()?;
    Some((meta.len(), meta.modified().ok()?))
}

/// Make `<dir>\factory.exe` an exact copy of `src` (same size and modification time) and return it.
/// std::fs::copy keeps the modification time on Windows, so an unchanged build is not copied again.
pub fn stage(src: &Path, dir: &Path) -> io::Result<PathBuf> {
    fs::create_dir_all(dir)?;
    let run = dir.join(RUN_NAME);
    if stamp(src).is_some() && stamp(src) == stamp(&run) {
        return Ok(run);
    }
    let part = dir.join("factory.exe.part");
    fs::copy(src, &part)?;
    fs::rename(&part, &run)?;
    Ok(run)
}

/// Remember the version that runs now, so «Повернути попередню» and the automatic rollback can use it.
pub fn keep_previous(dir: &Path) -> io::Result<bool> {
    let run = dir.join(RUN_NAME);
    if !run.is_file() {
        return Ok(false);
    }
    let part = dir.join("factory.prev.exe.part");
    fs::copy(&run, &part)?;
    fs::rename(&part, dir.join(PREV_NAME))?;
    Ok(true)
}

/// Put `new` in place of `target`. Windows refuses to overwrite a running image but allows renaming
/// it, so the old file is moved aside first; leftovers are removed once nothing runs them.
pub fn replace(target: &Path, new: &Path) -> io::Result<()> {
    let secs = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
    let aside = target.with_extension(format!("exe.old-{secs}"));
    let moved = target.exists();
    if moved {
        fs::rename(target, &aside)?;
    }
    if let Err(e) = fs::rename(new, target) {
        if moved {
            let _ = fs::rename(&aside, target);
        }
        return Err(e);
    }
    sweep(target);
    Ok(())
}

/// Delete `factory.exe.old-*` next to `target`; a file still running elsewhere simply stays.
pub fn sweep(target: &Path) {
    let (Some(dir), Some(name)) = (target.parent(), target.file_name()) else { return };
    let prefix = format!("{}.old-", name.to_string_lossy());
    if let Ok(entries) = fs::read_dir(dir) {
        for entry in entries.flatten() {
            if entry.file_name().to_string_lossy().starts_with(&prefix) {
                let _ = fs::remove_file(entry.path());
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn scratch(name: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("frankenstein-corebin-{}-{name}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    #[test]
    fn stage_copies_once_and_follows_new_builds() {
        let dir = scratch("stage");
        let src = dir.join("bin").join("factory.exe");
        fs::create_dir_all(src.parent().unwrap()).unwrap();
        fs::write(&src, b"v1").unwrap();
        let core = dir.join("core");
        let run = stage(&src, &core).unwrap();
        assert_eq!(fs::read(&run).unwrap(), b"v1");
        assert_eq!(stamp(&run), stamp(&src));
        fs::write(&src, b"v2-longer").unwrap();
        assert_eq!(fs::read(stage(&src, &core).unwrap()).unwrap(), b"v2-longer");
        assert!(keep_previous(&core).unwrap());
        assert_eq!(fs::read(core.join(PREV_NAME)).unwrap(), b"v2-longer");
        fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn replace_swaps_and_sweeps_leftovers() {
        let dir = scratch("replace");
        let target = dir.join("factory.exe");
        fs::write(&target, b"old").unwrap();
        fs::write(dir.join("factory.exe.old-1"), b"stale").unwrap();
        let next = dir.join("factory.next.exe");
        fs::write(&next, b"new").unwrap();
        replace(&target, &next).unwrap();
        assert_eq!(fs::read(&target).unwrap(), b"new");
        assert!(!next.exists());
        let left: Vec<_> = fs::read_dir(&dir).unwrap().flatten().map(|e| e.file_name()).collect();
        assert_eq!(left, vec![std::ffi::OsString::from("factory.exe")]);
        assert!(replace(&target, &dir.join("missing.exe")).is_err());
        assert_eq!(fs::read(&target).unwrap(), b"new", "a failed swap restores the old file");
        fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn source_needs_go_mod_and_cmd_factory() {
        let dir = scratch("source");
        assert!(!is_source(&dir));
        fs::write(dir.join("go.mod"), "module farms\n").unwrap();
        fs::create_dir_all(dir.join("cmd").join("factory")).unwrap();
        assert!(is_source(&dir));
        fs::remove_dir_all(dir).unwrap();
    }
}
