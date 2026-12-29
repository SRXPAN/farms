# CLAUDE.md — єдина інструкція для агентів ферми

Цей файл і пов’язані розділи в [docs/specs/](docs/specs/index.md) утворюють єдину інструкцію для всіх агентів. Шляхи в тексті рахуються від кореня репозиторію.

Локальна ферма створює вертикальні відео для кількох брендів і керує їх розкладом, публікацією та аналітикою. Версію збірки показує `factory version`.

Єдине Go-ядро, SQLite WAL, локальні медіа та ізольовані адаптери. Мережу використовують лише вибрані джерела, провайдери й інтеграції. Робочі режими `topic_autopilot` та `long_talking_basic` описані в [§2](docs/specs/production.md).

## 0. ПОЧНИ ТУТ

### 0.1. Порядок читання
1. §0–§1 цього файлу — правила, перевірки, пастки.
2. [`TASKS.md`](TASKS.md) — **єдиний беклог**: що зроблено, що залишилося, за пріоритетом.
3. [`PROJECT_MAP.md`](PROJECT_MAP.md) — пакети, адаптери, міграції, контракти (авто, `factory map`).
4. Читай лише потрібні розділи за таблицею. Нумерація збережена. Системні правила §2.1 спільні для всіх адаптерів. Архівні звіти в `temp/` не визначають беклог.
5. З 29.12.2026 для кожної задачі застосовуй [04 · протокол агентів](docs/specs/agent_protocol.md). Для інтерфейсу додай [01 · UX](docs/specs/visual_design.md), для відео [02 · режисуру](docs/specs/video_style.md), для збереження, відновлення, витрат і доставки [03 · автономність](docs/specs/autonomy_contracts.md). Читай лише доречні частини.

| Розділ | Що регулює |
|---|---|
| [§0.2–§0.3](docs/specs/index.md) | Карта коду, тестів і джерел правил |
| [§2.2–§2.6](docs/specs/production.md) | Інгест, рецепти, LLM, рендер, публікація |
| [§3–§4](docs/specs/storage.md) | SQLite, стани, блокування, відновлення |
| [§5, §5.3, §5.12, §5.14](docs/specs/workbench.md) | Workbench, студії, Windows |
| [§5.1–§5.2, §5.4, §5.9](docs/specs/operations.md) | Бекапи, Telegram, автопілот, запуск |
| [§5.5–§5.6, §5.15–§5.16](docs/specs/delivery.md) | Android, QC, рішення за файлом, місії, паспорт каналу |
| [§5.7, §5.10](docs/specs/editorial.md) | Джерела, Vision, озвучка, монтаж, права |
| [§5.8, §5.11, §5.13](docs/specs/growth.md) | Когорти, Shield, облік, реплікація, GeoROI |
| [§5.17](docs/specs/settings.md) | Параметри `.env`: власник, джерело, застосування |
| [§5.18](docs/specs/distribution.md) | Склад пакета, мінімальний ПК, ліцензії |
| [§6](docs/specs/testing.md) | Обов’язкове покриття тестами |

## 1. ПРОТОКОЛ АГЕНТА

### 1.1. Правила

За [стандартом 04](docs/specs/agent_protocol.md) одна задача має один перевірний результат і відповідального за кожен файл. Виконавець перевіряє змінену поведінку, координатор проводить §1.2 на узгодженій ревізії. Розрізняй локальну перевірку, інтеграцію, незалежне QA й приймання людиною. Затвердження стандартів не надає дозволу на оплату, передачу матеріалів, публікацію чи реліз.

