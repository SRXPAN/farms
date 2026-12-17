# TASKS.md — Дорожня карта та прогрес задач

**Активна фаза:** M2+ після [аудиту](docs/PRODUCTION_GAP_ANALYSIS.md) · 1.0.0-rc6.

> Хвилі оркестратора -> фази: **Хвиля 1** = стабілізація Фази 2 + Gemini/LM Studio + документи (закрито); **Хвиля 2** = Фаза 2.5 Workbench UI (закрито, чекає живого тесту користувача); **Хвиля 3** = Фаза 2.7 Topic-First Autopilot (живий тест пройдено 2026-12-11). Рішення користувача: edge-tts — основний TTS (зовнішній сервіс), `topic_storyboard` і Vision -> Gemini (Vision без текстового fallback), `caption` -> LM Studio, ролики Topic Autopilot зараховуються у ворота MVP (20 відео).

## Фаза 0 — Фундамент і середовище (`Bootstrap`)
- [x] Ініціалізувати git-репозиторій та `.gitignore`
- [x] Створити `.env.example` із 11 базовими параметрами (без мертвого `YOUTUBE_CLIENT_SECRETS_PATH`)
- [x] Створити `go.mod` (`module farms`, `go 1.23`, stdlib only)
- [x] Зафіксувати JSON-контракти в `contracts/` (`adapter_manifest`, `adapter_request`, `pipeline_event`, `adapter_result`) та оновити до `v1.1` (`timeout_sec`, `idle_timeout_sec`, `supports_batch`, `items[]`, `item_id`, `entity_type`, `entity_id`)
- [x] Реалізувати `internal/config` (парсер `.env`, override, валідація, `Extras`, `LookupSecret`, `SecretValues`, маскування) + тести
- [x] Реалізувати `internal/models` (`AdapterErrorCode` vs `CoreErrorCode`, `EntityType`, структури) + тести синхронізації зі схемами
- [x] Реалізувати `internal/doctor` та `cmd/factory` (`doctor` з `WaitDelay` і перевіркою драйвера Blackwell `>= 570`, фікс `--env`, `version`, `help`) + тести
- [x] Вшити базу часових поясів `time/tzdata` у `factory.exe` (`cmd/factory/main.go`)
- [x] Перевести конституцію на 100% JSON (`adapter.json` і `config/recipes/<recipe_id>.json`) без YAML-парсерів
- [x] Створити `PROJECT_MAP.md` та `TASKS.md`
- [x] Пройти повну перевірку (`gofmt`, `go vet`, `go test ./...`, збірка `bin\factory.exe`, прогін `doctor`)
- Середовище та портативний пакет (`tools/`): розгорнуто `tools/` (`ffmpeg`, `ffprobe`, `yt-dlp`, `exiftool`, `uv`, `ruff`, ізольований Python 3.11 у `tools/python/`, прогрітий `tools/python-cache/` з `pytest`/`ruff`/`pydantic`/`faster-whisper`/`stable-ts`, та локальні CTranslate2-моделі `faster-whisper-tiny`/`small` у `tools/models/` (`HF_HOME`)), OFL-шрифти в `data/assets/fonts/`, автовизначення заліза (`HARDWARE_DEVICE=auto` -> AMD Radeon RX 6600 XT: `ML=cpu`, `encoder=h264_amf`) та налаштовано `.env` на Google Gemini OpenAI-сумісний API (`LLM_PROVIDER=openai`, `LLM_MODEL=gemini-2.5-flash`).

