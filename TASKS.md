# TASKS.md — Дорожня карта та прогрес задач

**Активна фаза:** 2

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
- [x] Реалізувати нарізку, `9:16` blur-fill/center crop, `-fps_mode cfr -r 30 -pix_fmt yuv420p`, `.ass` субтитри зі шрифтами з `data/assets/fonts/` (виняток у `.gitignore`, `fontsdir=data/assets/fonts`), `loudnorm`, `FFMPEG_ENCODER=auto` (`h264_nvenc` -> `libx264` fallback)
- [x] Реалізувати `Content Sanity Gate` (`internal/sanity/`, до 2 спроб самокорекції) та Pre-Flight `ffprobe` валідатор (`internal/validator/`)
- [x] Реалізувати `manual_outbox` (`outbox/{date}/{account_id}/{publication_id}/`, `factory outbox`, `factory publish confirm`), Drip-Feed/Jitter розклад та `--dry-run`
- **Ворота MVP:** 1 платформа, 2 бренди, CLI без UI; перехід до Фази 3 після **20 реально опублікованих і підтверджених відео** без дублікатів і завислих процесів.

## Майбутні фази (орієнтир — не реалізувати до відкриття фази)
- **Фаза 3 (V1 Armor & Automation):** Telegram-бот, Disk Guard, Keep-Awake, бекапи (включно з `integrity_check` та ротаційним бекапом `cookies.sqlite` лише після успішної сесії), `LLM_MAX_RPM` лімітер, `assets` + `broll_library`, `script_remix_broll` (`rewrite_script.md`, батчевий TTS, `demucs`, `pedalboard`), повний Triage (OCR/обличчя), Visual Diversity Gate, спліт-скрін, `camoufox-browser` (`socks_remote_dns`, anti-WebRTC, перевірка egress IP), `proxies` + ротація, `warmer`, режими CTA.
- **Фаза 4 (Analytics & Money):** `video_metrics` з `clicks`, read-only YouTube статистика, Shadowban Shield, `source_channels` + `viral_score`, клік-орієнтований `top_winners.json`, `clone_brand`, `comment_responder`, `official_api` (IG Graph / Threads), рецепти `short_clean_vertical`, `no_speech_visual`, смарт-кроп обличчя.
- **Фаза 5 (Visual UI & Scale to 10 Brands):** React `@xyflow/react` Live Pipeline & Farm UI, `remotion`, `whisperX`/`F5-TTS`, `stock_api`, `kenburns`.
- **Фаза 6 (Physical Android Farm):** `android-adb`, SIM/режим польоту або OpenWrt-роутер, керування живленням портів (`uhubctl`/smart plug/ACC), телеметрія, `scrcpy`.
