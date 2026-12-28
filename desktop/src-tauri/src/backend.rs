//! factory.exe lifecycle: choose a port, start it hidden inside a Job Object, wait for
//! /api/health, hand the window to the Workbench, restart after a crash and stop it with the
//! one-time token (the Job Object finishes whatever is still alive after the grace period).

use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::Path;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicU32, AtomicU64, Ordering::SeqCst};
use std::sync::{Arc, Mutex, MutexGuard};
use std::thread;
use std::time::{Duration, Instant};

use serde::Serialize;
use tauri::AppHandle;

use crate::corebin;
use crate::freshness;
use crate::nav;
use crate::paths::{self, Layout};
use crate::probe::{self, Slot};
use crate::winproc::{self, Job};

const READY_TIMEOUT: Duration = Duration::from_secs(15);
/// A large migration may keep a live core busy longer; it is waited for while the process lives.
const SLOW_TIMEOUT: Duration = Duration::from_secs(120);
const STOP_GRACE: Duration = Duration::from_secs(15);
const MAX_AUTO_RESTARTS: u32 = 3;
const STABLE_UPTIME: Duration = Duration::from_secs(600);

#[derive(Clone, Serialize)]
pub struct Status {
    pub phase: String,
    pub message: String,
    pub log_tail: Vec<String>,
    pub log_dir: String,
    pub url: Option<String>,
    pub attempt: u32,
    /// The build this core was started from (bin\factory.exe or the bundled one) and its time.
    pub core_path: Option<String>,
    pub core_built: Option<u64>,
}

struct Proc {
    child: Option<Child>,
    job: Option<Job>,
    port: u16,
    token: String,
    managed: bool,
    since: Instant,
}

pub struct Backend {
    layout: Layout,
    status: Mutex<Status>,
    proc: Mutex<Option<Proc>>,
    generation: AtomicU64,
    attempt: AtomicU32,
    crashes: AtomicU32,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

impl Backend {
    pub fn new(layout: Layout) -> Backend {
        let status = Status {
            phase: "starting".into(),
            message: "Запуск ядра…".into(),
            log_tail: Vec::new(),
            log_dir: layout.log_dir().to_string_lossy().into_owned(),
            url: None,
            attempt: 0,
            core_path: None,
            core_built: None,
        };
        Backend {
            layout,
            status: Mutex::new(status),
            proc: Mutex::new(None),
            generation: AtomicU64::new(0),
            attempt: AtomicU32::new(0),
            crashes: AtomicU32::new(0),
        }
    }

    pub fn status(&self) -> Status {
        lock(&self.status).clone()
    }

    pub fn root(&self) -> &Path {
        &self.layout.root
    }

    pub fn layout(&self) -> &Layout {
        &self.layout
    }

    pub fn port(&self) -> Option<u16> {
        lock(&self.proc).as_ref().map(|p| p.port)
    }

    /// Wait until a (re)start settles: "ready", "error" or "timeout".
    pub fn wait_settled(&self, timeout: Duration) -> String {
        let deadline = Instant::now() + timeout;
        while Instant::now() < deadline {
            let phase = lock(&self.status).phase.clone();
            if phase == "ready" || phase == "error" {
                return phase;
            }
            thread::sleep(Duration::from_millis(300));
        }
        "timeout".into()
    }

    pub fn log_dir(&self) -> std::path::PathBuf {
        self.layout.log_dir()
    }

    pub fn url(&self) -> Option<String> {
        lock(&self.status).url.clone()
    }

    /// False when the window only attached to a core started elsewhere (we hold no token).
    pub fn owns_core(&self) -> bool {
        lock(&self.proc).as_ref().is_none_or(|p| p.managed)
    }

    fn set(&self, phase: &str, message: &str) {
        let mut s = lock(&self.status);
        s.phase = phase.into();
        s.message = message.into();
        s.attempt = self.attempt.load(SeqCst);
        if phase != "ready" {
            s.url = None;
        }
        if phase != "error" {
            s.log_tail.clear();
        }
    }

    /// The farm is in the hands of the helper; the splash shows its step.
    pub fn updating(&self, message: &str) {
        self.set("updating", message);
    }

    pub fn start(self: &Arc<Self>, app: AppHandle) {
        let me = Arc::clone(self);
        thread::spawn(move || {
            let generation = me.generation.fetch_add(1, SeqCst) + 1;
            if let Err(message) = me.launch(&app, generation) {
                me.release();
                if me.generation.load(SeqCst) == generation {
                    me.fail(&app, &message);
                }
            }
        });
    }

