# CLAUDE.md — єдина інструкція для агентів ферми

Це **єдина інструкція** для всіх агентів (Claude Code, Codex, Antigravity). `AGENTS.md` лише посилається сюди. Інших інструкцій у репозиторії немає. Звіти в `temp/` — архівні знімки аудитів, а не джерело правди: усе відкрите з них перенесено в `TASKS.md`.

Локальна ферма створює вертикальні відео для кількох брендів і керує їх розкладом, публікацією та аналітикою. Версію збірки показує `factory version`.

- **Ядро на Go (`go 1.23+`)** — єдиний `factory.exe`: SQLite (`modernc.org/sqlite`), оркестратор рецептів, черги, Content Sanity Gate, валідатор, диспетчер процесів (Windows Job Objects), локальний Workbench UI.
- **Ізольовані адаптери (`adapters/<stage>/<name>/`)** — не пишемо з нуля те, що вирішили open-source інструменти (`yt-dlp`, `faster-whisper`, FFmpeg/libass, `ExifTool`…). Кожен живе у власному середовищі (`binary` або `uv` + Python 3.11) і говорить із ядром лише через JSON/JSONL-контракт.
- **Local-First.** Оркестрація, черги, SQLite, медіа та рендер працюють локально. Зовнішні виклики залежать від обраних джерел, провайдерів, каналів публікації й інтеграцій. Локальні Piper та Kokoro працюють на CPU, `edge-tts` потребує мережі.
- **Режими продукту.** `topic_autopilot` створює відео за темою з Vision, пам’яттю сюжетів, озвучкою та монтажем за сценами (§2.6). `long_talking_basic` нарізає інтерв’ю й подкасти зі збереженням мови донора. Обидва рецепти використовують спільне ядро.
- **Залізо (Windows 10):** AMD Radeon RX 6600 XT -> `HARDWARE_DEVICE=auto` дає ML на CPU (`faster-whisper` CTranslate2 `cpu/int8`, локальні моделі в `tools/models/`), кодер `h264_amf` з fallback на `libx264`. NVIDIA — опціонально: `cuda` + `h264_nvenc` (`NVENC` не займає `GPU_LOCK`); для Blackwell (`sm_120`) `torch>=2.7` з індексу `cu128`, драйвер `>= 570` (перевіряє `factory doctor`).

---

## 0. ПОЧНИ ТУТ

### 0.1. Порядок читання
1. §0–§1 цього файлу — правила, перевірки, пастки.
2. [`TASKS.md`](TASKS.md) — **єдиний беклог**: що зроблено, що залишилося, за пріоритетом.
3. [`PROJECT_MAP.md`](PROJECT_MAP.md) — пакети, адаптери, міграції, контракти (авто, `factory map`).
4. Спеку нижче (§2–§6) читай лише для підсистеми, яку змінюєш, — таблиця 0.2.

### 0.2. Задача -> де дивитися
| Задача | Код | Спека | Тести |
|---|---|---|---|
| Стани, CAS, ретраї, відновлення | `internal/db/` (`claim.go`, `startup.go`, `stage_lock.go`), `internal/pipeline/bootstrap.go` | §3, §4 | `internal/db`, `internal/pipeline` |
| Протокол адаптерів | `internal/runner/`, `contracts/*.schema.json` | §2.1 | `internal/runner`, pytest адаптера |
| Інгест, тріаж, транскрипт | `adapters/ingestion/{yt_dlp,faster_whisper}`, `internal/triage/`, `internal/pipeline/stages_ingest.go` | §2.2 | pytest адаптера |
| LLM, промпти, Sanity | `internal/llm/`, `config/prompts/`, `internal/sanity/`, `config/{sanity,blacklist}/` | §2.4 | `internal/llm`, `internal/sanity` |
| Теми, Scout, Vision, сценарій | `internal/pipeline/topic_*.go`, `adapters/ingestion/footage_scout/`, `internal/feeds/` | §2.6, §5.7, §5.10 | `internal/pipeline`, pytest |
| Озвучка | `adapters/mutator/tts/`, `internal/pipeline/languages.go`, `tools/models/{piper,kokoro}` | §5.7, §5.10 | pytest `tts` |
| Монтаж | `adapters/renderer/ffmpeg_stable_ts/`, `internal/pipeline/topic_render.go`, `internal/audioassets/` | §2.4, §5.10 | pytest рендера, `TestM2OfflineRender` |
| QC | `internal/qc/`, `internal/validator/`, `internal/pipeline/stage_qc.go` | §2.4, §5.6 | `internal/qc`, `internal/validator` |
| Публікація | `internal/publisher/`, `internal/outbox/`, `internal/meta/`, `adapters/publisher/camoufox_browser/` | §2.5, §5.6 | `internal/publisher`, pytest |
| Android | `internal/devices/`, `adapters/publisher/adb_android/`, `config/android_profiles/`, `docs/NEW_PHONE_RUNBOOK.md` | §5.5 | `internal/devices` |
| Планувальник, автопілот, прогрів | `internal/scheduler/`, `internal/orchestrator/` | §5.2, §5.9 | `internal/scheduler`, `internal/orchestrator` |
| Аналітика, Shield, економіка | `internal/analytics/`, `internal/shield/`, `internal/tracker/`, `internal/db/economics.go`, `scripts/tracker_worker/` | §5.8 | Go + `node --test` |
| GeoROI, реплікація | `internal/allocator/`, `internal/regions/`, `internal/replication/`, `internal/db/geo_*.go` | §5.11, §5.13 | `internal/allocator`, `internal/replication` |
| Обслуговування, Telegram | `internal/diskguard/`, `internal/backup/`, `internal/telegram/`, `internal/digest/` | §5.1 | ці пакети |
| Workbench UI | `internal/server/api_*.go`, `internal/server/web/{js,styles}/` | §5, §5.3, §5.12 | `tests/workbench_*.py`, `node --test` |
| Doctor, конфіг | `internal/doctor/`, `internal/config/`, `.env.example` | — | `internal/doctor`, `internal/config` |
| Нативна оболонка Windows | `desktop/src-tauri/src/`, `desktop/ui/`, `internal/server/api_health.go`, `scripts/build_desktop.ps1` | §5.14, `docs/DESKTOP_BUILD.md` | `cargo test` у `desktop/src-tauri`, `internal/server` |
| Місії, пріоритети, паспорт каналу, бан | `internal/db/{missions,campaigns,passport,proxy_states,ban_recovery,mission_queue,isolation_guard}.go`, `internal/server/api_missions.go`, `web/js/{missions_kit,passport_card,ban_recovery,mission_nodes}.js` | §5.15 | `internal/db`, `internal/publisher`, `internal/server` |
| Схема БД | `migrations/*.sql` (остання названа в `TASKS.md`) | §3 | `internal/db` |

### 0.3. Джерела правди (не дублювати їх у цьому файлі)
| Що | Де |
|---|---|
| Що зроблено й що залишилося | `TASKS.md` |
| Пакети, контракти, адаптери, міграції, рецепти | `PROJECT_MAP.md` (авто-секція, `factory map`) |
| Схема БД | `migrations/*.sql` |
| Змінні середовища та дефолти | `.env.example` (+ `internal/config`) |
| IPC-контракти | `contracts/*.schema.json` |
| Інструкція оператора для телефону | `docs/NEW_PHONE_RUNBOOK.md` (вбудована в Workbench) |
| Відкладені ідеї | `docs/future_phases.md` |
| Ігнор і переноси рядків | `.gitignore`, `.gitattributes` |

## 1. ПРОТОКОЛ АГЕНТА

### 1.1. Правила
1. **Старт сесії:** `git status`, `git log --oneline -5`, прочитай `TASKS.md`. Незакомічені чужі зміни — робота інших агентів: не відкочуй і не переписуй їх, перевір mtime і працюй поруч.
2. **Працюємо тільки на `main`** в основному робочому дереві. Жодних побічних гілок, `git worktree`, одноразових Markdown-звітів чи тимчасових файлів у корені. Результати субагентів інтегруй у `main` у тій самій сесії. Паралельним агентам давай непересічні зони файлів.
3. **Закриття задачі:** гейт 1.2 зелений -> перенеси пункт у «Зроблено» в `TASKS.md` (хеш, а для поточного коміту — його тема) -> коміт на `main` лише на прохання власника. Повідомлення — англійською, `feat:|fix:|chore:` + суть.
4. **YAGNI per Phase (жорстко):** заборонено заглушки, таблиці/колонки, env-змінні, папки адаптерів, рецепти чи інтерфейси для фаз, вищих за активну. Виняток — базова схема `0001_init.sql`.
5. **Розмір файлів:** м'який ліміт ~300 рядків, жорстка стеля 400 («один файл — одна відповідальність»). `internal/db/registry.go` на стелі — нові запити виносити в окремі файли. Для UI стелю перевіряє `TestWebFilesStaySmall`.
6. **Типізація:** JSON Schema + Go-структури для IPC; `Pydantic v2` в адаптерах.
7. **Go-залежності:** stdlib + `modernc.org/sqlite` + `golang.org/x/sys/windows`. Будь-що інше — з обґрунтуванням у `PROJECT_MAP.md`. `go.mod`/`go.sum` без потреби не чіпати. У `cmd/factory/main.go` — `import _ "time/tzdata"`.
8. **Після структурних змін** — `factory map` (авто-секцію вручну не редагувати); `factory map --check` повертає `1`, якщо карта застаріла.
9. **UI:** vanilla JS/HTML/CSS/SVG через `go:embed`, без Node-білда, CDN і зовнішніх іконок. Лише реальні дані з API, без вигаданих показників і сирих статусів БД у підписах.