1. **Старт сесії:** `git status`, `git log --oneline -5`, прочитай `TASKS.md`. Незакомічені чужі зміни — робота інших агентів: не відкочуй і не переписуй їх, перевір mtime і працюй поруч.
2. **Працюємо тільки на `main`** в основному робочому дереві. Жодних побічних гілок, `git worktree`, одноразових Markdown-звітів чи тимчасових файлів у корені. Результати субагентів інтегруй у `main` у тій самій сесії. Паралельним агентам давай непересічні зони файлів.
3. **Закриття задачі:** гейт 1.2 зелений -> перенеси пункт у «Зроблено» в `TASKS.md` (хеш, а для поточного коміту — його тема) -> коміт на `main` лише на прохання власника. Повідомлення — англійською, `feat:|fix:|chore:` + суть.
4. **YAGNI per Phase (жорстко):** заборонено заглушки, таблиці/колонки, env-змінні, папки адаптерів, рецепти чи інтерфейси для фаз, вищих за активну. Виняток — базова схема `0001_init.sql`.
5. **Розмір файлів:** м'який ліміт ~300 рядків, жорстка стеля 400 («один файл — одна відповідальність»). `internal/db/registry.go` на стелі — нові запити виносити в окремі файли. Для UI стелю перевіряє `TestWebFilesStaySmall`.
6. **Типізація:** JSON Schema + Go-структури для IPC; `Pydantic v2` в адаптерах.
7. **Go-залежності:** stdlib + `modernc.org/sqlite` + `golang.org/x/sys/windows`. Будь-що інше — з обґрунтуванням у `PROJECT_MAP.md`. `go.mod`/`go.sum` без потреби не чіпати. У `cmd/factory/main.go` — `import _ "time/tzdata"`.
8. **Після структурних змін** — `factory map` (авто-секцію вручну не редагувати); `factory map --check` повертає `1`, якщо карта застаріла.
9. **UI:** vanilla JS/HTML/CSS/SVG через `go:embed`, без Node-білда, CDN і зовнішніх іконок. Лише реальні дані з API, без вигаданих показників і сирих статусів БД у підписах.
10. Міграції лише адитивні, за наступним вільним номером. Перевіряй на копії робочої БД. Зберігай резервний маршрут. Ваги в `tools/models/` звіряй за SHA-256. Код AGPL-3.0 не вбудовуй.
11. Зберігай нейтральні поверхні й палітру YouTube Studio з `tokens.css` (монохромна головна кнопка, синій лише для інтерактивного, червоний лише для знака, роботи автопілота, прогресу відео й помилок), власні меню вибору й SVG без емодзі. Керуйся `gemini-frontend-design`. UI слухає тільки loopback, записи перевіряють Host, Origin і `X-Factory-UI`. Секрети не потрапляють у Git, БД, журнал, JSON-відповіді UI або SSE.
12. Стан і розклад зберігає SQLite. Записи через `WithWriteTx`, захоплення через CAS, жодних транзакцій під час виклику адаптера. Після невизначеної відправки спершу звір результат на платформі. Аудіо для музики й SFX дозволене лише з підтвердженням [прав за SHA-256](docs/specs/editorial.md) у локальному `data/assets/rights.json`.

### 1.2. Гейт перед здачею (Git Bash, з кореня)

Усі автоматизовані перевірки й бенчмарки виконуються без оплати токенів. Використовуй локальні фікстури, валідований кеш, моки та тестове оточення без зовнішніх ключів. Перевірки оператора в `TASKS.md` лишаються окремими.

