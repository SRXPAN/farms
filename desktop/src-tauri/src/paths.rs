//! Farm root, factory.exe and log locations, plus the small file helpers the launcher needs.

use std::fs;
use std::io::{self, Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};

/// Absolute folder that overrides the detected farm root (for example C:\SRX\farms).
pub const ROOT_ENV: &str = "FRANKENSTEIN_ROOT";
/// Setup writes this list of version files next to factory.exe (cmd/release pack).
pub const PACKAGE: &str = "package.json";
/// desktop_backend.log is moved to desktop_backend.log.1 above this size.
pub const LOG_LIMIT: u64 = 5 * 1024 * 1024;

#[derive(Clone, Debug)]
pub struct Layout {
    pub exe_dir: PathBuf,
    /// Installed copy or repository checkout that holds the core binary.
    pub home: PathBuf,
    /// Farm data: data\, logs\, .env, tools\. An installed copy keeps it outside of its own folder.
    pub root: PathBuf,
    /// Folder of an installed program: the core brings its version files into `root` before the start.
    pub package: Option<PathBuf>,
    /// Per-user app data folder where the running copy of factory.exe lives (never bin\).
    pub core_dir: PathBuf,
}

impl Layout {
    pub fn detect(core_dir: PathBuf) -> Layout {
        let exe_dir = std::env::current_exe()
            .ok()
            .and_then(|p| p.parent().map(Path::to_path_buf))
            .unwrap_or_else(|| PathBuf::from("."));
        let explicit = std::env::var_os(ROOT_ENV).map(PathBuf::from);
        let spare = std::env::var_os("LOCALAPPDATA").map(PathBuf::from);
        Layout::resolve(exe_dir, explicit, spare.as_deref(), core_dir)
    }

    fn resolve(exe_dir: PathBuf, explicit: Option<PathBuf>, spare: Option<&Path>, core_dir: PathBuf) -> Layout {
        let home = resolve_root(&exe_dir, None);
        let installed = exe_dir.join("factory.exe").is_file() && exe_dir.join(PACKAGE).is_file();
        let chosen = explicit.filter(|d| d.is_absolute() && d.is_dir());
        let root = match chosen {
            Some(dir) => dir,
            None if installed => data_root(&exe_dir, spare),
            None => home.clone(),
        };
        // The programs of a checkout belong to its developer, even when an installed window opens it.
        let package = (installed && !root.join("go.mod").is_file()).then(|| exe_dir.clone());
        Layout { exe_dir, home, root, package, core_dir }
    }

    pub fn factory(&self) -> Option<PathBuf> {
        find_factory(&self.exe_dir, &self.root, &self.home)
    }

    pub fn log_dir(&self) -> PathBuf {
        self.root.join("logs")
    }

    pub fn log_file(&self) -> PathBuf {
        self.log_dir().join("desktop_backend.log")
    }
}

/// Override (absolute, existing folder) → nearest ancestor with config\ and factory.exe or
/// bin\factory.exe (installed copy or repository checkout) → the executable's own folder.
pub fn resolve_root(exe_dir: &Path, explicit: Option<PathBuf>) -> PathBuf {
    if let Some(dir) = explicit.filter(|d| d.is_absolute() && d.is_dir()) {
        return dir;
    }
    for dir in exe_dir.ancestors() {
        let has_core = dir.join("factory.exe").is_file() || dir.join("bin").join("factory.exe").is_file();
        if has_core && dir.join("config").is_dir() {
            return dir.to_path_buf();
        }
    }
    exe_dir.to_path_buf()
}

/// Data of an installed copy: a neighbour «<program>-data», so that a new version or an uninstaller has nothing to do
/// with it. Version 0.1 kept the farm inside of the program folder: such a farm stays where it is.
pub fn data_root(exe_dir: &Path, spare: Option<&Path>) -> PathBuf {
    if exe_dir.join("data").join("factory.db").is_file() {
        return exe_dir.to_path_buf();
    }
    let name = format!("{}-data", exe_dir.file_name().map_or("Frankenstein".into(), |n| n.to_string_lossy()));
    let near = exe_dir.with_file_name(&name);
    match spare.map(|dir| dir.join(&name)) {
        // The program may stand where this user cannot write, and so may a folder somebody else has left there.
        Some(other) if !writable(&near) => other,
        _ => near,
    }
}

fn writable(dir: &Path) -> bool {
    let probe = dir.join(".frankenstein-write");
    let ok = fs::create_dir_all(dir).is_ok() && fs::write(&probe, b"").is_ok();
    let _ = fs::remove_file(probe);
    ok
}