    /// Splash «Повторити запуск» and tray «Перезапустити ядро»: stop what runs, start again.
    pub fn restart(self: &Arc<Self>, app: AppHandle) {
        let me = Arc::clone(self);
        thread::spawn(move || {
            nav::show_splash(&app);
            me.stop();
            me.crashes.store(0, SeqCst);
            me.start(app);
        });
    }

    fn launch(self: &Arc<Self>, app: &AppHandle, generation: u64) -> Result<(), String> {
        self.attempt.fetch_add(1, SeqCst);
        self.set("starting", "Запуск ядра…");
        crate::tray::set_tooltip(app, "Frankenstein · запуск ядра");
        let root = self.layout.root.clone();
        let _ = paths::seed_env(&root);
        fs::create_dir_all(self.layout.log_dir()).map_err(|e| format!("Не вдалося створити папку логів: {e}"))?;
        let slot = probe::choose_slot(probe::PORTS, probe::port_free, |p| probe::serves_root(p, &root))
            .ok_or("Порти 8080–8099 зайняті іншими програмами")?;
        let proc = match slot {
            Slot::Attach(port) => {
                Proc { child: None, job: None, port, token: String::new(), managed: false, since: Instant::now() }
            }
            Slot::Free(port) => self.spawn(port)?,
        };
        let (port, managed) = (proc.port, proc.managed);
        *lock(&self.proc) = Some(proc);
        self.set(
            "database",
            if managed {
                "Перевірка бази даних…"
            } else {
                "Підключення до запущеної ферми…"
            },
        );
        self.wait_ready(port, managed)?;
        if self.generation.load(SeqCst) != generation {
            return Ok(());
        }
        let url = format!("http://127.0.0.1:{port}/");
        self.set("ready", "Готово");
        lock(&self.status).url = Some(url.clone());
        nav::show_workbench_or_emit(app, &url);
        crate::tray::set_tooltip(app, &format!("Frankenstein · ферма працює на порту {port}"));
        self.watch(app.clone(), generation);
        Ok(())
    }

    fn spawn(&self, port: u16) -> Result<Proc, String> {
        let source = self.layout.factory().ok_or("Не знайдено factory.exe поруч із програмою або в bin\\")?;
        // Run a private copy: bin\factory.exe stays free for «Оновити програму» and for agents' builds.
        let exe = corebin::stage(&source, &self.layout.core_dir).unwrap_or_else(|_| source.clone());
        {
            let mut s = lock(&self.status);
            s.core_path = Some(source.to_string_lossy().into_owned());
            s.core_built = freshness::unix(freshness::mtime(&source));
        }
        let log_path = self.layout.log_file();
        let _ = paths::rotate(&log_path, paths::LOG_LIMIT);
        let mut log = OpenOptions::new()
            .create(true)
            .append(true)
            .open(&log_path)
            .map_err(|e| format!("Не вдалося відкрити {}: {e}", log_path.display()))?;
        let _ = writeln!(log, "\n{} {} ui --addr 127.0.0.1:{port} ---", paths::RUN_MARK, source.display());
        let token = winproc::random_token().map_err(|e| format!("Не вдалося створити токен: {e}"))?;
        let job = Job::new().map_err(|e| format!("Не вдалося створити Job Object: {e}"))?;
        let err_log = log.try_clone().map_err(|e| e.to_string())?;
        let mut cmd = Command::new(&exe);
        cmd.arg("ui")
            .arg("--no-browser")
            .arg("--root")
            .arg(&self.layout.root)
            .arg("--addr")
            .arg(format!("127.0.0.1:{port}"))
            .current_dir(&self.layout.root)
            .env("FACTORY_SHUTDOWN_TOKEN", &token)
            .stdin(Stdio::null())
            .stdout(Stdio::from(log))
            .stderr(Stdio::from(err_log));
        if let Some(program) = &self.layout.package {
            cmd.arg("--package").arg(program);
        }
        winproc::hide_console(&mut cmd);
        let mut child = cmd.spawn().map_err(|e| format!("Не вдалося запустити {}: {e}", exe.display()))?;
        if let Err(e) = job.assign(&child) {
            let _ = child.kill();
            let _ = child.wait();
            return Err(format!("Не вдалося прив'язати ядро до Job Object: {e}"));
        }
        Ok(Proc { child: Some(child), job: Some(job), port, token, managed: true, since: Instant::now() })
    }