```bash
export GOCACHE=$PWD/.cache/go-build GOMODCACHE=$PWD/.cache/gomod GOPATH=$PWD/.cache/gopath GOTOOLCHAIN=local
export UV_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1
gofmt -l cmd internal migrations                  # порожньо
go vet ./... && go test ./... -count=1
go build -o bin/factory.exe ./cmd/factory         # UI-тести запускають саме bin/factory.exe
FARMS_MEDIA_SMOKE=1 go test ./internal/server ./internal/pipeline -run 'TestSoakOffline|TestM2OfflineRender' -count=1   # весь ланцюг офлайн, ~2 хв
powershell -ExecutionPolicy Bypass -File scripts/test_race.ps1
tools/ruff/ruff.exe check adapters tests
for d in adapters/*/*/; do (cd "$d" && .venv/Scripts/python.exe -m pytest -q); done
node --test
bin/factory.exe map && bin/factory.exe map --check
bin/factory.exe doctor --json                     # без FAIL
# лише для змін Workbench:
PY=adapters/publisher/camoufox_browser/.venv/Scripts/python.exe
$PY -X utf8 tests/workbench_smoke.py && $PY -X utf8 tests/workbench_audit.py
# лише для змін desktop/ (Rust stable MSVC + tauri-cli 2):
(cd desktop/src-tauri && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test)
powershell -ExecutionPolicy Bypass -File scripts/build_desktop.ps1   # dist/desktop/Frankenstein.exe і Frankenstein-Setup.exe
```
Після коміту перезбери `bin/factory.exe` з чистого дерева (`go version -m bin/factory.exe`: потрібний `vcs.revision`, `vcs.modified=false`) і онови граф `scripts/update_graph.ps1`. Наприкінці: `git status`, `git branch`, `git worktree list` — лише `main`, без сміття.

### 1.3. Відомі пастки
- **CRLF:** `.gitattributes` фіксує `*.go text eol=lf`. Якщо `gofmt -l` показує файли після чужих правок, нормалізуй робочу копію до LF.
- **CSP `style-src 'self'`:** атрибут `style` у розмітці блокується, стилі задавай класами або через CSSOM (`el.style.x = …`). Рядковий `wait_for_function` у Playwright теж блокується — використовуй locator `expect`.
- **PowerShell 5.1:** перенаправлений stderr нативних програм (npx) стає помилкою. `scripts/update_graph.ps1` запускай через `powershell -File`.
- **Порт 8080** часто зайнятий іншим екземпляром. Для ручної перевірки студій: `tests/workbench_studio_farm.py bin/factory.exe 8091` (окрема засіяна ферма).
- **Зупиняй лише свої процеси** (за PID). Фільтр за командним рядком легко зачіпає сам PowerShell.
- Race-детектор потребує CGO і MinGW-w64 GCC. Перевіряй також `.cache/race-gcc/mingw64/bin`. Код 2 скрипта означає пропуск перевірки.

### 1.4. Інструменти агента
- **`GitNexus`** — перед правками між модулями або API: `impact` / `query` / `detect_changes`. Оновлення індексу `.gitnexus/` — `scripts/update_graph.ps1` (`--index-only`, без втручання в цей файл).
- **`Serena` LSP** — символьні правки Go (`gopls`), Python і JS (`find_symbol`, `replace_symbol_body`) замість переписування великих файлів. Конфіг — `.serena/project.yml`.
- **`Playwright MCP`** — будь-які зміни в `internal/server/web/` перевіряй наживо (системний Edge `--browser msedge --headless`): кліки по нодах, SVG-дроти, 0 помилок консолі.
- **`Repomix`** — експорт підсистеми: `scripts/pack_context.ps1 <шлях>` (вивід у `temp/repomix/`).
- **`.mcp.json`** містить рівно 3 сервери (`gitnexus`, `serena`, `playwright`). Кеші `.gitnexus/`, `.serena/cache/`, `temp/repomix/` ігноруються.

## Hard Architectural Bans (ЗАБОРОНЕНО ДОДАВАТИ)
- ЗАБОРОНЕНО локальну генерацію AI-відео/важких зображень (`Flux`, `SDXL`, `Wan`, `Stable Diffusion`, `ComfyUI`) на Windows + AMD RX 6600 XT 8 GB без CUDA.
- ЗАБОРОНЕНО важкий локальний voice cloning (`XTTS`, `F5-TTS`, `Bark`, `Tortoise`) на CPU — лише `kokoro-onnx`, `edge-tts`, `piper`.
- ЗАБОРОНЕНО зовнішні оркестратори (`n8n`, `Airflow`, `Prefect`, `Temporal`) — єдиний оркестратор це Go-ядро + нодовий канвас.

---

## 2. АДАПТЕРИ, РЕЦЕПТИ ТА ГЕЙТИ