/// The farm's own build (<root>\bin, rebuilt by «Оновити програму» or by agents) wins, then the
/// core bundled next to Frankenstein.exe, then the build of the checkout the app started from.
pub fn find_factory(exe_dir: &Path, root: &Path, home: &Path) -> Option<PathBuf> {
    [root.join("bin").join("factory.exe"), exe_dir.join("factory.exe"), home.join("bin").join("factory.exe")]
        .into_iter()
        .find(|p| p.is_file())
}

/// Windows paths compare case-insensitively, with either slash and an optional \\?\ prefix.
pub fn same_root(reported: &str, ours: &Path) -> bool {
    let a = normalize(reported);
    !a.is_empty() && a == normalize(&ours.to_string_lossy())
}

fn normalize(path: &str) -> String {
    let p = path.trim().replace('/', "\\");
    let p = p.strip_prefix("\\\\?\\").unwrap_or(&p);
    p.trim_end_matches('\\').to_lowercase()
}

/// A fresh install gets .env from the bundled template once; an existing .env is never touched.
pub fn seed_env(root: &Path) -> io::Result<bool> {
    let env = root.join(".env");
    let example = root.join(".env.example");
    if env.exists() || !example.is_file() {
        return Ok(false);
    }
    fs::copy(example, env).map(|_| true)
}

pub fn rotate(log: &Path, limit: u64) -> io::Result<()> {
    match fs::metadata(log) {
        Ok(meta) if meta.len() > limit => {
            let old = log.with_extension("log.1");
            let _ = fs::remove_file(&old);
            fs::rename(log, old)
        }
        _ => Ok(()),
    }
}

/// Header line that starts every launch in desktop_backend.log.
pub const RUN_MARK: &str = "--- Frankenstein:";

/// The last `n` lines of the latest launch only, from its RUN_MARK header on.
pub fn last_run(log: &Path, n: usize) -> Vec<String> {
    let lines = tail(log, 400);
    let start = lines.iter().rposition(|l| l.starts_with(RUN_MARK)).unwrap_or(0);
    let run = &lines[start..];
    run[run.len().saturating_sub(n)..].to_vec()
}

