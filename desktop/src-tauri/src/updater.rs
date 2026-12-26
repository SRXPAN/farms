//! «Оновити програму»: rebuild the core from the farm's checkout, optionally run the tests and sync
//! adapter environments, then swap the new build in and restart. If the new core does not come up,
//! the previous one is put back on its own. «Зібрати інсталятор» rebuilds the shell itself.

use std::fs::{self, File, OpenOptions};
use std::io::Write;
use std::path::Path;
use std::process::Command;
use std::sync::atomic::{AtomicBool, Ordering::SeqCst};
use std::sync::{Arc, Mutex, MutexGuard};
use std::thread;
use std::time::{Duration, Instant};

use serde::{Deserialize, Serialize};
use tauri::{AppHandle, Emitter};

use crate::backend::Backend;
use crate::{corebin, freshness, paths, runner};

const LOG_LINES: usize = 300;
const LOG_EMIT_INTERVAL: Duration = Duration::from_millis(120);
const RESTART_TIMEOUT: Duration = Duration::from_secs(150);

#[derive(Clone, Serialize)]
pub struct Step {
    pub name: String,
    pub state: String,
}

#[derive(Clone, Serialize, Default)]
pub struct Job {
    pub kind: String,
    pub running: bool,
    pub steps: Vec<Step>,
    pub log: Vec<String>,
    pub error: Option<String>,
    pub done: Option<String>,
    pub installer: Option<String>,
}

#[derive(Deserialize, Default)]
pub struct Options {
    #[serde(default)]
    pub tests: bool,
    #[serde(default)]
    pub adapters: bool,
}

#[derive(Default)]
pub struct Updater {
    job: Mutex<Job>,
    file: Mutex<Option<File>>,
    app: Mutex<Option<AppHandle>>,
    last_emit: Mutex<Option<Instant>>,
    busy: AtomicBool,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(|e| e.into_inner())
}

impl Updater {
    pub fn set_app(&self, app: AppHandle) {
        *lock(&self.app) = Some(app);
    }

    pub fn snapshot(&self) -> Job {
        lock(&self.job).clone()
    }

    fn emit_job(&self, app: Option<&AppHandle>) {
        if let Some(handle) = app {
            *lock(&self.last_emit) = Some(Instant::now());
            let _ = handle.emit("desktop-update-job", self.snapshot());
        }
    }

    fn emit_log_throttled(&self, app: Option<&AppHandle>) {
        let should_emit = {
            let last = lock(&self.last_emit);
            last.is_none_or(|t| t.elapsed() >= LOG_EMIT_INTERVAL)
        };
        if should_emit {
            self.emit_job(app);
        }
    }

    fn line(&self, app: Option<&AppHandle>, text: &str) {
        let mut job = lock(&self.job);
        job.log.push(text.to_string());
        let extra = job.log.len().saturating_sub(LOG_LINES);
        job.log.drain(..extra);
        drop(job);
        if let Some(f) = lock(&self.file).as_mut() {
            let _ = writeln!(f, "{text}");
        }
        self.emit_log_throttled(app);
    }

    fn set_step(&self, app: Option<&AppHandle>, name: &str, state: &str) {
        if let Some(step) = lock(&self.job).steps.iter_mut().find(|s| s.name == name) {
            step.state = state.into();
        }
        self.emit_job(app);
    }

    /// Mark a step active, run it, then done or failed.
    fn step<T>(
        &self,
        app: Option<&AppHandle>,
        name: &str,
        work: impl FnOnce() -> Result<T, String>,
    ) -> Result<T, String> {
        self.set_step(app, name, "active");
        self.line(app, &format!("== {name}"));
        let out = work();
        self.set_step(app, name, if out.is_ok() { "done" } else { "failed" });
        out
    }

    fn exec(&self, app: Option<&AppHandle>, cmd: &mut Command, what: &str) -> Result<(), String> {
        runner::run(cmd, what, &mut |l| self.line(app, l))
    }