### 2.1. Протокол адаптерів (`internal/runner/`)
- **Маніфест `adapter.json`:** `name`, `stage`, `runtime`, `gpu_required`, `entry_command`, `schema_version`, `min_tool_version`, `timeout_sec`, `idle_timeout_sec`, `supports_batch` (схема — `contracts/adapter_manifest.schema.json`).
- **Job Objects (`proc_windows.go`):** `CreateProcess` з `CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT` -> Job Object `KILL_ON_JOB_CLOSE` -> `ResumeThread`; батьківські копії pipe-хендлів закриваються одразу. Адаптер успадковує лише власні три хендли (`PROC_THREAD_ATTRIBUTE_HANDLE_LIST`), інакше він тримає відкритим вивід програми, запущеної тієї ж миті. `cmd.Process.Kill()` для адаптерів заборонено.
- **Watchdog і буфер:** JSONL-рідер `>= 16 MB`; кілл Job Object при тиші довше `idle_timeout_sec` або перевищенні `timeout_sec` (`TIMEOUT`). Семафори звільняються через `defer`.
- **Шляхи:** адаптер працює з `cwd = AdapterDir`, тому **всі шляхи в запиті абсолютні**: `pipeline.BuildEngine` робить корінь абсолютним, раннер додатково абсолютизує `workdir`.
- **Атомарність:** артефакти пишуться в `*.part` -> `fsync` -> `rename`; `recover_stuck_jobs()` видаляє сироти `*.part`.
- **Батчинг і poison-pill:** `items[]` (`{item_id, payload}`); кожен готовий елемент -> `PipelineEvent(DONE, item_id, artifact_path)`. При збої фіксуються лише елементи з `DONE`, `retry_count++` — лише для незавершених. `AdapterResult.ok=false` — тільки фатальна помилка старту.
- **Потоки і секрети:** `stdin` = `AdapterRequest`, `stdout` = JSONL `PipelineEvent` + фінальний `AdapterResult`, `stderr` -> `logs/factory.log` через Redactor. Секрети ніколи не йдуть в `argv` — лише `stdin`/env. `error_reason` і `step_label` редагуються (`Config.SecretValues()` + regex `scheme://user:pass@host`). Python-адаптери завжди працюють з UTF-8 stdio: раннер задає `PYTHONUTF8=1` і `PYTHONIOENCODING=utf-8`, адаптери викликають `force_utf8_stdio()` (інакше Windows-пайпи йдуть у cp1251).
- **Безпечні імена:** у шляхах `temp/`, `data/cache/`, `outbox/` — лише ASCII ID `^[a-z0-9_-]{1,64}$` і фіксовані імена (`video.mp4`, `subs.ass`, `subs.srt`, `subs.vtt`, `cover.jpg`, `caption.txt`, `meta.json`, `passport.json`).
- **`brand_id` у батчах** підставляє раннер з мапи `item_id -> brand_id`.
- **Кеш:** `data/cache/{source_id}/` (`transcript.json`, `llm/{prompt_id}_{sha256}.json`) перевикористовується лише після валідації схеми (LLM — лише після Sanity Gate); важкі медіа — у `temp/{source_id}/`.
- **Коди помилок:** `AdapterErrorCode` = `INVALID_MEDIA | NEEDS_HUMAN | PROXY_DOWN | EXTRACTOR_OUTDATED | TRANSIENT_ERROR`; `CoreErrorCode` = вони + `TIMEOUT | CONTENT_REJECTED | UNSUPPORTED_SOURCE | VERIFY_IF_PUBLISHED`.

**Білий список Outbox.** У `outbox/{date}/{account_id}/{publication_id}/` дозволені `video.mp4`, `caption.txt`, `meta.json`, `passport.json`, за наявності `cover.jpg`, `subs.srt` і `subs.vtt`. Робочі караоке `subs.ass` залишаються в рендері. Не експортуй локальні шляхи, проксі, ключі чи тимчасові підписані URL джерел. Див. [§2.5](docs/specs/production.md) і [§5.6](docs/specs/delivery.md).