### 1.2. Гейт перед здачею (Git Bash, з кореня)
```bash
export GOCACHE=$PWD/.cache/go-build GOMODCACHE=$PWD/.cache/gomod GOPATH=$PWD/.cache/gopath GOTOOLCHAIN=local
export UV_OFFLINE=1 PYTHONDONTWRITEBYTECODE=1
gofmt -l cmd internal migrations                  # порожньо
go vet ./... && go test ./... -count=1
go build -o bin/factory.exe ./cmd/factory         # UI-тести запускають саме bin/factory.exe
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
- **Race-детектор** потребує CGO і MinGW-w64 GCC, якого на цій машині немає.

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
- **Job Objects (`proc_windows.go`):** `CreateProcess` з `CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT` -> Job Object `KILL_ON_JOB_CLOSE` -> `ResumeThread`; батьківські копії pipe-хендлів закриваються одразу. `cmd.Process.Kill()` для адаптерів заборонено.
- **Watchdog і буфер:** JSONL-рідер `>= 16 MB`; кілл Job Object при тиші довше `idle_timeout_sec` або перевищенні `timeout_sec` (`TIMEOUT`). Семафори звільняються через `defer`.
- **Шляхи:** адаптер працює з `cwd = AdapterDir`, тому **всі шляхи в запиті абсолютні**: `pipeline.BuildEngine` робить корінь абсолютним, раннер додатково абсолютизує `workdir`.
- **Атомарність:** артефакти пишуться в `*.part` -> `fsync` -> `rename`; `recover_stuck_jobs()` видаляє сироти `*.part`.
- **Батчинг і poison-pill:** `items[]` (`{item_id, payload}`); кожен готовий елемент -> `PipelineEvent(DONE, item_id, artifact_path)`. При збої фіксуються лише елементи з `DONE`, `retry_count++` — лише для незавершених. `AdapterResult.ok=false` — тільки фатальна помилка старту.
- **Потоки і секрети:** `stdin` = `AdapterRequest`, `stdout` = JSONL `PipelineEvent` + фінальний `AdapterResult`, `stderr` -> `logs/factory.log` через Redactor. Секрети ніколи не йдуть в `argv` — лише `stdin`/env. `error_reason` і `step_label` редагуються (`Config.SecretValues()` + regex `scheme://user:pass@host`). Python-адаптери завжди працюють з UTF-8 stdio: раннер задає `PYTHONUTF8=1` і `PYTHONIOENCODING=utf-8`, адаптери викликають `force_utf8_stdio()` (інакше Windows-пайпи йдуть у cp1251).
- **Безпечні імена:** у шляхах `temp/`, `data/cache/`, `outbox/` — лише ASCII ID `^[a-z0-9_-]{1,64}$` і фіксовані імена (`video.mp4`, `subs.ass`, `subs.srt`, `subs.vtt`, `cover.jpg`, `caption.txt`, `meta.json`, `passport.json`).
- **`brand_id` у батчах** підставляє раннер з мапи `item_id -> brand_id`.
- **Кеш:** `data/cache/{source_id}/` (`transcript.json`, `llm/{prompt_id}_{sha256}.json`) перевикористовується лише після валідації схеми (LLM — лише після Sanity Gate); важкі медіа — у `temp/{source_id}/`.
- **Коди помилок:** `AdapterErrorCode` = `INVALID_MEDIA | NEEDS_HUMAN | PROXY_DOWN | EXTRACTOR_OUTDATED | TRANSIENT_ERROR`; `CoreErrorCode` = вони + `TIMEOUT | CONTENT_REJECTED | UNSUPPORTED_SOURCE | VERIFY_IF_PUBLISHED`.

### 2.2. Інгест і Triage (Фаза 2)
- Лише прямий IP хоста (без проксі). Спершу `yt-dlp --dump-json`: відхиляти стріми (`is_live` / `duration == null`), донорів довших за `INGEST_MAX_SOURCE_MINUTES`, без аудіо (`acodec == none`). Якість <= `INGEST_MAX_HEIGHT`.
- **Audio-first (> 180 с):** спершу лише аудіо (`-f ba`) + 3-секундний probe 360p для `cropdetect`; відео кліпу — `cut_section` (`--download-sections` + `--force-keyframes-at-cuts`) із запасом `pad_ms`. Тріаж audio-first бере наявність звуку з `audio_path`, а ширину/висоту/тривалість — з `--dump-json`; probe лише для `cropdetect` на його власних ~3 с. Відхилений донор зберігає метадані й зрозумілу причину.
- **Triage (`internal/triage/`):** орієнтація + `cropdetect` (pillarbox у `16:9`), тривалість, щільність мовлення (`>= 30` слів/кліп, фільтр галюцинацій Whisper), мова. Паспорт (включно з мовою й слів/хв після транскрипції) зберігається в `sources.triage_json`. Непідтримуваний тип -> `FAILED (UNSUPPORTED_SOURCE)`.
- **Re-fanout:** повторний URL — не помилка; для нових `ACTIVE` брендів добираються пари `(clip, brand)` у межах `max_brands_per_clip`, з кешу транскрипту. Помилки re-fanout логуються в `RunSummary.Warnings`, не ковтаються.

### 2.3. Рецепти (`config/recipes/<recipe_id>.json`)
Ядро не хардкодить пайплайн — рецепт обирається за `source_type`. Активні два: `long_talking_basic` (горизонтальне, з мовленням, `> 2 хв`; `max_brands_per_clip=1`; кліпи `20..60 с`) і `topic_autopilot` (`source_type=topic`, §2.6). Інші рецепти — `docs/future_phases.md`.

### 2.4. LLM, Sanity Gate, рендер і валідація
- **LLM-клієнт (`internal/llm/`)** працює через OpenAI-сумісний `/chat/completions`. У режимі `hybrid` запит `caption` спершу йде в LM Studio (температура 0.5), `extract_clips` і `topic_storyboard` — до хмарної моделі (0.3). Текстові запити підтримують взаємний fallback. Для Vision потрібна хмарна мультимодальна модель (§2.6). Лише локальні виклики беруть `GPU_LOCK`.
- Відповіді очищаються від `<think>…</think>` і Markdown-огорож. Для LM Studio використовуються `reasoning_effort: "none"` і `presence_penalty: 0`. Непідтримувані поля прибираються після HTTP 400. Інші провайдери використовують `response_format=json_object` з повтором без поля при його відхиленні. Обмеження 429 і `Retry-After` ведуться окремо для кожної адреси. Після зауважень Sanity Gate допускається до двох самокорекцій.
- **Промпти (`config/prompts/*.md`):** суворий `{{placeholder}}` (невідомий/незаповнений = помилка, без `text/template`); `prompt_id` + `sha256` входять у ключ кешу.
- **Мова:** бренди отримують варіанти лише з донорів **своєї мови** (кліп зберігає мову й субтитри донора); інші бренди пропускаються з попередженням.
- **Content Sanity Gate (`internal/sanity/`):** відповідність мови (`config/sanity/stopwords_{lang}.txt` + абетка), шаблонні відмови LLM (`refusals_{lang}.txt`), евфемізми `config/blacklist/{lang}.json`; провал -> `FAILED (CONTENT_REJECTED)`.
- **Межі кліпів:** LLM просить `[recipe.min, min(recipe.max, validator.max)]`, приймається `[validator.min=15 с, validator.max=60 с]`.
- **Інваріант таймлайну (audio-first):** ядро шле `pad_ms` у `cut_section` і `input_offset_ms = max(0, start - pad)` у рендерер; рендерер шукає `start - input_offset`, ріже рівно `end - start` і зсуває субтитри на `start_ms` -> t=0 виходу = початок кліпу, субтитри в такт із мовою.
- **Рендер (`adapters/renderer/ffmpeg_stable_ts`):** `9:16` blur-fill / center crop, пословні караоке `.ass` з **UI Safe Zones** (`top >= 15%`, `bottom >= 25%`, `right >= 15%`), шрифти з `data/assets/fonts/` через `fontsdir` (FFmpeg з `cwd` = корінь проєкту, відносні прямі слеші), `loudnorm=I=-14:TP=-1.0:LRA=11`, примусово `-fps_mode cfr -r 30 -pix_fmt yuv420p`, HDR (`bt2020`/HLG/PQ) відхиляється, `cover.jpg`. Кодер: `FFMPEG_ENCODER=auto` -> кодер з `doctor` (`h264_amf` / `h264_nvenc`) -> fallback `libx264`.
- **Automated QC (`internal/qc/`, вимірювання — `internal/validator/`):** файл `> 500 KB`, `1080x1920`, відео без тривалих чорних ділянок, аудіо, що не тихе й збігається за довжиною з відео, непорожні субтитри, тривалість за пресетом (донорські кліпи `15..60 с`). Провал -> `REVIEW_BUFFER` із `qc_status=FAILED` і причинами в `qc_report`. Збій самого `ffmpeg` -> ретрай. `duration_sec` варіанта = виміряна тривалість готового файлу. Правила схвалення — §5.4.