    /// Start a job in the background unless one is running. `work` returns the success message.
    fn launch(
        self: &Arc<Self>,
        app: Option<AppHandle>,
        backend: &Arc<Backend>,
        kind: &str,
        steps: &[&str],
        work: impl FnOnce(&Updater, Option<&AppHandle>) -> Result<String, String> + Send + 'static,
    ) -> Result<(), String> {
        if self.busy.swap(true, SeqCst) {
            return Err("Оновлення вже виконується".into());
        }
        let steps = steps.iter().map(|n| Step { name: (*n).into(), state: "pending".into() }).collect();
        *lock(&self.job) = Job { kind: kind.into(), running: true, steps, ..Job::default() };
        *lock(&self.last_emit) = None;
        let log = backend.layout().log_dir().join("desktop_update.log");
        let _ = fs::create_dir_all(backend.layout().log_dir());
        let _ = paths::rotate(&log, paths::LOG_LIMIT);
        *lock(&self.file) = OpenOptions::new().create(true).append(true).open(&log).ok();
        self.emit_job(app.as_ref());
        self.line(app.as_ref(), &format!("--- Frankenstein: {kind} ---"));
        let me = Arc::clone(self);
        thread::spawn(move || {
            let result = work(&me, app.as_ref());
            {
                let mut job = lock(&me.job);
                job.running = false;
                match &result {
                    Ok(msg) => job.done = Some(msg.clone()),
                    Err(err) => job.error = Some(err.clone()),
                }
            }
            me.line(app.as_ref(), result.as_ref().map_or_else(|e| e.as_str(), |m| m.as_str()));
            me.emit_job(app.as_ref());
            *lock(&me.file) = None;
            me.busy.store(false, SeqCst);
        });
        Ok(())
    }

    pub fn update_core(self: &Arc<Self>, app: AppHandle, backend: Arc<Backend>, opts: Options) -> Result<(), String> {
        let source =
            corebin::source_root(backend.layout()).ok_or("Немає вихідного коду ферми (go.mod і cmd\\factory)")?;
        if !backend.owns_core() {
            return Err("Ядро запущене поза програмою: зупиніть його там, де запускали".into());
        }
        let mut steps = vec!["Збірка ядра", "Перевірка збірки"];
        if opts.tests {
            steps.push("Тести");
        }
        if opts.adapters {
            steps.push("Середовища адаптерів");
        }
        steps.push("Перезапуск ядра");
        let b = Arc::clone(&backend);
        let handle = app.clone();
        self.launch(Some(app), &backend, "core", &steps, move |up, evt_app| {
            up.core_job(&handle, evt_app, &b, &opts, &source)
        })
    }

    fn core_job(
        &self,
        app: &AppHandle,
        evt_app: Option<&AppHandle>,
        backend: &Arc<Backend>,
        opts: &Options,
        source: &Path,
    ) -> Result<String, String> {
        let go = runner::go(source).ok_or("Go не знайдено: встановіть Go 1.23+ або додайте його в PATH")?;
        let bin = source.join("bin");
        let next = bin.join("factory.next.exe");
        self.step(evt_app, "Збірка ядра", || {
            let mut cmd = runner::go_command(&go, source);
            cmd.args(["build", "-trimpath", "-o"]).arg(&next).arg("./cmd/factory");
            self.exec(evt_app, &mut cmd, "go build")
        })?;
        let version = self.step(evt_app, "Перевірка збірки", || {
            let mut last = String::new();
            runner::run(Command::new(&next).arg("version"), "factory version", &mut |l| {
                last = l.to_string();
                self.line(evt_app, l);
            })?;
            Ok(last)
        })?;
        if opts.tests {
            self.step(evt_app, "Тести", || {
                self.exec(evt_app, runner::go_command(&go, source).args(["vet", "./..."]), "go vet")?;
                self.exec(evt_app, runner::go_command(&go, source).args(["test", "./...", "-count=1"]), "go test")
            })?;
        }
        if opts.adapters {
            self.step(evt_app, "Середовища адаптерів", || self.sync_adapters(evt_app, source))?;
        }
        self.step(evt_app, "Перезапуск ядра", || {
            let core_dir = &backend.layout().core_dir;
            let _ = corebin::keep_previous(core_dir);
            corebin::replace(&bin.join("factory.exe"), &next)
                .map_err(|e| format!("Не вдалося замінити bin\\factory.exe: {e}"))?;
            if self.restart(app, backend) {
                return Ok(());
            }
            self.line(evt_app, "Нова версія не запустилася, повертаю попередню");
            self.put_back(&bin, core_dir)?;
            self.restart(app, backend);
            Err("Нова версія не запустилася, повернуто попередню. Подробиці в журналі вище".into())
        })?;
        crate::tray::notify(app, "Програму оновлено");
        Ok(format!("Оновлено: {version}"))
    }