## Фаза 1 — Швидке ядро (`Core Brain`)
- [x] Реалізувати `factory map` та `factory map --check` (`internal/mapgen/`) для автогенерації `PROJECT_MAP.md` між `<!-- AUTO:BEGIN -->` та `<!-- AUTO:END -->` (сканування Go-пакетів, `contracts/`, `adapter.json`, `migrations/`, `config/recipes/*.json`)
- [x] Додати `modernc.org/sqlite` і `golang.org/x/sys/windows` та створити `migrations/0001_init.sql` (8 ядрових таблиць: `proxies`, `brands`, `platform_accounts`, `sources`, `source_clips`, `variants`, `publications`, `pipeline_events`; `UNIQUE(platform, handle)` + частковий індекс `WHERE account_status != 'BANNED'`, `UNIQUE(origin_platform, external_id)`, частковий індекс `WHERE status != 'SUPERSEDED'` для `publications`, `start_ms`/`end_ms`, `next_retry_at`, `worker_boot_id`, `locked_at`, `caption_text`, `commit_point_reached`, `stage` + `entity_type`/`entity_id` у `pipeline_events`)
- [x] Реалізувати `internal/db`: пули `writer` (`SetMaxOpenConns(1)`, явний `BEGIN IMMEDIATE` через `WithWriteTx`) та `reader` (`MaxOpenConns=4`, `query_only=1`), ексклюзивний `data/factory.lock` (`LockFileEx` для `run`/`serve`), періодичний `wal_checkpoint(PASSIVE)`, канонічні UTC timestamps, CAS `UPDATE ... RETURNING`
- [x] Реалізувати 5 машин станів зі спокійними чекпоінтами (`MUTATED`, `RENDERED`, `SUPERSEDED`), валідацію безпечних ASCII ID (`^[a-z0-9_-]{1,64}$`), перевірку ідемпотентності та `QUARANTINE` (`retry_count >= 3`)
- [x] Реалізувати `recover_stuck_jobs()` при старті оркестратора (`worker_boot_id != current_boot_id` + fallback `locked_at > 30 хв`, чистка `*.part`, захист `commit_point_reached = 1`)
- [x] Реалізувати 5 семафорів ресурсів (`GPU_LOCK=1`, `CPU_RENDER_POOL=2` — ексклюзивні; інвертований порядок `BROWSER_POOL -> ADB_DEVICE_LOCKS -> PROXY_LOCKS` через `AcquireOrdered`)
- [x] Реалізувати універсальний Runner адаптерів (`internal/runner/`) з `internal/runner/proc_windows.go` (`CREATE_SUSPENDED` + Job Objects `KILL_ON_JOB_CLOSE` + закриття pipe-хендлів), буфером `>= 16 MB`, watchdog (`idle_timeout_sec`/`timeout_sec`), батчингом `items[]` (поелементна фіксація `DONE`), забороною секретів у `argv` і підстановкою `brand_id` за `item_id`
- [x] Реалізувати `internal/events` (EventBus + `pipeline_events` із тротлінгом і TTL 14 днів) та структурований логер із маскуванням усіх `Config.SecretValues()` (включно з `error_reason` і `step_label`)
- [x] Додати мінімальний Day-2 CLI: `factory brand add|list|pause|resume`, `factory account add|list|pause|resume|ban`, `factory status`, `factory retry <entity> <id>`
- [x] Покрити ядро unit-тестами (`go test ./...`, включно з тестами `proc_windows.go` tree kill + закриття pipe-хендлів, watchdog, конкурентного CAS-захвату між транзакціями `BEGIN IMMEDIATE`, `factory.lock`, `AcquireOrdered`, ізоляції часткового збою батчу)

## Фаза 2 — Мінімальний робочий конвеєр (`MVP Gate`)
- [x] Реалізувати єдиний MVP-рецепт `long_talking_basic` (`config/recipes/long_talking_basic.json`) та Re-fanout для нових брендів; усе, що не `long_talking` -> `UNSUPPORTED_SOURCE`
- [x] Додати інгест `yt-dlp` з лімітами (`INGEST_MAX_HEIGHT=1080`, `INGEST_MAX_SOURCE_MINUTES=45`, відхилення `is_live` та без аудіо), `factory source add <url>` і audio-first + мінімальний Triage (`internal/triage/`, `cropdetect`, щільність мовлення)
- [x] Додати `config/prompts/` (`extract_clips.md`, `caption.md`) із суворим `{{placeholder}}` рендерером, `429`/`Retry-After` backoff та `"keep_alive": 0` у `internal/llm/`
- [x] Підключити батчевий адаптер `faster-whisper`, кеш `data/cache/{source_id}/` (запис LLM лише після Sanity Gate), `cu128` pinning для `torch`-адаптерів та GPU smoke-тест у `doctor` (fallback на CPU для `CTranslate2`)
- [x] Реалізувати нарізку, `9:16` blur-fill/center crop, `-fps_mode cfr -r 30 -pix_fmt yuv420p`, `.ass` субтитри зі шрифтами з `data/assets/fonts/` (виняток у `.gitignore`, `fontsdir=data/assets/fonts`), `loudnorm`, `FFMPEG_ENCODER=auto` (`h264_amf`/`h264_nvenc` -> `libx264` fallback)
- [x] Реалізувати `Content Sanity Gate` (`internal/sanity/`, до 2 спроб самокорекції) та Pre-Flight `ffprobe` валідатор (`internal/validator/`)
- [x] Реалізувати `manual_outbox` (`outbox/{date}/{account_id}/{publication_id}/`, `factory outbox`, `factory publish confirm`), Drip-Feed/Jitter розклад та `--dry-run`
- **Інформаційна ціль MVP** — 20 підтверджених публічних роликів на 1 платформі для 2 брендів. Лічильник Dashboard не обмежує розробку Фази 3.