### 2.5. Публікація (`manual_outbox` і `camoufox`)
- Ядро експортує `outbox/{date}/{account_id}/{publication_id}/` (`video.mp4`, `cover.jpg`, `caption.txt`, `meta.json`, `passport.json`, та опційні `subs.srt`/`subs.vtt` — білий список полів, без проксі) -> `EXPORTED`; ручне завантаження -> `factory publish confirm` / Workbench -> `PUBLISHED`.
- **Ізоляція експорту:** битий пакет або помилка слота не зупиняє прогін: пакет -> `FAILED (INVALID_MEDIA)`, решта експортується (`outbox.ExportDue`, спільний для `run`, `outbox`, UI).
- **Drip-Feed:** вікно `posting_window_start..end` у `target_timezone`, ліміт `max_posts_per_day`, Jitter `JITTER_MIN..MAX`, пауза між платформами; **зсув днів рахується за порядком варіанта в межах свого `source_id`** (макс. 2 бренди донора на добу), а не по всіх READY-варіантах. Ролики тем зсуву не мають, їх обмежує денний ліміт акаунта. Вже заплановані варіанти не перераховуються.
- Блок 3B додає `publish_mode` у `0003_publisher.sql`. Дефолти для наявних і нових акаунтів — `manual_outbox`, `private`. Для YouTube / TikTok оберіть Camoufox у налаштуваннях каналу (нода на схемі). Ім’я ключа `PROXY_…` опційне. URL надходить через JSON stdin, профілі `data/profiles/<account_id>` та скріншоти `logs/publisher/` залишаються локальними.
- У `adapters/publisher/camoufox_browser/` виконайте один раз `uv sync --locked --python 3.11` та `uv run --locked python -m camoufox fetch`. Перевірте `factory doctor`. Команда `factory account login <account_id>` відкриє Studio. Увійдіть у потрібний канал вручну, пройдіть 2FA та перевірте вибраний акаунт.
- Run / Export створює SCHEDULED. `factory publish --due --dry-run` показує кількість, `factory publish --due [--account ID] [--visibility private]` і Telegram `/publish` запускають чергу одноразово під `factory.lock`. EXPORTED можна відправити тільки явно з таблиці Outbox. Вікно у часовому поясі бренду, денний ліміт включає чернетки.
- Перед фінальним кліком Go повторно перевіряє допуск і фіксує commit point. Успіх — PUBLISHED з URL або DRAFT_UPLOADED для TikTok. ACTION_REQUIRED зупиняє автоматичні повтори. Спершу перевірте результат у Studio, потім відновіть сесію через Login. Нова сесія не перевідправляє проблемний ролик.
- Спосіб «Meta API» (`official_api`) доступний для Instagram і Threads, публікує лише публічно й потребує `META_*` та `META_MEDIA_BASE_URL` у `.env`. Маршрут зберігається в `execution_mode`, окремої сесії немає.
- Після очищення `temp/` галерея і студія показують відео та обкладинку з пакета `outbox/` (`internal/server/media_fallback.go`).
- Інші драйвери, CTA-стратегія й аналітика — `docs/future_phases.md`.