    fn sync_adapters(&self, app: Option<&AppHandle>, source: &Path) -> Result<(), String> {
        let stale: Vec<_> = freshness::adapters(source).into_iter().filter(|a| a.stale).collect();
        if stale.is_empty() {
            self.line(app, "Усі середовища актуальні");
            return Ok(());
        }
        let uv = runner::uv(source).ok_or("uv не знайдено (tools\\uv\\uv.exe)")?;
        for adapter in stale {
            let mut cmd = Command::new(&uv);
            cmd.current_dir(&adapter.dir).args(["sync", "--locked", "--python", "3.11"]);
            for (key, sub) in [("UV_PYTHON_INSTALL_DIR", "python"), ("UV_CACHE_DIR", "python-cache")] {
                let dir = source.join("tools").join(sub);
                if dir.is_dir() {
                    cmd.env(key, dir);
                }
            }
            self.exec(app, &mut cmd, &format!("uv sync {}", adapter.name))?;
            freshness::mark_synced(&adapter.dir);
        }
        Ok(())
    }

    /// Stop and start the core from bin\factory.exe; true once it answers /api/health.
    fn restart(&self, app: &AppHandle, backend: &Arc<Backend>) -> bool {
        backend.stop();
        backend.start(app.clone());
        let phase = backend.wait_settled(RESTART_TIMEOUT);
        self.line(Some(app), &format!("Ядро: {phase}"));
        phase == "ready"
    }

    /// bin\factory.exe ← the saved previous version, and the version being replaced becomes the new previous.
    fn put_back(&self, bin: &Path, core_dir: &Path) -> Result<(), String> {
        let prev = core_dir.join(corebin::PREV_NAME);
        if !prev.is_file() {
            return Err("Попередньої версії немає".into());
        }
        let next = bin.join("factory.next.exe");
        fs::copy(&prev, &next).map_err(|e| format!("Не вдалося скопіювати попередню версію: {e}"))?;
        let _ = corebin::keep_previous(core_dir);
        corebin::replace(&bin.join("factory.exe"), &next)
            .map_err(|e| format!("Не вдалося повернути попередню версію: {e}"))
    }

    pub fn rollback(self: &Arc<Self>, app: AppHandle, backend: Arc<Backend>) -> Result<(), String> {
        let source = corebin::source_root(backend.layout()).ok_or("Немає вихідного коду ферми")?;
        if !backend.owns_core() {
            return Err("Ядро запущене поза програмою".into());
        }
        let b = Arc::clone(&backend);
        let handle = app.clone();
        self.launch(
            Some(app),
            &backend,
            "rollback",
            &["Повернення версії", "Перезапуск ядра"],
            move |up, evt_app| {
                up.step(evt_app, "Повернення версії", || {
                    up.put_back(&source.join("bin"), &b.layout().core_dir)
                })?;
                up.step(evt_app, "Перезапуск ядра", || {
                    if up.restart(&handle, &b) {
                        Ok(())
                    } else {
                        Err("Ядро не запустилося".into())
                    }
                })?;
                Ok("Повернуто попередню версію".into())
            },
        )
    }

    pub fn build_shell(self: &Arc<Self>, backend: Arc<Backend>) -> Result<(), String> {
        let source = corebin::source_root(backend.layout()).ok_or("Немає вихідного коду ферми")?;
        let script = source.join("scripts").join("build_desktop.ps1");
        if !script.is_file() {
            return Err("Не знайдено scripts\\build_desktop.ps1".into());
        }
        let app = lock(&self.app).clone();
        self.launch(app, &backend, "shell", &["Збірка програми"], move |up, evt_app| {
            up.step(evt_app, "Збірка програми", || {
                // Windows PowerShell 5.1 writes the console code page unless told otherwise.
                let command = format!(
                    "[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false; & '{}' -SkipGo; exit $LASTEXITCODE",
                    script.display()
                );
                let mut cmd = Command::new("powershell.exe");
                cmd.current_dir(&source).args(["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", &command]);
                up.exec(evt_app, &mut cmd, "build_desktop.ps1")
            })?;
            let setup = source.join("dist").join("desktop").join("Frankenstein-Setup.exe");
            if !setup.is_file() {
                return Err("Інсталятор не з'явився в dist\\desktop".into());
            }
            lock(&up.job).installer = Some(setup.to_string_lossy().into_owned());
            Ok("Інсталятор зібрано".into())
        })
    }
}