### Аудит Фази 2 (Exit Gate Audit, 2026-12-10) — виправлення перед бойовим прогоном
- [x] B1: `internal/outbox` додано в git; `.gitignore` ігнорує лише кореневі `/outbox/`, `/temp/`, `/logs/`, `/backups/`; `factory map` пропускає runtime-папки тільки в корені (`internal/outbox` є в `PROJECT_MAP.md`)
- [x] B2: синхрон audio-first кліпів — ядро передає `pad_ms` у `cut_section` і `input_offset_ms = max(0, start - pad)` у рендерер; рендер обрізає рівно `start..end`, субтитри зсунуті на `start_ms`; фільтр LLM-кліпів <= стелі валідатора (60 с); `duration_sec` у `meta.json` — з `ffprobe` готового файлу
- [x] B3: Drip-Feed рахує порядок варіанта в межах свого `source_id` (не по всіх READY); вже заплановані варіанти не перераховуються
- [x] B4: битий пакет outbox або помилка слота розкладу не зупиняють прогін — пакет логується, публікація -> `FAILED (INVALID_MEDIA)`, решта експортується (`outbox.ExportDue` для `run`, `outbox`, UI)
- [x] B5 (знайдено під час виправлень): з дефолтним `--root .` адаптери (cwd = своя папка) отримували відносні `workdir`/`audio_path`/`output_path` і писали файли в `adapters/<stage>/<name>/temp/...` — корінь тепер абсолютний (`pipeline.BuildEngine`), раннер абсолютизує `workdir`; регресійні тести
- [x] Фільтр брендів за мовою донора; логування помилок re-fanout у `RunSummary.Warnings`; мова й щільність мовлення зберігаються в `sources.triage_json`
- [x] `.gitattributes` (`*.go eol=lf`), `gofmt`, `__pycache__`/`*.pyc` прибрано з індексу, версія `0.2.5-phase2.5`, регресійні тести B1–B4 (Go + pytest, включно з реальним FFmpeg-рендером cut-секції)

### Живий тест 2026-12-10 (донори m1HCDm85r3I, 7ei5etpjGQM) — виправлено
- [x] B6 (критично): audio-first донори хибно отримували `INVALID_MEDIA: відсутня аудіодоріжка` — тріаж брав 3-с відео-only probe 360p за донора (`stages_ingest.go`: `probeTarget = probePath` -> `triage.go:184 if !info.HasAudio`). Тепер аудіо перевіряється на `audio_path`, ширина/висота/тривалість — з `--dump-json`, probe лише для `cropdetect` (на власних ~3 с); `has_audio_stream` враховує DASH `requested_formats`; регресійні тести Go + pytest
- [x] UTF-8 для всіх Python-адаптерів: раннер примусово задає `PYTHONUTF8=1`, `PYTHONIOENCODING=utf-8`; адаптери викликають `force_utf8_stdio()` (кракозябри в «Живих подіях» і зіпсований кириличний payload)
- [x] Відхилені донори зберігають `title`/`duration`/`width`/`height`/`source_type` до `FAILED` і зрозумілу причину (`вертикальне 9:16 …`, `тривалість 90s < 120s …`)
- [x] Єдиний локальний час `HH:MM:SS` у «Живих подіях» (події Go й адаптерів); без дубля коду помилки (`UNSUPPORTED_SOURCE: UNSUPPORTED_SOURCE:`) — і в `RecordFailure`, і в UI

## Фаза 2.5 — Visual Workbench UI (`Workbench`, Хвиля 2)
Мета: прогнати й перевірити реальні ролики очима (синхрон субтитрів) та провести ворота MVP через браузер замість довгих CLI-команд.
- [x] LLM без обов'язкової Ollama: провайдери `gemini` (дефолт), `lmstudio`, `openai`, `ollama` з дефолтними `LLM_BASE_URL`; `keep_alive` лише для Ollama; `GPU_LOCK` лише для локальних моделей; `factory doctor` перевіряє саме обраний провайдер; JSON-mode з fallback (LM Studio — без `response_format`)
- [x] Гібридний LLM (`LLM_ROUTING_MODE=hybrid`, `LOCAL_LLM_BASE_URL`, `LOCAL_LLM_MODEL`): `caption` -> локальний LM Studio (`qwen/qwen3.5-9b`, GPU_LOCK, temp 0.5), `extract_clips` та інші strict-задачі -> Gemini (без GPU_LOCK, temp 0.3); fallback в обидва боки; очищення `<think>`/```json``` перед парсингом; `reasoning_effort: none` + `presence_penalty: 0` для LM Studio з тихим retry; doctor `llm` + `llm:local`; кнопки «Тест Cloud LLM» / «Тест Local LLM»
- [x] `internal/server/` із вбудованим UI (`go:embed`, чистий HTML/CSS/JS без Node-білда), прив'язка лише до loopback (`HTTP_ADDR`, дефолт `127.0.0.1:8080`)
- [x] `factory ui` (автовідкриття браузера на Windows) + `start_factory.bat` у корені для запуску подвійним кліком
- [x] Вкладка **Dashboard / Doctor**: індикатори `factory doctor`, GPU/кодер, активний LLM-провайдер, кнопка «Тест LLM», лічильники задач
- [x] Вкладка **Brands & Accounts**: таблиці й форми додавання брендів/акаунтів, pause/resume
- [x] Вкладка **Sources & Pipeline**: Add Source, Dry-Run, Run (той самий `pipeline.RunPass` під `factory.lock`), таблиці sources/clips/variants зі статусами та `error_reason`, Retry, живі події (SSE)
- [x] Вкладка **Outbox & Preview**: HTML5-плеєр (роздача `.mp4`/`cover.jpg` лише за ID сутності і лише в межах проєкту), текст хука/підпису, субтитри `.ass`, Approve, Export to Outbox, Publish Confirm
- [x] Вкладка **Topics** (у Хвилі 2 — статичний каркас; повна реалізація — Фаза 2.7)
- [x] Тести Workbench (захист Host/CSRF/loopback, MIME статики, API-сценарій, медіа лише за ID у межах проєкту + Range, SSE) і headless-браузерний прогін усіх вкладок без помилок консолі
- Перевірити синхрон субтитрів на донорі > 3 хв. Донорські й тематичні публікації враховуються в одному лічильнику MVP.