### 2.6. Topic-First Autopilot (Фаза 2.7)
- **Один конвеєр:** тема має синтетичне джерело `src_<topic_id>` (`origin_platform=topic`, `CLIPPED`, ніколи не re-fanout); кожен ролик = кліп-слот + варіант `topic_autopilot` у статусі `MUTATED` зі сторібордом у `script_json`. Далі звичайний прохід: TTS + `multi_scene` (`RENDERING -> RENDERED`) -> QC -> Approve (вручну або `qc_pass`) -> Outbox -> Publish (CAS, retry, recovery, Drip-Feed — без змін).
- **Футаж і права:** `footage_scout` качає лише відеопотік (`bv*`, <= 1080p), ріже плани 2–5 с з `-an`, відкидає інтро/аутро (12 с), сирі завантаження видаляє; файли — лише ASCII у `data/assets/topics/{topic_id}/`. Оригінальний звук ніколи не потрапляє у вихід: `multi_scene` мапить тільки озвучку (+ опційну музику).
- **Vision:** контактні сітки (по 16 пронумерованих кадрів) -> Gemini (`TaskVision`: лише хмара, без `GPU_LOCK`, без текстового fallback). Ручний вердикт у галереї («Поганий»/«Добрий», `manual=1`) Vision ніколи не перезаписує; сценарії беруть лише `is_clean=1`.
- **Сценарій:** `topic_storyboard` (strict -> хмара): новий кут (пам'ять `topic_angles`), унікальні шоти, бюджет слів і сцен за пресетом тривалості (`internal/monetize`, §5.4), Content Sanity Gate; озвучка edge-tts з `WordBoundary`; сцени ріжуться на межах слів, довгі сцени добираються запасними чистими шотами. Озвучка поза межами пресету один раз повторюється зі зміною темпу до ±15 %, інакше ролик відхиляється.
- **Фонові задачі UI** (Run, Dry-Run, Scout, Generate) взаємовиключні й ідуть під `data/factory.lock` (`pipeline.withLockedEngine`).

---

## 3. ДАНІ ТА МАШИНИ СТАНІВ (`data/factory.db`)

### 3.1. Правила SQLite
- SQLite — єдине джерело правди для станів і розкладу (`scheduled_at`); жодних окремих планувальників.
- **Writer:** `SetMaxOpenConns(1)`; сирий `db.BeginTx` заборонено — усі записи через `WithWriteTx` з явним `BEGIN IMMEDIATE`. **Reader:** `MaxOpenConns=4`, `PRAGMA query_only=1`, короткі тайм-аути, обов'язкове закриття `sql.Rows`; періодичний `wal_checkpoint(PASSIVE)`.
- DSN: `journal_mode(WAL)`, `foreign_keys(1)`, `busy_timeout(10000)`.
- Час — лише UTC `2006-01-02T15:04:05.000Z` (рядкове порівняння в SQL).
- **CAS-захват:** `UPDATE ... SET status=?, worker_boot_id=?, locked_at=? WHERE id=? AND status=? RETURNING ...`; відкрита транзакція під час роботи адаптера заборонена.
- Зміни схеми — лише версіоновані міграції (`schema_migrations`). Таблиці наступних фаз додаються міграціями своєї фази.
- Ключові інваріанти схеми: `UNIQUE(origin_platform, external_id)`, `UNIQUE(source_id, start_ms, end_ms)` (цілі мс), `UNIQUE(clip_id, brand_id)`, частковий унікальний `(variant_id, platform) WHERE status != 'SUPERSEDED'`, частковий унікальний `(brand_id, platform) WHERE account_status != 'BANNED'`, `UNIQUE(platform, handle)`; паролі/URL проксі в БД не зберігаються (`secret_ref`).

### 3.2. Машини станів
- `sources`: `PENDING -> DOWNLOADING -> TRIAGED -> TRANSCRIBING -> CLIPPED | FAILED | QUARANTINE`
- `source_clips`: `PENDING -> CUTTING -> READY | FAILED | QUARANTINE`
- `variants`: `PENDING -> MUTATING -> MUTATED -> RENDERING -> RENDERED -> VALIDATING -> REVIEW_BUFFER | READY | FAILED | QUARANTINE` (Sanity Gate — у кінці `MUTATING`)
- `publications`: `SCHEDULED -> PUBLISHING -> PUBLISHED | DRAFT_UPLOADED | ACTION_REQUIRED | FAILED | NEEDS_HUMAN | QUARANTINE | SUPERSEDED`; для `manual_outbox`: `SCHEDULED -> EXPORTED -> PUBLISHED | SUPERSEDED` (або `SCHEDULED -> FAILED` при битому пакеті)
- З `ACTION_REQUIRED` оператор може перевести слот у `PUBLISHED`, `SCHEDULED` або кінцевий `CANCELLED`.
- З `BANNED` канал виходить лише формою «Змінити / Після бану» (`RecoverChannel`, §5.15): `ACTIVE` або `WARMING_UP` з дня 1.
- `platform_accounts`: `NEW -> WARMING_UP -> ACTIVE -> COOLDOWN -> NEEDS_HUMAN | BANNED` (`manual_outbox` створюється одразу `ACTIVE`)

**Переходи:** ідемпотентність — CAS + унікальні ключі. `TRANSIENT_ERROR`/`TIMEOUT` з `retry_count < 3` (і `commit_point_reached == 0`) -> попередній спокійний чекпоінт (`PENDING`, `TRIAGED`, `MUTATED`, `RENDERED`) з `next_retry_at` (backoff); `>= 3` -> `QUARANTINE`. `FAILED` — термінальні відмови; `NEEDS_HUMAN` ніколи не ретраїться автоматично. `commit_point_reached = 1` (перед кліком Publish) -> будь-який збій = `NEEDS_HUMAN (VERIFY_IF_PUBLISHED)`, без сліпого перезаливу. Ручний `factory retry` / кнопка Retry повертає `FAILED|QUARANTINE|NEEDS_HUMAN` у чекпоінт.

---

## 4. КОНКУРЕНТНІСТЬ І WINDOWS-СТІЙКІСТЬ
- **5 семафорів:** `GPU_LOCK=1` (ML-адаптери з `gpu_required` і **локальна** LLM), `CPU_RENDER_POOL=2` (FFmpeg) — ексклюзивні, ніколи не тримаються разом з іншими локами; `BROWSER_POOL=2`, `ADB_DEVICE_LOCKS[serial]`, `PROXY_LOCKS[id]` — вкладено лише в порядку `BROWSER_POOL -> ADB_DEVICE_LOCKS -> PROXY_LOCKS` через `AcquireOrdered` з тайм-аутом і звільненням у зворотному порядку. Тайм-аут очікування слота не збільшує `retry_count`.
- **Single-instance (`data/factory.lock`, `LockFileEx`):** кожен прохід конвеєра (`factory run` і кнопки Run/Dry-Run у Workbench — спільний `pipeline.RunPass`) бере лок на час проходу -> CLI і UI ніколи не обробляють задачі одночасно. Короткі команди (`brand`, `account` крім login, `source`, `status`, `retry`, `outbox`, `publish confirm`, `doctor`, `map`) лок не беруть.
- **`recover_stuck_jobs()`** на старті проходу, а також одразу після запуску `factory ui` / `factory daemon` (§5.4): `worker_boot_id != current` або `locked_at` старше 30 хв для `-ING` станів -> спокійний чекпоінт, чистка `*.part`; `QUARANTINE`/`NEEDS_HUMAN` не чіпає; `PUBLISHING` з `commit_point_reached = 1` -> `NEEDS_HUMAN (VERIFY_IF_PUBLISHED)`.
- **Логи:** `slog` -> `logs/factory.log` (ротація 10 MB / 7 днів, редагування секретів); `pipeline_events` — TTL 14 днів, тротлінг прогресу (>= 5% або зміна статусу).

---

## 5. VISUAL WORKBENCH UI (Фаза 2.5, `internal/server/`)
- `factory ui` / `start_factory.bat`: вбудований (`go:embed`) HTML/CSS/vanilla JS без Node-білда; слухає **лише loopback** (`HTTP_ADDR`, дефолт `127.0.0.1:8080`) — авторизації немає.
- Захист: перевірка `Host` на loopback (anti DNS-rebinding), мутуючі запити вимагають заголовок `X-Factory-UI: 1` і same-origin `Origin` (anti-CSRF), CSP `default-src 'self'`, явні MIME-типи статики (реєстр Windows може віддавати `.js` як `text/plain`), дані з БД вставляються лише через `textContent`.
- Медіа (`video.mp4`, `cover.jpg`, `subs.ass`) роздаються **лише за ID сутності** з БД і лише в межах `temp/`, `outbox/`, `data/` (після `EvalSymlinks`), з підтримкою Range.
- Чотири режими: **Схема ферми** (головний екран, живий граф нод), **Відео (9:16)** (галерея й календар), **Аналітика** (графіки, P&L, Shield, відповіді), **Система** (Doctor, диск, бекапи, Telegram, журнал). Бренди, канали, теми, стрічки, донори й телефони — це ноди або панелі Live-Інспектора, окремих вкладок для них немає (§ 5.3).
- UI не має власної бізнес-логіки: лише виклики тих самих функцій `internal/db`, `internal/pipeline`, `internal/outbox`, `internal/doctor`, що й CLI.

---

### 5.1. Обслуговування (Фаза 3, Блок 3A)

- Workbench запускає обслуговування при старті та перевіряє розклад щогодини. Очищення виконується при старті й раз на добу, а також перед обробкою за нестачі місця. Нижче `DISK_MIN_FREE_GB` (15 GiB) після очищення важкі задачі блокуються. Для попереднього перегляду використовуй `factory cleanup --dry-run`.
- Disk Guard утримує `factory.lock`. Неактивні файли `temp/` мають TTL 7 діб, залишки `.part` у `temp/` та `data/cache/` — 24 години. Захищено джерела з незавершеними задачами та активними публікаціями. Пакети Outbox видаляються тільки після `PUBLISHED`, відлік від `published_at` за `OUTBOX_RETENTION_DAYS` (7). Каталоги з додатковими файлами пропускаються. База, бекапи й `data/assets/topics/` не входять до очищення.
- `factory backup` і добовий розклад використовують `data/backup.lock` та `VACUUM INTO` на writer поза транзакцією. Після синхронізації й `quick_check` файл `.part` отримує ім’я `backups/factory_YYYYMMDD_HHMMSS.db` (UTC). Зберігається `BACKUP_KEEP_COUNT` копій (14). Копія охоплює лише SQLite. Відео й конфігурація зберігаються окремо.
- Заповни `TELEGRAM_BOT_TOKEN` та `TELEGRAM_CHAT_ID` і перезапусти `factory ui`. Порожнє поле вимикає бота. Використовуй приватний чат. Дозвіл надається всьому чату, включно з учасниками групи. Помилки HTTP не містять URL або відповіді Telegram. `doctor` перевіряє `getMe` та формат ID, без тестового повідомлення.
- `/status` показує локальний стан, `/topics` — ідентифікатори й чисті плани, `/generate <slug або ID> [1–5]` працює через той самий запуск, що й нода теми. `/approve <variant_id>` переводить REVIEW_BUFFER у READY. Reject переводить REVIEW_BUFFER або READY без чинних публікацій у QUARANTINE зі збереженням файлів. `/backup` та `/cleanup` виконують відповідні операції. Повторні алерти одного типу або варіанта обмежені 10 хв у межах процесу.

### 5.2. Автономний цикл і аналітика (Фаза 4)

- `factory daemon` працює до Ctrl+C без HTTP. `factory ui` запускає той самий цикл. Один власник `data/scheduler.lock` обслуговує Telegram, бекапи й таймери. Окремий `data/factory.lock` серіалізує роботи з Disk Guard. Щоденні бекапи та прибирання залишаються активними незалежно від автопілота.
- `AUTOPILOT_ENABLED` задає початкове значення (типово `false`). За `AUTOPILOT_PERSIST=true` збережений у `runtime_state` стан перемикача має пріоритет після перезапуску. За `false` стартове значення знову береться з конфігурації. `/autopilot on` дозволяє автоматичну публікацію за розкладом, `/autopilot off` скасовує поточний цикл без відкликання вже відправлених запитів. Інтервал `AUTOPILOT_TICK_SEC` відлічується після завершення проходу.
- Для теми виконайте `factory topic auto --posts 2 --shots 8 <topic_id> on`. Вимкнення — `factory topic auto <topic_id> off`. Квота враховує всі створені за місцеву добу варіанти теми. Слоти рівномірні по добі бренду, одна спроба на слот. Якщо планів недостатньо, спочатку Scout. Генерація ізольована, зберігає правила схвалення бренду. Публікація окремо перевіряє вікно й ліміт акаунта.
- `factory channel add --brand <brand_id> --url https://www.youtube.com/@example --interval 60`, `factory channel list`. Підтримано також TikTok @handle. Повторне додавання оновлює інтервал у хвилинах. Вибірка до 10 останніх записів каналу з відомою датою за 14 днів. Дата YouTube може бути наближеною. Знайдені донори потрапляють у спільну чергу sources з дедуплікацією, їх обробляє звичайний Run.
- `factory metrics collect` збирає показники публічних відео. `factory metrics clicks <publication_id> <total>` записує накопичену кількість кліків для ручного обліку. `/stats` показує останні зрізи та стан захисту. Правила когорт і відбору сюжетів описані в §5.8.
- Для перевірки захисту використовуй `factory shield status [account_id]`, для скидання — `factory shield reset <account_id>` або `/reset <account_id>`. Після скидання попередня серія не враховується. Пауза оператора зберігається.
- `factory reply "текст коментаря"` друкує чернетку через локальний LM Studio та GPU_LOCK без хмарного fallback і без надсилання.
- За потреби задайте META_ACCESS_TOKEN і відповідний IG_USER_ID або THREADS_USER_ID для токена вибраної платформи. Doctor перевіряє конфігурацію локально. `factory meta create instagram` або `factory meta create threads` читає зі stdin JSON з полями `video_url` (доступний із мережі HTTPS) і `caption`. `factory meta status <platform> <container_id>` перевіряє обробку. Лише явний `factory meta publish <platform> <container_id>` відправляє готовий контейнер. Автопілот не викликає Meta.

### 5.3. Workbench UI: схема ферми

- `factory ui` обслуговує модулі з `internal/server/web/` через `go:embed`. Інтерфейс, SVG та стилі працюють локально без Node і CDN. Мережеві операції з платформами й налаштованими хмарними провайдерами потребують зв’язку. Для локального озвучення використовуйте `TTS_PROVIDER=local` і встановлену модель Piper.
- Головний екран — полотно в стилі n8n: джерела -> `scout` / `import` -> `script` -> `voice` -> `render` -> `qc` -> канали, телефони й ручний Outbox -> `analytics` із пунктирною петлею у `script`. Граф будує `canvas_graph.js` лише з відповідей API, порожню колонку заміщує нода-запрошення. Автоматична розкладка сама обирає кількість підколонок, `localStorage` зберігає тільки ноди, пересунуті вручну.
- **Вигляд.** Темна тема за замовчуванням, явний вибір світлої зберігається. На ноді залишай назву, іконку етапу, статус і короткий показник. Тема показує до трьох доступних кадрів. Нижня панель бере поточний ролик з `active_video` або `active_by_brand`. Повторне сповіщення збільшує лічильник одного тоста.
- **Геометрія.** `canvas_layout.js` розставляє ноди на сітці 8 px, `canvas_wires.js` з’єднує центри портів. Автомасштаб враховує щільність і залишає місце для HUD. Картка, кинута на іншу, стає на найближче вільне місце. Кольори та відступи бери з `tokens.css`.
- **Живий стан** (`canvas_activity.js`): події адаптерів із SSE дають етап і прогрес. LLM і публікація подій не шлють, їхню активність видно зі станів рядків (`MUTATING`, `PUBLISHING`, `BUSY`). Усе, що зупинилось, збирає `canvas_issues.js`: той самий список фарбує ноди та дроти, живить чип із кількістю питань у кутку полотна і шапку інспектора.
- **Live-Інспектор** (`inspector*.js`, 420px): поточний процес, дії, вміст і журнал лише цієї ноди. Фонове оновлення не чіпає поля, які редагують, і відео, що грає. Нову ноду додає меню «Додати», її панель відкривається одразу після збереження. Панель виїжджає поверх полотна, клік нічого не зсуває. Скільки нод вона закрила, показує чип «N під панеллю»: натискання вміщує ферму поруч із панеллю, закриття повертає попередній вигляд. Закрита панель порожня та `inert`.
- Автопілот і ручний тік — у верхній панелі. Тік доступний лише для ввімкненого циклу між проходами. Якщо таймером володіє окремий daemon, керування в UI недоступне. Ручна перевірка каналів-донорів охоплює до п’яти активних каналів за раз незалежно від інтервалу.
- «Чернетка» в інспекторі теми створює один варіант `MUTATED` з `storyboard_hold=1`. Звичайний Run пропускає чернетку. Збереження перевіряє версію, текст і чисті шоти цієї теми. Перерендер бере `factory.lock`, знімає паузу і виконує TTS, `multi_scene` та валідацію лише для вибраного варіанта. Експорт окремий. Редактор доступний для тематичних MUTATED, REVIEW_BUFFER і READY до планування.
- Analytics показує останній вимір кожної публікації, накопичені перегляди за 14 днів UTC та ті ж ракурси, що й Gemini. Середнє враховує лише відео з вимірами. Кліки вводяться як загальна кількість. Скидання Shield відновлює можливість публікації за розкладом. Чернетки LM Studio залишаються локальними.
- Відео → «Календар» відображає сім календарних днів у часовому поясі браузера. Інтервал Drip-Feed вимірюється між слотами одного джерела. Для запланованих слотів видно типову видимість акаунта, після спроби через Studio зберігається вибране значення. Старі публікації без даних про видимість позначені як невідомі. Скріншот помилки стосується останньої проблеми акаунта.
- Записи через API вимагають loopback, перевірок Host і Origin та заголовка `X-Factory-UI: 1`. JSON і SSE проходять фільтрацію секретів. Статика підпорядковується CSP. Для перевірки вкладок після збірки запустіть `.\adapters\publisher\camoufox_browser\.venv\Scripts\python.exe -X utf8 tests/workbench_smoke.py` з кореня проєкту. Потрібні Edge, середовища адаптерів, шрифти, FFmpeg і Piper. Тест запускає окрему БД та локальний рендер. `tests/workbench_audit.py` (той самий інтерпретатор) наповнює тимчасову ферму всіма видами нод і проблем, проходить усі панелі й вкладки при 1440×900 та 1280×800 у двох темах: перекриття карток, кінці дротів після zoom, pan, drag і reset, horizontal overflow, висота контролів, довжина підписів, консоль і HTTP. Знімки зберігає в `temp/ui_audit/`.
- Ліміт публікацій, вікно й місце заклику наявного акаунта змінює `PUT /api/accounts/{id}/limits` (`internal/db/account_limits.go`). Уже заплановані слоти зберігають свій час. Модулі живуть у `web/js/` і `web/styles/`, стелю 400 рядків на файл перевіряє `TestWebFilesStaySmall`.

### 5.4. Пасивний режим і монетизація (Фаза 6, Блок 6A)

- **Правила бренду й теми** (`internal/db/monetization.go`, Workbench -> інспектор бренду або теми). Порожнє значення теми означає «як у бренду». Зміни діють для нових роликів.
  - `target_duration_preset`: `short_40s` — 95–125 слів, 6–9 сцен, файл `20..58 с`; `rewards_70s` — 175–215 слів, 12–16 сцен, озвучка від 62 с, файл від 61 с. Пресет діє лише для роликів тем.
  - `cta_rotation_mode`: `ratio_80_20` — чотири ролики без CTA, п'ятий із CTA; `always`; `off`. Слот `brands.cta_slot` витрачається в тій самій транзакції, що зберігає сценарій, тому збій LLM його не займає. Бренд без CTA-тексту й `offer_url` завжди створює `Organic` і слотів не витрачає.
  - `auto_approve_policy`: `qc_pass` — ролик після QC одразу `READY` і потрапляє в розклад; `manual` — чекає в `REVIEW_BUFFER`. `factory brand add --auto-approve` відповідає `qc_pass`.
- **Посилання:** `resolved_offer_url` = `offer_url` + `utm_source=<platform>&utm_campaign=<topic_slug>&utm_content=<variant_id>`, інші параметри URL зберігаються. `cta_applied`, `qc_status`, `qc_report` зберігаються у варіанті.
- **Відновлення після вимкнення ПК** (`db.RecoverStartup`): під `factory.lock` перервані задачі повертаються в попередній чекпоінт без зміни `retry_count`, теми зі `SCOUTING` — у `READY` або `NEW`. Публікація, перервана у браузері, не повторюється автоматично, а чекає ручної перевірки в Studio. Якщо лок зайнятий, відновлення виконає наступний прохід.
- **Автопоповнення футажу:** коли чистих невикористаних планів менше за потрібне, автопілот виконує до трьох пошуків із новими модифікаторами. `topic_footage` зберігає всі вже завантажені відео теми, повторно вони не скачуються. Якщо нового немає, використовуються найдавніше показані плани. `data/assets/topics/` автоматично не очищається.
- **Telegram:** `TELEGRAM_QUIET_MODE=true` залишає миттєві сповіщення лише для ACTION_REQUIRED, Shield, Disk Guard і провалу QC та надсилає один звіт на добу о `TELEGRAM_DIGEST_HOUR` (місцевий час ПК). Пропущений через вимкнений ПК звіт надходить після запуску того ж дня. `/digest` працює завжди.
- **Автозапуск Windows:** `powershell -ExecutionPolicy Bypass -File scripts\install_autostart.ps1 -Mode AtLogOn|HeadlessS4U|Service` (`-WhatIf` — перегляд без змін; без паролів у скриптах). `AtLogOn` (типово) реєструє завдання `Farm Workbench` з інтерактивним входом (`PT30S`, `scripts/autostart_loop.ps1`, `/api/health`, перезапуск 5–300 с, `logs/autostart.log`; потрібен для Camoufox/AMD AMF). `HeadlessS4U` запускає `factory.exe daemon` через `-AtStartup` із `S4U` без інтерактивної сесії (headless-only, без браузера/AMF). `Service` (потрібні права адміністратора) реєструє службу `FarmWorkbench` через `sc.exe` для headless-демона (без браузера/AMF). Не вмикайте кілька автозапусків разом з Frankenstein (`doctor` попередить). Видалення — `scripts\uninstall_autostart.ps1` (`-Mode All|AtLogOn|HeadlessS4U|Service`, `-Stop` зупиняє процес). Запускає скрипти лише власник ПК.
- Для автоматичної роботи потрібні увімкнені автопілоти ферми й теми, `qc_pass` і налаштований канал з чинною сесією. У режимі `manual_outbox` завантаження на платформу виконує оператор.

### 5.5. Фізична Android-ферма (Фаза 6, Блок 6B)

- **БД та прив'язка:** міграція `migrations/0007_android_farm.sql` додає таблиці `android_devices` і `account_device_bindings` (не змінюючи `internal/db/registry.go`). Ефективний `publish_mode = "adb_android"` поєднує акаунти TikTok (`com.zhiliaoapp.musically`), YouTube (`com.google.android.youtube`) та Instagram (`com.instagram.android`) із `device_id` та `app_package`.
- **Адаптер `adapters/publisher/adb_android/`:** ізольований `uv`-адаптер (`main.py`, `adb_client.py`, `ui_tree.py`, `screen.py`, `flow_runner.py`), дії `scan`, `health`, `dump_ui`, `publish` та редаговані JSON-профілі кроків `config/android_profiles/{tiktok,youtube,instagram}_default.json`.
- **Захист заліза та Circuit Breaker:** до копіювання відео перевіряються заряд (`ANDROID_MIN_BATTERY_PCT=15`) та температура (`ANDROID_MAX_TEMP_C=43`) — при порушенні публікація безпечно відкладається без ретраїв із алертом Telegram. Тимчасовий `.mp4` у `/sdcard/Movies/Farm/` (+ `MEDIA_SCANNER_SCAN_FILE`) видаляється у `finally`. Телефон із `proxy_env_key` перед кожною публікацією отримує свій Wi-Fi проксі, і адаптер перечитує налаштування. Без підтвердженої адреси відео не копіюється. Перегрів, розряд, відсутній зв’язок, непідтверджений проксі або зайнятий телефон повертають слот у розклад із `next_retry_at`, а не в ручну звірку. Аудиторія перечитується з екрана після вибору (`confirm_selectors` у профілі): без однозначного підтвердження — `ACTION_REQUIRED`, кнопка Publish не натискається. При капчі або формі входу не зберігаємо зображення чи XML. Для звичайних помилок пошуку кнопок доступна діагностика в `logs/devices/`.
- **Оркестрація, `scrcpy` та UI:** ексклюзивність на `serial` забезпечують `ADB_DEVICE_LOCKS[serial]` і CAS-статус `BUSY`; роутер `internal/publisher` розводить `manual_outbox`, `camoufox` і `adb_android`. CLI: `factory devices scan|list|dump|screen`; Workbench: нода телефону на схемі з Live-Інспектором, прив'язка пристрою в налаштуваннях каналу, Telegram `/devices`. Якщо `adb` або `scrcpy` відсутні, `factory doctor` віддає `SKIP`, а UI показує підказку без збою.

### 5.6. W1 · Доставка та контроль якості

- `factory ui` і `factory daemon` беруть `data/scheduler.lock` до міграції. Повторний запуск того ж UI відкриває наявний екземпляр. Збірка й міграція друкуються на старті. Якщо лок тримає інша збірка, повідомлення називає її версію та адресу, зупиніть її через Ctrl+C. Ті самі дані є у Система -> «Діагностика» та в `/api/info`.
- `0008_delivery_qc.sql` переносить публікації й історію метрик в одній транзакції. Перед першим запуском збережіть резервну копію. Історичні записи без видимості залишаються невідомими. У прогрес, статистику і графіки входять лише `PUBLISHED` із `public`. Для ручного експорту вкажіть `factory publish confirm ID --url URL --visibility public` лише після перевірки. Добовий ліміт охоплює також приватні ролики і чернетки.
- Camoufox очікує англомовну Studio і точний `@handle` або YouTube channel ID `UC…`. При розбіжності чи непідтвердженому профілі файл не передається. У відповіді адаптера `data.error_code` розрізняє помилки сесії, CAPTCHA, мови, селекторів, акаунта й проксі. Дефект конфігурації проксі блокує відповідний акаунт.
- Перевірте результат на платформі й натисніть «Вирішити» в панелі каналу. «Вказати посилання» фіксує URL і фактичну видимість. Якщо поста й чернетки немає, «Повторити» повертає слот у розклад. «Скасувати слот» остаточно виключає повтор для цієї пари варіанта й платформи. Дії не видаляють матеріал на платформі й не поновлюють сесію. Для Camoufox виконайте Login окремо.
- ADB-публікація вимкнена за замовчуванням. Після калібрування можна явно задати `ALLOW_EXPERIMENTAL_ADB=true`. Scan і dump доступні окремо. Критичні кроки потребують однозначного XML-елемента, а відправлення чекає підтвердження Go до 10 с. Без URL потрібна ручна звірка. Після перевірки поверніть пристрій у ONLINE і поновіть прив'язку.
- QC відхиляє сумарну чорноту від 0,45 с на старті (інтервали від 0,25 с, початок до 2 с), зависання від 1 с, відсутню тривалість потоку, розбіжність початку понад 120 мс чи довжин або кінців понад 250 мс. Перевіряється повне декодування й кінець відносно плану та субтитрів з допуском 120 мс. Прямий виклик обмежено трьома хвилинами. Для `FAILED` потрібні явне підтвердження в UI або `factory approve ID --force`. Telegram не обходить QC.
- `variants.render_manifest` зберігає ідентифікатори шотів, інтервали в мс та межі кадрів [початок, кінець), повтори, кодер, голос, двигун і модель сценарію. Для старих сценаріїв або старого кешу невідома модель залишається порожньою. Редагування повторює перевірку CTA та скидає попередній QC і маніфест.

### 5.7. W2 · Джерела, монтаж і локалізація

- `0009_editorial.sql` зберігає належність джерел. Нові імпорти з Source Channels обробляються в автопілоті тільки для активних підписок. Ручна черга не запускається автоматично. Для старих записів без відомостей про підписку прив'язку дає повторне опитування.
- Vision перевіряє три сітки з однаковими номерами. Пропущені номери потрапляють у `vision_queue`, повторне опитування відбувається при наступному Scout. Ручна оцінка зберігає пріоритет. Історичні шоти без трьох сіток можна переглянути в галереї.
- Відео належить бренду, який першим його знайшов. Інший бренд може використати його лише після явної згоди у відповідній темі. Резервування й кут записуються разом із варіантом. Шот доступний трьом різним варіантам. За нульового запасу свіжих шотів автоматичне створення призупиняється. Адаптивний рух та короткі переходи зберігають сітку 30 fps.
- `en`, `uk`, `pl`, `es`, `de` вимагають словників sanity і blacklist. Для `local` і `auto` потрібні відповідні `.onnx` та `.onnx.json` в `tools/models/piper`. Для німецької це `de_DE-thorsten-medium`. Можна явно обрати `TTS_PROVIDER=edge` з мережевою залежністю.
- Фон і SFX необов'язкові. Без локального `data/assets/rights.json` голос лишається єдиною аудіодоріжкою. Файл містить JSON-масив. Для кожного запису окремо перевірте комерційні права на композицію, аранжування, видання і запис, синхронізацію, змішування та розповсюдження у ваших каналах. Тільки після цього внесіть точне значення SHA-256 із `Get-FileHash` і встановіть прапорець у `true`. Дозвіл перевіряється також перед експортом і доставкою. Для відкликання вилучіть запис та перерендеріть неопубліковані ролики. Відкликання не прибирає вже експортовані копії.

```json
[
  {"file":"music/example.wav","sha256":"REPLACE_WITH_FILE_SHA256","commercial_sync_and_distribution":false},
  {"file":"sfx/example.wav","sha256":"REPLACE_WITH_FILE_SHA256","commercial_sync_and_distribution":false}
]
```

### 5.8. W3 · Когортна аналітика, Shield і локальна економіка

- `0010_observations.sql` додає фіксовані вікові когорти (`2h`, `6h`, `24h`, `72h`, `7d`, `30d`), таблицю `cohort_samples` із пріоритетом ручного виміру власника (`owner`) та незмінний знімок публікації `publication_snapshot` (захищений тригером). `yt-dlp` використовує проксі відповідного акаунта; при збої колектора оновлення відкладається з ізольованим backoff (`DeferCollection`) без перезапису `last_polled_at`.
- Адаптивний `Shadowban Shield` порівнює перегляди за 24 години з порогом каналу. За наявності базової медіани поріг становить чверть медіани, мінімум один перегляд. Два послідовні просідання дають `SHADOWBAN_SUSPECTED`, три за позитивної базової медіани — `COOLDOWN` на 48 годин. Пропущений вимір перериває серію, збій колектора не запускає захисну паузу. Для сценаріїв використовуються усереднені виміри за однаковий вік публікацій.
- `0011_economics.sql` додає облік кліків/конверсій (`tracker_events`, `tracker_cursor`), витрат на LLM (`llm_usage`, `usage_share`), фіксованих/проксі витрат (`account_rates`) і виплат (`platform_revenue`). Зовнішній Cloudflare Worker у `scripts/tracker_worker/` підтримує HMAC-підписані редиректи `/r/`, дедупліковані postback `/postback` та курсорний `/events` для `internal/tracker` (якщо змінні `TRACKER_*` не задано — чистий `SKIP` у `factory doctor`).
- `internal/llm` пише фактичні `prompt_tokens`/`completion_tokens` та `cost_micro` за тарифом (`LLM_PRICED_MODEL`, `LLM_INPUT_USD_PER_MILLION`, `LLM_OUTPUT_USD_PER_MILLION`), блокує запити понад `LLM_MONTHLY_CAP_USD` і включає модель у ключ кешу. Вкладка **Analytics** (`economics.js`) та вечірній `/digest` відображають P&L, ROI, незвірені виклики API і форму ручного запису вимірів/витрат/виплат.

### 5.9. W4 · Паралельність, 24/7 автономність і захист

- `0012_scale_warmup.sql` знімає обмеження «1 акаунт на пару бренд–платформа» (`idx_publications_active_variant_account` за парою `(variant_id, account_id)`), додає `runtime_state`, `stage_leases` і `meta_containers`.
- Незалежні stage-локи з heartbeat (`collect`, `produce`, `publish` у `internal/db/stage_lock.go`), один SQL JOIN без N+1 у `ListDueAutoPublications`, звільнення `GPU_LOCK` під час retry-пауз у `internal/llm/transport.go` та взяття `GPU_LOCK` для `h264_amf` у рендері. Розклад у `internal/orchestrator/schedule.go` не виходить за `posting_window_end` після jitter, а квота теми фіксується лише після створення варіанта (`CanRunTopic` -> `MarkTopicRan`).
- **Ramp-Up (`internal/orchestrator/warmup.go`)**: акаунти `WARMING_UP` поступово підвищують ліміт (`1 пост / 2 дні` -> `1 / день` -> цільовий ліміт) з автопереходом у `ACTIVE` без штучних накруток. **Meta Graph API** (`Create -> Status -> Publish`, `META_MEDIA_BASE_URL`) інтегровано в планувальник. У `adb_android` додано суворий UTF-8 ввід, перевірку активного `@handle` та 20-хв паузу стабілізації (`next_retry_at`) після апаратного перегріву/розряду.
- **24/7 і безпека:** `scripts/autostart_loop.ps1` перевіряє `/api/health` цієї ферми (watchdog) і перезапускає завислий процес; про слоти автопублікації, прострочені понад 2 год, приходить одне сповіщення з причиною; стан `AUTOPILOT_ENABLED` зберігається в `runtime_state`. `diskguard` чистить `logs/devices`, `logs/publisher`, `autostart.log`, завершений кеш і попереджає про ріст `data/profiles/` та `data/assets/topics/`; опційний `BACKUP_SYNC_CMD` синхронізує перевірений бекап (`SKIP` у `doctor`). Підпроцеси Python отримують мінімальний allowlist env (`toolchain.FilterAllowedEnv`), Telegram-бот перевіряє `sender_id` (`TELEGRAM_ALLOWED_USER_IDS`), а режим тиші не глушить `backup`, `budget`, `collector` і `digest`.
- **Етап 3 (M4, `0016_m4_scale_indexes_and_leases.sql`):** композитні індекси черг для масштабу 20+ каналів, `AUTOPILOT_PERSIST=true` (збереження стану перемикача в `runtime_state`), інспекція та crash-відновлення лізів (`ListStageLeases`, `RecoverExpiredStageLeases` у `RecoverStartup`), авто-реплікація хітів у планувальнику (`replication.RunAuto`) і керування життєвим циклом `sing-box` у сервері.

### 5.10. M2+ · Авто-інфоприводи ($0), стоки B-roll, Kokoro CPU та монтаж

- **Авто-інфоприводи (`internal/feeds/`, `0013_feeds.sql`):** чистий Go stdlib опитує 5 безкоштовних відкритих джерел (`gamerpower`, `steam_news`, `hackernews`, `reddit_json`, `google_trends_rss`) із крос-фід дедуплікацією (`title_fp` + `external_id`) і перетворенням свіжих подій у чернетки тем (`PromoteFeedItemToTopic`). Керування й ручне опитування доступні в інспекторі ноди стрічки (`inspector_sources.js`, `/api/feeds`).
- **Опційні стоки B-roll.** За наявності `PEXELS_API_KEY` або `PIXABAY_API_KEY` скаут спершу шукає стокові кліпи, потім добирає через `yt-dlp`. У результаті залишається сторінка джерела. Ключі та підписані CDN-посилання не передаються в JSONL. Без ключів перевірка стоків у `doctor` дає `SKIP`.
- **Озвучка.** `TTS_PROVIDER=auto` спершу пробує пул Edge та переходить на локальний синтез у разі збою. Режим `edge` використовує тільки Edge, а `local` працює офлайн. Kokoro CPU підтримує `en-US`, `en-GB` і `fr-FR` за наявності голосів. Резерв — локальна модель Piper відповідної мови. Відсутні необов'язкові ваги мають статус `SKIP` у Doctor. Початок фрази прив’язаний до PCM, таймкоди слів усередині фрази розрахункові.
- **Діагностика.** Для активації Kokoro потрібні [обидва файли моделі](https://github.com/thewh1teagle/kokoro-onnx/releases/tag/model-files-v1.0) `kokoro-v1.0.onnx` та `voices-v1.0.bin` у `tools/models/kokoro/`. У `factory doctor --root <шлях>` перевірка `tts:kokoro` запускає пробний синтез окремо від Piper. Без обох файлів або в режимі `edge` буде `SKIP`, із неповною чи пошкодженою моделлю — `WARN`.
- **Накладки та кроп.** FFmpeg застосовує `colorkey=0x00ff00` до локальних `data/assets/memes/*.{mp4,mov,webm}` перед субтитрами. Накладка зберігає пропорції в межах 360×240 над зоною караоке. За наявності хука й тривалості від 6,1 с вона з’являється після нього. Без файлів цей крок пропускається. Для кожного плану `smart_crop.py` визначає одну позицію кропу за обличчям або контрастними контурами в опорному кадрі. Якщо кадр недоступний, центр залишається на `0.5`.
- **Субтитри.** Репліки розділяються на межах сцен, речень і пауз від 500 мс. Якщо залишається п’ять слів, вони діляться на групи з трьох і двох. Тривалості `\kf` враховують проміжки між словами до початку наступного слова в групі.
- **Етап 1 (`0014_f1_content_upgrades.sql`):** `YTDLP_POT_PROVIDER_URL` для HTTP PO-token (`bgutil`, із graceful fallback без нього), крос-брендові перцептуальні хеші `dhash`/`phash` (`Hamming <= 6` у `InsertTopicShots`), `auto_draft` на фідах, а також per-brand перемикачі для Silero VAD ONNX CPU pause trim, `rembg` ONNX CPU overlays і OpenCV YuNet smart crop.

### 5.11. M3+F2 · Монетизація, реплікація хітів, Bio-сторінки та sing-box

- **QC-gated CTA слоти (`0015_m3_f2_monetize_scale.sql`, `internal/db/monetization.go`, `quality.go`):** `saveCTA` фіксує `cta_rotate` і UTM-посилання без інкременту `brands.cta_slot`; `PolicyFor` рахує `b.cta_slot` плюс in-flight варіанти (`MUTATED|RENDERING|RENDERED|VALIDATING`), щоб паралельні сценарії не дублювали слот; `CompleteVariantQC` інкрементує `brands.cta_slot` і ставить `cta_slot_counted=1` лише при `qc_status='PASSED'` (провал QC не спалює слот).
- **Реплікація хітів (`internal/db/replication.go`):** `replication_rules` і `variant_replications` (ключ `(source_publication_id, target_brand_id)`) дозволяють виявляти публічні хіти (`ListPublicHits` за `24h`/`72h` когортами або останніми переглядами) і клонувати їх у цільовий бренд іншою мовою. Правилами керують інспектор «Аналітика» -> «Авто-клони», `GET/POST /api/replication/rules`, `DELETE /api/replication/rules/{id}` та `factory replication list|set|delete`. Одна пара брендів має одне правило, поріг від 1 перегляду. Клонує автопілот, до двох відео за цикл.
- **Bio-офери та RPM (`internal/db/offers.go`, `economics.go`):** `brand_offers` зберігає структуровані `https://`-офери для BioPage (без облікових даних у URL, заголовок `<= 80` символів, сортування `sort_order`). `ChannelPL` у `Economics` додає `views` і розрахунок `rpm_usd` (`(CPA + Payout) * 10 / Views`).
- **Android `sing-box` проксі (`internal/config/singbox.go`, `internal/db/devices_proxy.go`):** `android_devices` отримує `proxy_env_key`, `wifi_proxy_host` і `wifi_proxy_port`; `.env` додає `SINGBOX_PATH`, `SINGBOX_BIND_HOST` (дефолт `127.0.0.1`), `SINGBOX_PORT_BASE` (дефолт `18100`, діапазон `1024..60000`), а також опційні аліаси `TRACKER_API_URL` / `TRACKER_API_TOKEN`.

Для перевірки M2+ з кореня проєкту запустіть у PowerShell команди нижче. Потрібні середовища адаптерів, FFmpeg, англійський Piper та обидва файли Kokoro. Змінна `FARMS_KOKORO_DIR` задає абсолютний шлях до окремої папки з вагами лише для тесту. Без неї використовується `tools/models/kokoro/`. Відео й накладка створюються в тимчасовому каталозі без робочої БД. Тест використовує `libx264`, а за наявності `$env:FFMPEG_ENCODER = 'h264_amf'` вимагає апаратного кодування без переходу на CPU.

```powershell
$env:FARMS_MEDIA_SMOKE = '1'
New-Item -ItemType Directory -Force .cache/m2plus | Out-Null
go test ./internal/pipeline -run '^TestM2OfflineRender$' -v -count=1 -artifacts -outputdir "$PWD/.cache/m2plus"
```

Go виведе каталог `ARTIFACTS` з `preview.mp4`, `subs.ass` та `words.json`. Без параметрів `-artifacts -outputdir ...` ці файли видаляються після тесту. Тест Workbench (`tests/workbench_smoke.py`) перевіряє Piper за замовчуванням. Якщо задано `FARMS_KOKORO_DIR`, він копіює обидва файли в тимчасовий проєкт і перевіряє `tts_engine=kokoro` у маніфесті після повторного монтажу.

### 5.12. Node Studio (Workbench)

- Подвійний клік по ноді, шестірня на картці або «Налаштувати» в інспекторі відкривають студію в три колонки: Вхід | Налаштування | Результат. Оболонка й реєстр `FW.registerNodeStudio` — `studio_shell.js`, спільні контроли — `studio_kit.js`, студії — `studio_*.js`. Одинарний клік лишає Live-Інспектор.
- `0017_node_studio.sql`: `studio_brand_settings` (довжина плану, поріг Hamming, стоки, рушії сценарію й озвучки, темп, поріг VAD, гучність музики, дакінг) і `account_posting_hours` (168 годин тижня в часовому поясі бренду). Дефолти дорівнюють колишнім константам, тож бренд без налаштувань рендерить як раніше.
- Споживачі: скаут (`shot_min/max_sec`, `max_hash_distance`, стоки), TTS (`provider`, `local_engine`, базовий темп плюс корекція пресету, `vad_max_pause_ms`, `vad_cuts` у `render_manifest`), монтаж (`music_volume`, `ducking`, глибина дакінгу, частота SFX, рух камери, smart crop, кодер, стиль субтитрів — лише шрифти з `data/assets/fonts`, висота не нижче 25 %; 0 % — без музики; `vad_keep_pause_ms` і `voice_lufs` — пауза й ціль `loudnorm`), Shield (`shield_min_views` бренду замість `SHADOWBAN_MIN_VIEWS`), вимкнені активи (`.disabled.json`) не потрапляють у рендер і доставку, `llm.WithRoute` для сценарію (`local` — LM Studio першим, `cloud` — без локальної моделі), Drip-Feed (`WeekHours` замість вікна), QC (`ebur128` → `measure.lufs`).
- Студії читають `GET /api/studio/node?type=&id=&brand=` і пишуть лише отримані ключі через `PUT /api/studio/node/settings`. Семпли `POST /api/studio/tts-preview` потрапляють у `temp/studio/tts_*`. Тест `POST /api/studio/test-node` працює без зміни станів і без `factory.lock`. Для перевірки є `tests/workbench_studio_farm.py`.
- Монтаж і QC шукають останнє доступне відео бренду в `temp/` та експортованих пакетах Outbox. Озвучка незалежно добирає останній текст і окремий WAV/MP3. Якщо лишився тільки MP4, «Звук відео» дає до 240 с міксу з кешем однієї доріжки в пам’яті. Аудіо доступне за ID через `GET /media/studio/{voice|mix|sample}/{id}`. Відсутні дані VAD і QC залишай невідомими.
- Сторінки «Відео», «Аналітика» й «Система» будуються зі спільних `web/js/page_kit.js` і `web/styles/pages.css`: картки (`FW.panel`), плитки показників (`FW.kpi`, зберігає контракт `.stat` → `strong`), сегментовані фільтри (`FW.segments`). Смуга етапів ролика (`FW.stageStrip`, `FW.stageBar`) і кнопки «Студія», «Налаштувати», «Розклад каналу» відкривають ті самі студії через `FW.openNodeStudio`, окремої логіки на сторінках немає.
- Взаємодія (`web/styles/interact.css`). `palette.js` — палітра Ctrl+K або `/`: ноди схеми, бренди, відео, питання, сторінки й дії тими самими функціями, що й кнопки; Shift+Enter відкриває студію ноди, `?` — довідка клавіш, Alt+1…4 — режими. `gallery.js`: кадр під курсором (файл читається в пам'ять, як у студії), швидкі дії на обкладинці, стрілки між картками, «Вибрати» для масового схвалення чи повтору; брак схвалюється лише окремо. `FW.sortTable` сортує числові колонки, `FW.kpi({ spark })` малює ряд значень, рядок бренду в «Розподілі» звужує екран до бренду, календар фільтрує платформи й підсвічує інші слоти того ж відео.
- У «Системі» `GET /api/maintenance/storage` рахує робочі папки. `POST /api/maintenance/cache` очищає лише кеш завершених задач під блокуванням. Матриця мов показує фактичні перевірки. `GET /api/doctor?check=…` перевіряє один модуль. Показуй лише назви змінних середовища.

### 5.13. GeoROI

- `internal/regions` визначає активні US, UK, DE, FR і заплановані ES, PL, UA, JP. Код GB зі старих брендів відповідає UK. `length_unit` у JP — `chars`. Канали інших ринків залишаються поза автоматичним розподілом.
- `ALLOCATOR_MODE=auto` — початковий режим. Після вибору в «Аналітиці» пріоритет має `runtime_state`. `manual` на будь-якому рівні фіксує обидва параметри. В `auto` ліміт і формат можна закріпити окремо. Нуль або `null` знімає відповідний замок. Пауза блокує нові запуски й захоплення черги.
- Планувальник рахує один план на UTC-добу. `POST /api/allocator/preview` читає знімок. `POST /api/allocator/apply` повторно рахує під `BEGIN IMMEDIATE` і записує `allocator_runs`. Ліміт не змінюється під час прогріву і до 15 публікацій. Далі діє крок ±1 за 7 діб від останньої зміни.
- Для пари регіон × платформа беруться 14 діб. Чистий RPM враховує конверсії мінус повернення, дохід платформи, LLM і проксі. Місячні суми розподіляються пропорційно перетину з вікном. ProfitScore дорівнює добутку RPM і медіани вимірів 72 год. Shield зменшує позитивну оцінку до 50% за підозри або 25% за охолодження. Невідомий показник в UI — «—».
- Вага регіону масштабує рейтинг. Орієнтир розподілу — 70% лідерам, 20% реплікаціям усередині добових лімітів, 10% для підтримки інших каналів. Цілі слоти розподіляються методом найбільших остач. Замки, мінімум один пост, стеля й обмеження кроку мають пріоритет.
- Канали TikTok за замовчуванням отримують 70 с, Shorts — 40 с. Сценарій зберігає цільові канали в `variants.geo_targets`. Неявна реплікація використовує невитрачені слоти, мову бренду й дозволені ринки джерел. Явне правило між брендами, навіть вимкнене, має пріоритет.

### 5.14. Нативна оболонка Windows (`desktop/`, Tauri v2)

- `Frankenstein.exe` (Rust, `desktop/src-tauri/`) лише запускає, показує й зупиняє `factory.exe ui`. Бізнес-логіка, Workbench і дані лишаються в Go. Сплеш `desktop/ui/splash.*` — єдина сторінка з IPC (`backend_status`, `retry_backend`, `open_logs`). Workbench на loopback IPC не отримує, сторонні посилання відкриваються в системному браузері.
- Контракт із ядром: `factory.exe ui --root <корінь> --addr 127.0.0.1:<порт> --no-browser`, `cwd` = корінь. Готовність — `GET /api/health` (міграція БД, порт, стан планувальника, без читання `.env`). Зупинка — `POST /api/system/shutdown` із `X-Factory-UI: 1` і `X-Factory-Token`. Токен (64 hex) передається лише через env `FACTORY_SHUTDOWN_TOKEN`, ядро одразу прибирає його з оточення. Без токена ендпоінт віддає 404.
- Порт 8080, інакше перший вільний у 8081–8099. Workbench того самого кореня в цьому діапазоні — під'єднання без володіння (Restart і Quit його не зупиняють). Ядро стартує з `CREATE_NO_WINDOW` у Job Object `KILL_ON_JOB_CLOSE`. Через 15 с після запиту зупинки, а також після падіння оболонки Job Object знімає все дерево разом із FFmpeg та адаптерами. Вивід — `logs/desktop_backend.log` (ротація 5 MB). Падіння після старту — до трьох автоперезапусків, далі картка помилки з хвостом журналу.
- Корінь: `FRANKENSTEIN_ROOT` → найближчий предок теки exe з `config\` і `factory.exe` або `bin\factory.exe` → тека exe. Інсталятор NSIS `currentUser` ставить програму в `%LOCALAPPDATA%\Frankenstein` без UAC. X ховає вікно в трей. «Вийти» або `Frankenstein.exe --quit` зупиняють ферму. Автозапуск — HKCU Run з `--minimized`, не вмикай його разом із `scripts/install_autostart.ps1`.
- Ядро шукається в `<корінь>\bin`, далі поруч із exe, далі в `bin\` теки програми, а запускається його копія з `%LOCALAPPDATA%\com.frankenstein.factory\core\`. `bin\factory.exe` не блокується, тож гейт `go build` працює при відкритій програмі. «Налаштування й оновлення» (`desktop/ui/settings.*`, `updater.rs`) збирає `bin\factory.next.exe`, перевіряє `factory version`, за вибором проганяє `go vet`/`go test` і `uv sync --locked` для адаптерів із новішим `uv.lock`, підміняє бінарник і перезапускає ядро. Якщо нове ядро не піднялося, повертається попередня версія (`factory.prev.exe`). «Зібрати інсталятор» запускає `scripts/build_desktop.ps1 -SkipGo`. Workbench показує вхід лише з `?shell=1`. Журнал — `logs/desktop_update.log`.

### 5.15. Паспорт каналу, місії, пріоритети й відновлення після бану

- `0025_missions_priorities_ban_recovery.sql` додає до `platform_accounts` базову й поточну місію та пріоритет: `client_order` P1, `own_product` P2, `growth` P3, `warmup` P4. Також з'являються `channel_campaigns`, `proxy_states` і журнал `channel_events`. Наявні канали отримали `growth` P3. Канали брендів із CTA або `offer_url` отримали `own_product` P2, щоб не втратити заклик.
- Паспорт каналу: проксі (ключ `PROXY_…`, у телефона — його власний), регіон, бренд із мовою й часовим поясом. Автопілот, черги й GeoROI паспорт лише читають. Змінює його тільки власник: у налаштуваннях каналу або формою «Змінити / Після бану» (`POST /api/channels/{id}/ban-recovery`).
- Ролик із CTA бренду потрапляє лише на канали з базовою місією `own_product` або `client_order`. На канал у прогріві він не потрапляє (`eligible_variant_accounts`). Якщо продажного каналу в бренду немає, сценарій виходить органічним (`BrandSells`). Новий канал бренду з CTA отримує `own_product` P2 (тригер `account_default_mission`). Перед публікацією й експортом спрацьовує `PublicationGuard`:
  - чужий бренд, мова або `geo_targets` переводять слот в `ACTION_REQUIRED`;
  - бан каналу або спалений проксі залишають слот у черзі до заміни.
  Обидва випадки записуються в журнал каналу.
- Черги беруть роботу за пріоритетом, усередині пріоритету — за часом. Пріоритет ролика дорівнює найвищому серед незаблокованих каналів призначення (`VariantPrioritySQL`). Власник може змінити пріоритет вручну.
- Кампанія клієнта додає CTA клієнта в підпис кожного N-го нового слота каналу (`StampCampaign`). На час кампанії канал має місію `client_order` P1.
  - Тригер `campaign_delivery` рахує доставки на будь-якому шляху до `PUBLISHED`.
  - На ліміті кампанія завершується. Дату перевіряє планувальник (`ExpireCampaigns`) щотіку, навіть із вимкненим автопілотом.
  - Після завершення канал повертається до базової місії й пріоритету.
- `mark_banned` зупиняє канал. Контент лишається на ньому, у чужий телефон нічого не переноситься. `recover` за один крок підставляє новий проксі; старий за замовчуванням позначається `burned` і більше не пропонується. Далі за потреби:
  - новий нік;
  - нове ГЕО чи бренд, після чого заплановані ролики йдуть на ручну перевірку;
  - прогрів з дня 1: місія `warmup`, доки акаунт не вийде з прогріву.
- GeoROI змінює частоту й формат лише для `own_product` і `growth` без активної кампанії та бану. Паспорт він не змінює. Фіксовані витрати каналу (`fixed_cents`) віднімаються від чистого RPM.
- Бан однаковий з інспектора, CLI (`factory account ban --reason`) і форми: пауза без переносу слотів. Спалений або вимкнений проксі не призначається новому каналу чи телефону жодним шляхом. «Тест IP» браузерного каналу йде через сам проксі до trace-сервісу, звіряє країну з ГЕО каналу й записує вихідний IP у паспорт.

## 6. ОБОВ'ЯЗКОВІ ТЕСТИ
- **Go Core:** переходи 5 машин станів; ідемпотентність унікальних ключів; конкурентний CAS (2 горутини -> рівно один переможець без `database is locked`); `recover_stuck_jobs()`; `AcquireOrdered`; **`proc_windows.go`** (tree kill + закриття pipe-хендлів); watchdog; батч `items[]` + ізоляція часткового збою; абсолютний `workdir`; Re-fanout і мовний фільтр брендів; суворий рендерер промптів; кеш `data/cache/`; Sanity Gate; `ffprobe` валідатор; Drip-Feed по `source_id` + Jitter; ізоляція битого пакета outbox; межі кліпів `<= 60 с`; провайдери LLM (`GPU_LOCK` лише локально, JSON-mode fallback); doctor по обраному провайдеру; захист і медіа Workbench; міграція копії бекапу; пресети тривалості та `>= 61 с`; ротація CTA 80/20 і UTM; QC на реальних файлах (придатний, короткий, тихий, без звуку); відновлення при старті; звіт Telegram і режим тиші; публікація ADB через окремий процес-телефон (`internal/devices/process_test.go`): підтвердження до кліку, аудиторія, активний профіль, перегрів.
- **Python-адаптери (`pytest`):** контракт `stdin` JSON -> JSONL `stdout` -> `result` (включно з `items[]`) і UTF-8 stdio; `cut_section` + `pad_ms`; DASH `has_audio_stream`; вікно рендера та синхрон субтитрів (реальний FFmpeg); footage_scout (реальні PySceneDetect + FFmpeg, плани без аудіо); edge-tts таймкоди; реальний `multi_scene`.

---

**Що зроблено й що залишилося — лише в `TASKS.md`.**