    fn wait_ready(&self, port: u16, managed: bool) -> Result<(), String> {
        let start = Instant::now();
        let mut slow = false;
        loop {
            if let Some(code) = self.exit_code() {
                return Err(format!("Ядро завершилося під час запуску (код {code})"));
            }
            if probe::ready(port, &self.layout.root) {
                return Ok(());
            }
            let waited = start.elapsed();
            if waited > SLOW_TIMEOUT || (!managed && waited > READY_TIMEOUT) {
                return Err("Ядро не відповіло вчасно".into());
            }
            if waited > READY_TIMEOUT && !slow {
                slow = true;
                self.set("database", "Довше, ніж зазвичай: оновлення бази даних…");
            }
            thread::sleep(Duration::from_millis(250));
        }
    }

    /// Exit code of our own core once it has stopped; None while running or when attached.
    fn exit_code(&self) -> Option<String> {
        let mut guard = lock(&self.proc);
        let child = guard.as_mut()?.child.as_mut()?;
        match child.try_wait() {
            Ok(Some(status)) => Some(status.code().map_or_else(|| "?".into(), |c| c.to_string())),
            _ => None,
        }
    }

    fn watch(self: &Arc<Self>, app: AppHandle, generation: u64) {
        let me = Arc::clone(self);
        thread::spawn(move || {
            let mut misses = 0;
            for tick in 1u64.. {
                thread::sleep(Duration::from_secs(1));
                if me.generation.load(SeqCst) != generation {
                    return;
                }
                let (managed, port, uptime) = match lock(&me.proc).as_ref() {
                    Some(p) => (p.managed, p.port, p.since.elapsed()),
                    None => return,
                };
                let lost = if managed {
                    me.exit_code().map(|code| format!("Ядро несподівано зупинилося (код {code})"))
                } else if tick % 5 == 0 {
                    misses = if probe::ready(port, &me.layout.root) { 0 } else { misses + 1 };
                    (misses >= 3).then(|| "Зовнішнє ядро перестало відповідати".to_string())
                } else {
                    None
                };
                let Some(message) = lost else { continue };
                if me.generation.compare_exchange(generation, generation + 1, SeqCst, SeqCst).is_err() {
                    return;
                }
                me.release();
                if uptime > STABLE_UPTIME {
                    me.crashes.store(0, SeqCst);
                }
                if managed && me.crashes.fetch_add(1, SeqCst) < MAX_AUTO_RESTARTS {
                    me.set("starting", "Ядро зупинилося, перезапуск…");
                    nav::show_splash(&app);
                    thread::sleep(Duration::from_secs(2));
                    me.start(app);
                } else {
                    me.fail(&app, &message);
                }
                return;
            }
        });
    }

    fn fail(&self, app: &AppHandle, message: &str) {
        if crate::release::proving(&self.layout.root) {
            return app.exit(3);
        }
        self.set("error", message);
        lock(&self.status).log_tail = paths::last_run(&self.layout.log_file(), 30);
        crate::tray::set_tooltip(app, "Frankenstein · ядро не працює");
        nav::show_splash(app);
    }

    /// Kill whatever is left of our core without waiting (crash cleanup, failed start).
    fn release(&self) {
        if let Some(mut proc) = lock(&self.proc).take() {
            if let Some(job) = &proc.job {
                job.terminate();
            }
            if let Some(child) = proc.child.as_mut() {
                let _ = child.wait();
            }
        }
    }

    /// Graceful stop: token shutdown, up to 15 s for SQLite to close, then the Job Object ends
    /// the core and any FFmpeg or adapter it left behind. Blocks the calling thread.
    pub fn stop(&self) {
        self.generation.fetch_add(1, SeqCst);
        let Some(mut proc) = lock(&self.proc).take() else { return };
        if !proc.managed {
            return;
        }
        self.set("stopping", "Зупинка ядра…");
        let _ = probe::shutdown(proc.port, &proc.token);
        if let Some(child) = proc.child.as_mut() {
            let deadline = Instant::now() + STOP_GRACE;
            while Instant::now() < deadline && !matches!(child.try_wait(), Ok(Some(_))) {
                thread::sleep(Duration::from_millis(200));
            }
        }
        if let Some(job) = &proc.job {
            job.terminate();
        }
        if let Some(child) = proc.child.as_mut() {
            let _ = child.wait();
        }
    }

    /// Last resort on process exit: no grace period.
    pub fn kill_now(&self) {
        self.generation.fetch_add(1, SeqCst);
        self.release();
    }
}