## Фаза 2.7 — Topic-First Autopilot (`Хвиля 3`)
Мета: ввести тему (напр. `"GTA 6"`) у Workbench -> отримати змонтований ролик із чистих вихідників, новою озвучкою й кадрівкою. Архітектура — [`docs/future_phases.md`](docs/future_phases.md) (розділ «Фаза 2.7»). Topic-ролик іде тим самим конвеєром, що й донорський (синтетичне джерело `origin=topic` -> кліп -> варіант `MUTATED` -> TTS + `multi_scene` -> валідатор -> Approve -> Outbox).
- [x] Міграція `migrations/0002_topics.sql` (`topics`, `topic_angles`, `topic_shots` + ручний вердикт `manual`) + `internal/db/topics.go`, `topic_shots.go`, `topic_videos.go`
- [x] Адаптер `adapters/ingestion/footage_scout/` (`yt-dlp ytsearch` + модифікатори чистого футажу, лише відеопотік `bv*` <= 1080p, `-an` при нарізці, відкидання інтро/аутро 12 с, `PySceneDetect` -> плани 2–5 с у `data/assets/topics/{topic_id}/shots/`, нумеровані contact sheets по 16)
- [x] Gemini Vision у `internal/llm/` (image_url parts, `TaskVision` — лише хмара, без текстового fallback, хеш зображення в ключі кешу): тегування сіток, відбраковка вебкамер, чужих субтитрів, логотипів; ручний вердикт у галереї Vision не перезаписує
- [x] Промпт `config/prompts/topic_storyboard.md` (тема + фактура з назв футажу + використані кути + чисті шоти -> сценарій + сцени) з валідацією (унікальні шоти, бюджет слів, новий кут) і Content Sanity Gate; `topic_vision_tag.md`
- [x] Адаптер `adapters/mutator/tts/` (`edge-tts` 7.x `WordBoundary` -> `narration.mp3` + `words.json`, голос за мовою бренду або `voice_id`); `CheckTTSDuration` (15..59 с)
- [x] Режим `multi_scene` у `adapters/renderer/ffmpeg_stable_ts/` (сцени ріжуться на межах слів, довгі сцени добираються запасними чистими шотами, `9:16` + панорама, караоке `.ass`, лише звук озвучки + опційна музика з `sidechaincompress`, `h264_amf`/`libx264`, `ffprobe`)
- [x] Рецепт `config/recipes/topic_autopilot.json` + повна вкладка **Topics** (форма теми, `Scout Footage`, `Generate Video` із кількістю, галерея з програванням плану, «Поганий/Добрий», «Видалити», список кутів); фонові задачі Run/Scout/Generate взаємовиключні (`factory.lock`)
- [x] Тести: БД тем (ручний вердикт, ланцюжок варіанта), Vision-роутинг, сторіборд, таймлайн сцен, наскрізний E2E `GTA 6` (scout -> Vision -> 2 сторіборди з пам'яттю кутів -> TTS -> multi_scene -> валідація -> outbox), pytest footage_scout (реальні PySceneDetect + FFmpeg на синтетичному трейлері), tts, реальний FFmpeg-монтаж multi_scene
- [x] B7. Whisper на CPU повідомляє прогрес кожні 8 с. Без нових сегментів події обмежені 120 с активної роботи CPU. Idle 120 с, загальний ліміт 8100 с.
- [x] B8. Generate Video обробляє лише створені варіанти. Retry now для варіанта не запускає донорську чергу.
- [x] `TTS_PROVIDER=auto|edge|local`. Auto перебирає голоси Edge, потім використовує Piper CPU. Моделі EN, UK, PL, ES зберігаються в `tools/models/piper/` поза Git. `factory doctor` перевіряє синтез. Межі речень і сцен передаються в караоке через `words.json`.
- [x] Живий тест GTA 6 пройдено. Edge озвучив 111 слів, AMF змонтував 8 сцен за 4 с. Ролик схвалено й експортовано в Outbox.
- **Ворота Хвилі 3:** `go test`, `pytest`, `ruff`, `factory map --check`, збірка `bin\factory.exe` -> **живий тест користувачем на темі `"GTA 6"`**.

## Фаза 3 — Блок 3A. Обслуговування й керування
За рішенням власника від 2026-12-11 розробку відкрито без очікування 20 публікацій.

- [x] Disk Guard перевіряє місце перед запуском. `factory cleanup --dry-run` показує обсяг, `factory cleanup` виконує очищення під `factory.lock`.
- [x] `factory backup` створює перевірену копію SQLite. Workbench запускає щоденне обслуговування та показує стан на Dashboard.
- [x] Telegram під час `factory ui` підтримує `/status`, `/topics`, `/generate gta-6 1`, `/approve <variant_id>`, `/backup`, `/cleanup`, кнопки Approve і Reject, повідомлення про готовність, збої й fallback.

## Фаза 3 — Блок 3B. Публікація через Studio
- [x] Профілі акаунтів, проксі за назвою змінної, ручний вхід, YouTube Shorts та TikTok через Camoufox.
- [x] Розклад, ліміти, захист від повторного кліку, ACTION_REQUIRED, локальні скріншоти, сповіщення Telegram, /publish, CLI і Workbench.
- [ ] Живий тест власника. Перевірити обліковий запис, вхід, YouTube private та TikTok draft, посилання, статуси й сповіщення. Локатори Studio у `adapters/publisher/camoufox_browser/studio/selectors.py`.

## Фаза 4 — Автономний цикл та аналітика
- [x] Міграція 0004, перевірка відновленої копії, окремі налаштування каналів і тем.
- [x] UI / daemon, автоскаут, добові слоти, опитування каналів, публікація за розкладом і резервні копії. Глобальний запуск вимкнений за замовчуванням.
- [x] Історія метрик і кліків, ранжування ракурсів для topic_storyboard, пауза Shield, Telegram /stats, /autopilot, /reset.
- [x] Опційний клієнт Instagram Reels / Threads та локальні чернетки відповідей. Команди й обмеження в CLAUDE.md §5.2.
- [ ] Перевірка власником на реальних каналах і профілях. До ввімкнення циклу перевірити налаштування видимості та чергу SCHEDULED.

## Фаза 5 — Workbench UI 2.0
- [x] Dashboard керує поточним циклом. Topics показує квоти, чисті шоти та використані ракурси. Sources & Pipeline керує опитуванням каналів.
- [x] Analytics об’єднує KPI, SVG, ролики, ручні кліки, Feedback Loop, Shield і локальні чернетки LM Studio.
- [x] Міграція 0005 зберігає паузу чернетки та видимість Studio. Редактор перевіряє ревізію й пул теми та перерендерює один варіант без експорту.
- [x] Семиденний календар показує інтервали Drip-Feed, статуси, вікна, видимість, останній скріншот проблемного акаунта та доступні дії.
- [x] Gate 5 включає Go, Ruff і pytest адаптерів, збірку, карту проєкту, Doctor та ізольований headless-прогін шести вкладок з локальними Piper і FFmpeg. Інструкція в CLAUDE.md §5.3.
- [x] Повторний запуск перевикористовує Workbench тієї ж версії та проєкту. Перевірено зайнятий порт і попередній перегляд очищення БД зі схемою 0002.

## Фаза 6 — Блок 6A. Пасивний режим і монетизація
- [x] Міграція 0006 (номер 0005 зайнято Фазою 5): пресет тривалості, ротація CTA й правило схвалення для брендів і тем, результат QC, CTA та UTM-посилання у варіанті, пам'ять завантаженого футажу.
- [x] Сценарій, озвучка й Sanity Gate за пресетом `short_40s` або `rewards_70s`. Детермінована ротація CTA 80/20.
- [x] Automated QC і схвалення `qc_pass`. Ролик із помилкою залишається в REVIEW_BUFFER з причиною та сповіщенням.
- [x] Відновлення при старті UI / daemon, автопоповнення планів без повторних завантажень, режим тиші, щоденний звіт і `/digest`.
- [x] Скрипти автозапуску Windows. Перевірено лише синтаксис, на робочій системі не запускались.
- [x] Workbench показує правила брендів і тем, бейджі QC та CTA, рядок Zero-Touch. Smoke-тест охоплює нові елементи.
- [ ] Живий тест власника: ролик `rewards_70s` на реальній темі, публікація п'ятого ролика з CTA, вечірній звіт, встановлення автозапуску. Інструкція в CLAUDE.md §5.4.

## Фаза 6 — Блок 6B. Фізична Android-ферма (ADB + scrcpy)
- [x] Міграція `0007_android_farm.sql` (номер `0006` зайнято Блоком 6A): таблиці `android_devices`, `account_device_bindings` і репозиторій `internal/db/devices.go` (+ `devices_state.go`) без змін у `registry.go`.
- [x] Адаптер `adapters/publisher/adb_android/` (`main.py`, `adb_client.py`, `ui_tree.py`, `flow_runner.py`) та редаговані профілі кроків `config/android_profiles/{tiktok,youtube,instagram}_default.json`.
- [x] Захист батареї й температури (`ANDROID_MIN_BATTERY_PCT=15`, `ANDROID_MAX_TEMP_C=43`), очищення `/sdcard/Movies/Farm/` + `MEDIA_SCANNER_SCAN_FILE`, Circuit Breaker (`logs/devices/*.png/.xml`, `ACTION_REQUIRED`) і калібрувальна дія `dump_ui`.
- [x] Go-оркестрація (`internal/devices/`), роутер публікацій (`manual_outbox` / `camoufox` / `adb_android`), `ADB_DEVICE_LOCKS[serial]`, опційний `scrcpy`, Telegram-алерти й `/devices`, CLI `factory devices scan|list|dump|screen` та `SKIP` у `factory doctor`.
- [x] Workbench вкладка **Devices**, вибір `adb_android` + пристрою + пакета в **Brands & Accounts**, smoke-тест усіх 7 вкладок у headless-браузері, `.env.example`, Gate 6B та версія `1.0.0-rc1`.
- [ ] Живий тест власника на фізичному Android-пристрої (USB Debugging, калібрування `factory devices dump`, перевірка `scrcpy` та першої публікації `draft`/`private`).

## W1 · Фундамент, доставка й QC
- [x] Один власник планувальника, перевірка збірки та міграції, кеш поза індексом Git.
- [x] Ручне підтвердження, дозвіл на повтор і скасування слота, ізоляція проксі, перевірка профілю перед завантаженням, явний допуск ADB.
- [x] Публічні KPI, контроль початку й фіналу, зависання та A/V, явне схвалення браку, перевірка органічних сценаріїв після редагування, маніфест рендера.
- [x] Локальна перевірка міграції копії з метриками, HTTP і CSRF, відкладене підтвердження в окремому процесі, FFmpeg і headless Workbench із Piper.
- [ ] На власних тестових акаунтах перевірити поточні селектори англомовних Studio, відповідність профілю і видимості, реальне повернення URL та відновлення сесій. Окремо перевірити калібрований Android і AMF на цільовому ПК.

## W2 · Редакція та донори
- [x] Синхронний рух і переходи FFmpeg, фонове аудіо з локальним підтвердженням прав і приглушенням під голос, облік шотів у транзакції рендера.
- [x] Три кадри на шот, відновлювана черга Vision, обмеження повторів, ізоляція брендів і атомарна пам’ять кутів.
- [x] Мовні перевірки до генерації, узгодження пресетів, маршрут донорів за активними підписками зі збереженням ручної черги.
- [ ] Перевірити на дозволеному матеріалі якість відбраковки у хмарній Vision, вимову, гучність, ритм переходів та утримання. Зовнішні сервіси й фактична доставка в локальний Gate не входять.

## W3 · Когортна аналітика, Shield і локальна економіка
- [x] Міграції `0010_observations.sql` і `0011_economics.sql`: когорти 2h/6h/24h/72h/7d/30d (`cohort_samples` із пріоритетом `owner`), незмінний `publication_snapshot`, проксі акаунта в `yt-dlp` та ізольований backoff при збої колектора.
- [x] Адаптивний `Shadowban Shield` (`SHADOWBAN_SUSPECTED` -> `COOLDOWN` проти медіани каналу, без хибних спрацювань на помилки колектора) і нормалізований 24h Feedback Loop.
- [x] Cloudflare Worker трекер у `scripts/tracker_worker/` (HMAC `/r/`, дедуплікований `/postback`, курсорний `/events`, тести `node --test`) + локальний синхронізатор `internal/tracker` із `SKIP` у `factory doctor`.
- [x] Облік токенів/вартості LLM (`llm_usage`, `LLM_MONTHLY_CAP_USD`, модель у ключі кешу), P&L/ROI та форми витрат/виплат/вимірів у Workbench **Analytics** (`economics.js`) і рядок економіки в `/digest`.
- [ ] Деплой Cloudflare Worker (`scripts/tracker_worker/`) на власному домені, налаштування `TRACKER_*` у `.env` і перевірка збору живих когортних метрик на бойових каналах.

## W4 · Паралельність, 24/7 автономність і захист
- [x] Міграція `0012_scale_warmup.sql`: знято ліміт 1 акаунт/бренд–платформа (`idx_publications_active_variant_account`), додано `runtime_state`, `stage_leases`, `meta_containers`.
- [x] Прибрано N+1 і повне читання історії в публікаторі (`ListDueAutoPublications`), введено незалежні stage-локи з heartbeat (`collect`, `produce`, `publish`), виправлено `GPU_LOCK` (ретраї LLM + `h264_amf`), `posting_window` після jitter та відкладене списання квоти тем.
- [x] Реалізовано Ramp-Up (`WARMING_UP`: 1/2 дні -> 1/день -> цільовий ліміт + автоперехід у `ACTIVE`), повний цикл Meta Graph API (`Create -> Status -> Publish`) у планувальнику та Android-гігієну (суворий UTF-8, перевірка активного профілю, 20-хв слот після перегріву/розряду).
- [x] Посилено `autostart_loop.ps1`/`install_autostart.ps1` (health-watchdog `/api/info`, збереження `AUTOPILOT_ENABLED`), розширено `diskguard` і `BACKUP_SYNC_CMD`, введено мінімальний env allowlist, перевірку `sender_id` у Telegram та критичні алерти (`backup`, `budget`, `collector`, `digest`) поза тихим режимом.
- [ ] Живий тест 24/7 на робочому ПК: встановлення `install_autostart.ps1`, перевірка зовнішньої синхронізації `BACKUP_SYNC_CMD`, прогрів реального акаунта `WARMING_UP` та публікація через Meta API.

## M2+ · Авто-інфоприводи ($0) і продакшн-якість
- [x] Міграція `0013_feeds.sql` та `internal/feeds/` (stdlib Go): 5 безкоштовних джерел (`gamerpower`, `steam_news`, `hackernews`, `reddit_json`, `google_trends_rss`), дедуплікація, створення чернеток тем, UI-картка у вкладці **Topics** (`feeds.js`, `/api/feeds`) і підключення в планувальник.
- [x] Опційні офіційні B-roll стоки **Pexels** і **Pixabay** у `adapters/ingestion/footage_scout/stocks.py` (`PEXELS_API_KEY`, `PIXABAY_API_KEY` у `.env.example`, `SKIP` у `factory doctor`).
- [x] Локальний **`kokoro-onnx`** на CPU для `en-US` із резервним Piper. Режим `auto` починає з Edge. Діагностика `tts:kokoro` перевіряє фактичний рушій під `--root`, пропускає відсутні ваги й попереджає про пошкоджені.
- [x] Опційні green-screen меми (`data/assets/memes/` + FFmpeg `colorkey`) і легкий CPU smart 9:16 кроп (`smart_crop.py` на `opencv-python-headless`) у `adapters/renderer/ffmpeg_stable_ts/multi_scene.py`.
- [x] Перевірено реальний офлайн-монтаж у `TestM2OfflineRender` на синтетичних кадрах через `h264_amf` та `libx264`. Дві сцени, 13 слів Kokoro, ASS, кроп обох об’єктів, поява й зникнення накладки, різниця тривалості доріжок 16 мс. Пошкоджена модель перемикається на Piper.
- [x] Тест декодує кожен кадр, перевіряє обидві грані об’єкта після кропу, появу накладки та видимість субтитрів. Накладка обмежена за висотою та винесена із зони караоке. Підсвітка враховує паузи між словами, а п’ятислівний залишок ділиться на 3+2.
- [x] Workbench пройшов окремі прогони з Piper і Kokoro на тимчасових БД. Перевірено повторний монтаж, рушій у маніфесті, точну кількість кадрів, QC та відтворення в плеєрі.
- [x] Тести Pexels/Pixabay перевіряють редиректи, приховування ключів і підписаних URL, атомарне завантаження та збереження чужих `.part`.
- [ ] За потреби підключити ваги Kokoro в робочому `tools/models/kokoro/` та перевірити Pexels/Pixabay із власними ключами й матеріалами бренду. Для локальної перевірки без активації див. [§ 5.10](CLAUDE.md#510-m2--авто-інфоприводи-0-стоки-b-roll-kokoro-cpu-та-монтаж).

## UI · Схема ферми (нодовий Workbench)
- [x] Адмінку з вкладками замінено живим полотном (`canvas_*.js`): ноди тем, стрічок, донорів, етапів, каналів, телефонів і аналітики з реального API, pan, zoom 40–180 %, перетягування зі збереженням у `localStorage`, дроти Безьє з анімацією від SSE та станів рядків, світла й темна теми.
- [x] Live-Інспектор 420px для кожної ноди (`inspector*.js`): процес, дії, журнал ноди, плеєр 9:16, черга каналу, керування телефоном. Допоміжні режими «Відео», «Аналітика», «Система» зберегли всі наявні дії API.
- [x] Додано `PUT /api/accounts/{id}/limits`, щоб змінювати ліміти вже створеного каналу. `internal/db/registry.go` без змін.
- [x] `tests/workbench_smoke.py` перевіряє геометрію нод і дротів, zoom, pan, drag, інспектор кожної ноди, живий рендер, телефон і канал, усі режими в обох темах на чотирьох розмірах екрана.
- [ ] Живий перегляд на робочій фермі з реальними каналами, підключеним телефоном та ввімкненим автопілотом.

## Стабілізація · граф, 6B, UI без дублів
- [x] Граф коду для аналізу впливу змін: GitNexus (`scripts/update_graph.ps1`, протокол у [§ 1.3](CLAUDE.md#13-інструменти-ші-агента-dev-оточення)). Аудит дублів і мертвого коду виконано до чистки UI.
- [x] 6B: тексти в `adb shell` екрануються, введення UTF-8 без подвоєння, аудиторія й активний профіль перечитуються з екрана, невідомий стан веде в `ACTION_REQUIRED`, апаратна пауза повертає слот у розклад. Гонку `approved` перевіряє тест із двома реальними процесами.
- [x] Ядро: старт UI називає збірку й міграцію та власника `scheduler.lock`, `NEEDS_HUMAN` має ті самі виходи, що й `ACTION_REQUIRED`, непідтримувана видимість одного слота не зупиняє решту.
- [x] UI: прибрано пояснювальні тексти, дубльовані кнопки, показники й списки, сирі статуси та ID. Єдина сітка 8px, ноди без перекриттів, дроти точно в центрах портів.
- [x] `tests/workbench_audit.py`: DOM-аудит щільної ферми (19 і 37 нод) при 1440×900 та 1280×800 у двох темах, знімки в `temp/ui_audit/`.
- [ ] Прогнати ADB-публікацію на справжньому телефоні: профілі кнопок відкалібровано лише на синтетичному екрані, `ALLOW_EXPERIMENTAL_ADB=false`.

## Етап 1 (F1 + M2) · Заборони, PO-token, крос-брендовий хеш, VAD і Overlays
- [ ] Зафіксувати Hard Architectural Bans у `CLAUDE.md` і `docs/future_phases.md` (постійна заборона AI-відео/важких моделей на 8 GB без CUDA, важкого voice cloning і зовнішніх оркестраторів).
- [ ] Міграція `migrations/0014_f1_content_upgrades.sql`: `topic_shots.dhash`/`phash` з частковими індексами, `brand_feeds.auto_draft` і медіа-перемикачі бренду (`vad_trim_enabled`, `music_enabled`, `memes_enabled`, `overlays_enabled`).
- [ ] Конфіг і allowlist `YTDLP_POT_PROVIDER_URL` (`bgutil` + graceful fallback), крос-брендова перцептуальна дедуплікація шотів (`Hamming <= 6`), Silero VAD ONNX CPU pause trim, `rembg` ONNX CPU overlays і OpenCV YuNet smart crop.

## Етап 2 (M3 + F2) · Монетизація, реплікація, BioPage і sing-box
- [x] Міграція `migrations/0015_m3_f2_monetize_scale.sql`: `variants.cta_rotate`/`cta_slot_counted`, `replication_rules`, `variant_replications`, `brand_offers`, `android_devices` (`proxy_env_key`, `wifi_proxy_host`, `wifi_proxy_port`).
- [x] Конфіг і валідація `SINGBOX_PATH`/`SINGBOX_BIND_HOST`/`SINGBOX_PORT_BASE` (`internal/config/singbox.go`), аліаси `TRACKER_API_URL`/`TRACKER_API_TOKEN` у `.env.example`.
- [x] QC-gated ротація CTA (`PolicyFor`, `saveCTA`, `CompleteVariantQC`), `Views`/`RPM` у `Economics`, репозиторії `replication.go`, `offers.go` і `devices_proxy.go`.
- [ ] Пайплайн реплікації хітів, BioPage + offers UI/API, інтеграція `sing-box` шлюзу та `factory doctor` (Phase 2B).

## Етап 3 (M4) · Масштаб 20+ каналів і 24/7 автономність
- [x] Міграція `migrations/0016_m4_scale_indexes_and_leases.sql`: композитні індекси черг публікацій/акаунтів/варіантів та індекс `idx_stage_leases_expires`.
- [x] Конфіг `AUTOPILOT_PERSIST` (`internal/config/growth.go`) та інспекція/відновлення лізів (`ListStageLeases`, `RecoverExpiredStageLeases` у `RecoverStartup`).
- [ ] Паралельні stage-воркери (`collect`, `produce`, `publish`), `replication.RunAuto` у планувальнику, збереження `AUTOPILOT_PERSIST` у UI/сервері та lifecycle `sing-box` шлюзу.
- [ ] Навантажувальна перевірка 20+ каналів і 24/7 автономності.

## Майбутні фази (орієнтир — не реалізувати до відкриття фази)
Детальні специфікації — у [`docs/future_phases.md`](docs/future_phases.md); читати лише при відкритті відповідної фази.
- Поза відкритим блоком залишаються Keep-Awake, LLM_MAX_RPM, B-roll, повний Triage, Visual Diversity Gate та спліт-скрін.
- **Поза поточним обсягом:** viral_score, top_winners.json, clone_brand, рецепти short_clean_vertical та no_speech_visual, смарт-кроп.
- Відкладено React `@xyflow/react` (схему ферми зроблено без нього), `remotion`, `whisperX`/`F5-TTS`, `stock_api` та `kenburns`.
- **Опційні апаратні доповнення поза V2 (опціонально):** керування живленням USB-хаба (`uhubctl`), розумні розетки, OpenWrt-роутер із `sing-box`/`Clash`.