/// The last `n` non-empty lines of a log, read from at most its final 64 KiB.
pub fn tail(log: &Path, n: usize) -> Vec<String> {
    let Ok(mut file) = fs::File::open(log) else {
        return Vec::new();
    };
    let len = file.metadata().map(|m| m.len()).unwrap_or(0);
    let start = len.saturating_sub(64 * 1024);
    if file.seek(SeekFrom::Start(start)).is_err() {
        return Vec::new();
    }
    let mut raw = Vec::new();
    if file.read_to_end(&mut raw).is_err() {
        return Vec::new();
    }
    let text = String::from_utf8_lossy(&raw);
    let lines: Vec<String> =
        text.lines().skip(usize::from(start > 0)).map(|l| l.trim_end().to_string()).filter(|l| !l.is_empty()).collect();
    lines[lines.len().saturating_sub(n)..].to_vec()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn scratch(name: &str) -> PathBuf {
        let dir = std::env::temp_dir().join(format!("frankenstein-test-{}-{name}", std::process::id()));
        let _ = fs::remove_dir_all(&dir);
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    fn touch(path: &Path) {
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(path, b"x").unwrap();
    }

    #[test]
    fn repository_root_is_found_from_the_cargo_target_folder() {
        let root = scratch("repo");
        touch(&root.join("bin").join("factory.exe"));
        fs::create_dir_all(root.join("config")).unwrap();
        let exe_dir = root.join("desktop").join("src-tauri").join("target").join("debug");
        fs::create_dir_all(&exe_dir).unwrap();
        assert_eq!(resolve_root(&exe_dir, None), root);
        assert_eq!(find_factory(&exe_dir, &root, &root), Some(root.join("bin").join("factory.exe")));
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn installed_copy_is_its_own_root_and_own_build_wins() {
        let dir = scratch("install");
        touch(&dir.join("factory.exe"));
        touch(&dir.join("bin").join("factory.exe"));
        fs::create_dir_all(dir.join("config")).unwrap();
        assert_eq!(resolve_root(&dir, None), dir);
        // The farm's own build beats the bundled core so updates take effect.
        assert_eq!(find_factory(&dir, &dir, &dir), Some(dir.join("bin").join("factory.exe")));
        fs::remove_file(dir.join("bin").join("factory.exe")).unwrap();
        assert_eq!(find_factory(&dir, &dir, &dir), Some(dir.join("factory.exe")));
        fs::remove_dir_all(dir).unwrap();
    }

    #[test]
    fn a_program_from_setup_keeps_its_data_beside_itself() {
        let base = scratch("setup").join("Користувач Іван");
        let exe_dir = base.join("Мої програми").join("Frankenstein");
        touch(&exe_dir.join("factory.exe"));
        touch(&exe_dir.join(PACKAGE));
        fs::create_dir_all(exe_dir.join("config")).unwrap();
        let core = base.join("core");
        let near = base.join("Мої програми").join("Frankenstein-data");
        let fresh = Layout::resolve(exe_dir.clone(), None, Some(&base), core.clone());
        assert_eq!((fresh.root.clone(), fresh.package.clone()), (near.clone(), Some(exe_dir.clone())));
        assert_eq!(fresh.factory(), Some(exe_dir.join("factory.exe")));
        assert!(near.is_dir() && fs::read_dir(&near).unwrap().next().is_none(), "the probe leaves nothing");
        // A folder that cannot be made: the name is taken by a file.
        fs::remove_dir(&near).unwrap();
        touch(&near);
        assert_eq!(data_root(&exe_dir, Some(&base)), base.join("Frankenstein-data"));
        fs::remove_file(&near).unwrap();
        // A checkout opened by the installed window is never written to.
        let checkout = base.join("farms");
        touch(&checkout.join("go.mod"));
        let dev = Layout::resolve(exe_dir.clone(), Some(checkout.clone()), Some(&base), core.clone());
        assert_eq!((dev.root, dev.package), (checkout, None));
        // The farm of version 0.1 is found where it was.
        touch(&exe_dir.join("data").join("factory.db"));
        let old = Layout::resolve(exe_dir.clone(), None, Some(&base), core);
        assert_eq!((old.root, old.package), (exe_dir.clone(), Some(exe_dir)));
        fs::remove_dir_all(base.parent().unwrap()).unwrap();
    }

    #[test]
    fn override_must_be_an_existing_absolute_folder() {
        let exe_dir = scratch("override-exe");
        let farm = scratch("override-farm");
        assert_eq!(resolve_root(&exe_dir, Some(farm.clone())), farm);
        assert_eq!(resolve_root(&exe_dir, Some(farm.join("missing"))), exe_dir);
        assert_eq!(resolve_root(&exe_dir, Some(PathBuf::from("relative"))), exe_dir);
        assert_eq!(find_factory(&exe_dir, &farm, &farm), None);
        touch(&exe_dir.join("bin").join("factory.exe"));
        // A separate data folder still runs the core of the installation it was started from.
        assert_eq!(find_factory(&exe_dir, &farm, &exe_dir), Some(exe_dir.join("bin").join("factory.exe")));
        fs::remove_dir_all(exe_dir).unwrap();
        fs::remove_dir_all(farm).unwrap();
    }

    #[test]
    fn roots_compare_like_windows_paths() {
        let ours = Path::new(r"C:\SRX\farms");
        assert!(same_root(r"c:\srx\farms\", ours));
        assert!(same_root("C:/SRX/farms", ours));
        assert!(same_root(r"\\?\C:\SRX\farms", ours));
        assert!(!same_root(r"C:\SRX\farms2", ours));
        assert!(!same_root("", ours));
    }

    #[test]
    fn env_is_seeded_once_and_never_overwritten() {
        let root = scratch("env");
        assert!(!seed_env(&root).unwrap());
        fs::write(root.join(".env.example"), "A=1\n").unwrap();
        assert!(seed_env(&root).unwrap());
        fs::write(root.join(".env"), "A=2\n").unwrap();
        assert!(!seed_env(&root).unwrap());
        assert_eq!(fs::read_to_string(root.join(".env")).unwrap(), "A=2\n");
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn big_log_rotates_and_tail_keeps_last_lines() {
        let root = scratch("log");
        let log = root.join("desktop_backend.log");
        fs::write(&log, "one\r\ntwo\r\n\r\nthree\r\n").unwrap();
        assert_eq!(tail(&log, 2), vec!["two", "three"]);
        rotate(&log, 4).unwrap();
        assert!(!log.exists() && root.join("desktop_backend.log.1").exists());
        assert!(tail(&log, 5).is_empty());
        fs::write(&log, format!("{RUN_MARK} a ---\nold error\n{RUN_MARK} b ---\nnew error\n")).unwrap();
        assert_eq!(last_run(&log, 30), vec![format!("{RUN_MARK} b ---"), "new error".to_string()]);
        fs::remove_dir_all(root).unwrap();
    }
}
