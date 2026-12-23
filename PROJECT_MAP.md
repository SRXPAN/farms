# PROJECT_MAP.md — Жива карта модулів і контрактів

> **Примітка:** Секція між маркерами `<!-- AUTO:BEGIN -->` та `<!-- AUTO:END -->` генерується автоматично командою `factory map`. Ручні нотатки поза маркерами зберігаються.

<!-- AUTO:BEGIN -->
## Кореневі файли

| Шлях | Роль |
|---|---|
| `CLAUDE.md` | Конституція проєкту та архітектурні правила |
| `PROJECT_MAP.md` | Жива карта файлів, пакетів і контрактів (`factory map`) |
| `TASKS.md` | Поточний стан проєкту й відкриті перевірки |
| `.env.example` | Шаблон змінних середовища |
| `.gitignore` | Виключення секретів, кешів, бінарників і медіа |
| `go.mod` | Модуль Go та дозволені залежності |

## Go-пакети (`cmd/`, `internal/`)

| Пакет | Опис | Файли | Тести |
|---|---|---|---|
| `farms/cmd/factory` | Command factory is the Fast-Core Frankenstein Content Factory CLI entrypoint. | `cli_devices.go`, `cli_growth.go`, `cli_maintenance.go`, `cli_ops.go`, `cli_outbox.go`, `cli_publisher.go`, `cli_registry.go`, `cli_replication.go`, `cli_run.go`, `cli_source.go`, `cli_ui.go`, `main.go`, `ui_other.go`, `ui_start.go`, `ui_windows.go` | так |
| `farms/internal/allocator` | Package allocator plans regional posting quotas from measured profit and reach. | `budget.go`, `plan.go`, `score.go`, `service.go` | так |
| `farms/internal/analytics` | Package analytics collects bounded public snapshots via the managed ingestion adapter. | `collect.go` | так |
| `farms/internal/audioassets` | Package audioassets binds optional backing audio to local, explicit permissions. | `inventory.go`, `memes.go`, `overlays.go`, `rights.go` | так |
| `farms/internal/backup` | Package backup creates standalone SQLite snapshots from a live WAL database. | `backup.go`, `sync.go`, `sync_other.go`, `sync_windows.go` | так |
| `farms/internal/biopage` | Package biopage renders static, mobile-first bio link pages for brands. | `biopage.go`, `template.go` | так |
| `farms/internal/config` | Package config loads, validates, and redacts runtime configuration from .env files and process environment variables. | `android.go`, `config.go`, `digest.go`, `dotenv.go`, `growth.go`, `llm.go`, `pot.go`, `proxy.go`, `singbox.go` | так |
| `farms/internal/db` | Package db manages SQLite writer/reader pools, migrations, daemon locking, and atomic CAS state transitions. | `account_limits.go`, `calendar.go`, `canvas.go`, `claim.go`, `db.go`, `device_lock.go`, `devices.go`, `devices_proxy.go`, `devices_state.go`, `digest.go`, `economics.go`, `feeds.go`, `footage_memory.go`, `geo_ledger.go`, `geo_policy.go`, `geo_replication.go`, `geo_routes.go`, `geo_signals.go`, `growth.go`, `health.go`, `insights.go`, `lock_other.go`, `lock_windows.go`, `media_settings.go`, `meta_containers.go`, `metrics.go`, `migrate.go`, `monetization.go`, `offers.go`, `onboarding.go`, `ops.go`, `outbox.go`, `pipeline.go`, `pipeline_ops.go`, `publisher.go`, `publisher_due.go`, `qc_retry.go`, `quality.go`, `registry.go`, `replication.go`, `replication_rules.go`, `resolution.go`, `review.go`, `runtime_state.go`, `shot_hashes.go`, `sources.go`, `spend.go`, `stage_lock.go`, `startup.go`, `storyboard.go`, `studio_patch.go`, `studio_queries.go`, `studio_settings.go`, `studio_u2.go`, `studio_u3.go`, `subscriptions.go`, `topic_shots.go`, `topic_videos.go`, `topics.go`, `tracker.go`, `variant_packages.go`, `variants.go`, `views.go`, `vision.go` | так |
| `farms/internal/devices` | Package devices manages physical Android devices via ADB, exclusivity locks, and scrcpy. | `exit.go`, `provision.go`, `provision_gateway.go`, `proxy_apply.go`, `proxy_gateway.go`, `proxy_gateway_other.go`, `proxy_gateway_windows.go`, `runner.go`, `scrcpy.go`, `service.go`, `warmup.go` | так |
| `farms/internal/digest` | Package digest builds the daily farm report and delivers it once per local day. | `digest.go` | так |
| `farms/internal/diskguard` | Package diskguard enforces free space and removes expired factory artifacts. | `disk_other.go`, `disk_windows.go`, `guard.go`, `quotas.go`, `workspace.go` | так |
| `farms/internal/doctor` | Package doctor probes system binaries, environment configuration, GPU, LLM, disk space, and runtime directories before starting the factory. | `checks_adb.go`, `checks_bin.go`, `checks_ct2.go`, `checks_env.go`, `checks_llm.go`, `checks_tts.go`, `doctor.go`, `growth.go`, `recheck.go`, `report.go`, `telegram.go`, `yt_runtime.go` | так |
| `farms/internal/events` | Package events provides secret redaction, rotating structured logging, and the SQLite-backed PipelineEvent bus. | `bus.go`, `logger.go`, `redactor.go` | так |
| `farms/internal/feeds` | Package feeds polls free open-source news and trend APIs using Go stdlib only ($0 cost). | `feeds.go` | так |
| `farms/internal/llm` | Package llm renders prompts, routes text and vision requests, and manages rate limits, usage and validated response caching. | `cache.go`, `client.go`, `prompts.go`, `provider.go`, `reply.go`, `router.go`, `sanitize.go`, `transport.go`, `usage.go`, `vision.go` | так |
| `farms/internal/mapgen` | Package mapgen scans the repository and deterministically generates the auto-managed section of PROJECT_MAP.md between AUTO markers. | `mapgen.go`, `scan.go` | так |
| `farms/internal/meta` | Package meta provides explicit container operations. | `client.go` | так |
| `farms/internal/models` | Package models defines shared domain types, enums, and JSON IPC contracts used between the Go orchestrator and external adapters. | `contracts.go`, `states.go` | так |
| `farms/internal/monetize` | Package monetize holds the pure rules of paid and organic videos: duration presets, CTA rotation and UTM links. | `policy.go`, `utm.go` | так |
| `farms/internal/orchestrator` | Package orchestrator manages resource semaphore pools and lock ordering rules to prevent VRAM OOMs and deadlocks across concurrent workers. | `locks.go`, `schedule.go`, `schedule_hours.go`, `warmup.go` | так |
| `farms/internal/outbox` | Package outbox exports validated video variants into manual_outbox packages with strict secret-free metadata. | `export_due.go`, `outbox.go` | так |
| `farms/internal/pipeline` | Package pipeline coordinates topic and donor workflows from footage selection and transcription through rendering, quality checks and export. | `angle_memory.go`, `autopilot.go`, `bootstrap.go`, `editor.go`, `engine.go`, `footage_search.go`, `helpers.go`, `ingest_media.go`, `languages.go`, `locale_voices.go`, `manifest.go`, `qc_retry.go`, `scope.go`, `stage_qc.go`, `stages_fanout.go`, `stages_ingest.go`, `stages_publish.go`, `stages_render.go`, `studio.go`, `studio_voices.go`, `timeline.go`, `topic_render.go`, `topic_scout.go`, `topic_storyboard.go`, `topic_voice.go`, `video_plan.go`, `vision.go` | так |
| `farms/internal/publisher` | Package publisher drives isolated, explicitly requested Studio uploads. | `adapter.go`, `adb.go`, `meta_publish.go`, `publish.go`, `service.go` | так |
| `farms/internal/qc` | Package qc decides whether a rendered video may be published without a human looking at it. | `qc.go` | так |
| `farms/internal/recipes` | Package recipes loads declarative JSON processing recipes and computes brand re-fanout assignments. | `recipes.go` | так |
| `farms/internal/regions` | Package regions defines publishing markets independently of the languages available to TTS. | `regions.go` | так |
| `farms/internal/replication` | Package replication clones high-performing public topic videos across brands and languages. | `auto.go`, `format.go`, `replication.go`, `shots.go`, `translate.go` | так |
| `farms/internal/runner` | Package runner executes isolated external adapters inside OS process trees with watchdogs, 16 MB JSONL streaming, secret guards, and batch isolation. | `env.go`, `manifest.go`, `proc_other.go`, `proc_windows.go`, `runner.go`, `whisper.go` | так |
| `farms/internal/sanity` | Package sanity enforces the Content Sanity Gate for language matching, LLM refusal detection, stopword euphemisms, and speaking-rate duration bounds. | `loader.go`, `sanity.go` | так |
| `farms/internal/scheduler` | Package scheduler runs one bounded sequence at a time for the UI or headless daemon. | `scheduler.go`, `scheduler_allocator.go`, `scheduler_replication.go`, `scheduler_warmup.go` | так |
| `farms/internal/server` | Package server hosts the embedded loopback Workbench, streams live events and shares the scheduler with the headless daemon. | `api_allocator.go`, `api_canvas.go`, `api_dashboard.go`, `api_devices.go`, `api_devices_onboarding.go`, `api_diagnostics.go`, `api_economics.go`, `api_feeds.go`, `api_growth_f2.go`, `api_limits.go`, `api_outbox.go`, `api_pipeline.go`, `api_policy.go`, `api_publisher.go`, `api_registry.go`, `api_replication.go`, `api_storage.go`, `api_studio.go`, `api_studio_audio.go`, `api_studio_checks.go`, `api_studio_dist.go`, `api_studio_media.go`, `api_studio_nodes.go`, `api_studio_probe.go`, `api_studio_save.go`, `api_studio_u2.go`, `api_studio_u3.go`, `api_topics.go`, `api_workbench.go`, `build.go`, `capacity_other.go`, `capacity_windows.go`, `commands.go`, `events.go`, `gateway_live.go`, `growth.go`, `jobs.go`, `json_guard.go`, `maintenance.go`, `maintenance_runtime.go`, `media_fallback.go`, `previews.go`, `server.go`, `studio_artifacts.go`, `studio_mix.go` | так |
| `farms/internal/shield` | Package shield pauses publishing on consecutive low reach, without inferring the cause. | `shield.go` | так |
| `farms/internal/telegram` | Package telegram provides a single-chat Telegram Bot API client. | `alerts.go`, `bot.go` | так |
| `farms/internal/toolchain` | Package toolchain resolves bundled portable binaries under tools/, configures isolated subprocess environments, and auto-detects host hardware capabilities. | `detect.go`, `toolchain.go` | так |
| `farms/internal/tracker` | Package tracker signs individual CTA links and pulls an outbound-only D1 mirror. | `tracker.go`, `tracker_sync.go` | так |
| `farms/internal/triage` | Package triage classifies media donors by aspect ratio, cropdetect pillarboxing, duration, and speech density before heavy processing. | `triage.go` | так |
| `farms/internal/validator` | Package validator measures rendered videos with ffprobe and one full FFmpeg decoding pass. | `validator.go` | так |

## Контракти (`contracts/*.schema.json`)

| Файл | Title (`$id`) | Обов'язкові поля | Властивості |
|---|---|---|---|
| `contracts/adapter_manifest.schema.json` | AdapterManifest (`farms/contracts/adapter_manifest`) | `name`, `stage`, `runtime`, `gpu_required`, `entry_command`, `schema_version`, `min_tool_version`, `timeout_sec`, `idle_timeout_sec`, `supports_batch` | `entry_command`, `gpu_required`, `idle_timeout_sec`, `min_tool_version`, `name`, `runtime`, `schema_version`, `stage`, `supports_batch`, `timeout_sec` |
| `contracts/adapter_request.schema.json` | AdapterRequest (`farms/contracts/adapter_request`) | `job_id`, `stage`, `schema_version`, `workdir`, `payload`, `dry_run` | `brand_id`, `dry_run`, `items`, `job_id`, `payload`, `schema_version`, `stage`, `workdir` |
| `contracts/adapter_result.schema.json` | AdapterResult (`farms/contracts/adapter_result`) | `type`, `ok` | `data`, `error_code`, `error_reason`, `items`, `ok`, `type` |
| `contracts/pipeline_event.schema.json` | PipelineEvent (`farms/contracts/pipeline_event`) | `type`, `job_id`, `stage`, `status`, `progress_pct`, `step_label`, `timestamp` | `artifact_path`, `brand_id`, `entity_id`, `entity_type`, `item_id`, `job_id`, `node_id`, `progress_pct`, `stage`, `status`, `step_label`, `timestamp`, `type` |

## Міграції БД (`migrations/*.sql`)

| Файл | Опис |
|---|---|
| `migrations/0001_init.sql` | Initial Phase 1 core schema (8 tables, partial unique indexes, poller indexes) |
| `migrations/0002_topics.sql` | Phase 2.7 Topic-First Autopilot: topics, used-angle memory, reusable clean shot pool |
| `migrations/0003_publisher.sql` | Browser settings contain references only. Reuse profile_dir from 0001. |
| `migrations/0004_phase4_growth.sql` | Phase 4: optional topic generation, channel discovery, analytics and account health. |
| `migrations/0005_workbench.sql` | Phase 5 Workbench stores Studio visibility and explicit storyboard drafts. |
| `migrations/0006_passive_monetization.sql` | Phase 6A: duration presets, CTA rotation, automated QC and unattended operation. |
| `migrations/0007_android_farm.sql` | Phase 6B: physical Android farm via ADB, account-device bindings and telemetry. |
| `migrations/0008_delivery_qc.sql` | Rebuild the parent and dependent history inside the migration transaction. |
| `migrations/0009_editorial.sql` | One owner per canonical source. Sharing is opt-in on the borrowing topic. |
| `migrations/0010_observations.sql` | Public cohorts are tied to the actual time of an observation. Never backdate a late read. |
| `migrations/0011_economics.sql` | Local mirror, keyed by feed and upstream sequence. No credentials, partner order IDs or visitor data. |
| `migrations/0012_scale_warmup.sql` | W4: multi-account per brand/platform, persistent runtime state, independent stage leases, and Meta container state. |
| `migrations/0013_feeds.sql` | M2+: open-source $0 trend & news feeds per brand with deduplicated items and draft topic promotion. |
| `migrations/0014_f1_content_upgrades.sql` | F1+M2: cross-brand perceptual shot hashes, feed auto-draft policy, and VAD/overlay media toggles. |
| `migrations/0015_m3_f2_monetize_scale.sql` | M3+F2: QC-gated CTA slots, hit replication rules, brand offers for BioPage, and Android sing-box proxy fields. |
| `migrations/0016_m4_scale_indexes_and_leases.sql` | M4: composite scale indexes for 20+ channels, stage lease recovery indexes, and warmup ramp-up index. |
| `migrations/0017_node_studio.sql` | Node Studio: per-brand production settings and per-account weekly posting hours. |
| `migrations/0018_studio_u2.sql` | Wave U2: extended Node Studio production controls for Scout, Script, TTS and shot hook pinning. |
| `migrations/0019_studio_u3.sql` | Wave U3: extended Node Studio controls for Render (subtitles/camera/encoder), QC thresholds and Shadowban Shield. |
| `migrations/0020_geo_roi_allocator.sql` | GeoROI: regional publishing policies, per-channel locks, delivery targets and the allocation ledger. |
| `migrations/0021_zero_touch_onboarding.sql` | SQL-міграція |
| `migrations/0022_tracker_settlement.sql` | Pre-0022 imports discarded the partner's status. Preserve every event and |

## Рецепти обробки (`config/recipes/*.json`)

| Файл | ID рецепта | Тип донора |
|---|---|---|
| `config/recipes/long_talking_basic.json` | `long_talking_basic` | `long_talking` |
| `config/recipes/topic_autopilot.json` | `topic_autopilot` | `topic` |

## Адаптери (`adapters/**/adapter.json`)

| Назва | Етап | Runtime | GPU | Timeout / Idle (с) | Batch | Шлях |
|---|---|---|---|---|---|---|
| `faster-whisper` | `ingestion` | `uv-python` | true | 8100 / 120 | true | `adapters/ingestion/faster_whisper/adapter.json` |
| `footage-scout` | `ingestion` | `uv-python` | false | 2400 / 600 | false | `adapters/ingestion/footage_scout/adapter.json` |
| `yt-dlp` | `ingestion` | `uv-python` | false | 600 / 120 | false | `adapters/ingestion/yt_dlp/adapter.json` |
| `edge-tts` | `mutator` | `uv-python` | false | 300 / 120 | false | `adapters/mutator/tts/adapter.json` |
| `adb-android` | `publisher` | `uv-python` | false | 600 / 120 | false | `adapters/publisher/adb_android/adapter.json` |
| `camoufox-browser` | `publisher` | `uv-python` | false | 1800 / 120 | false | `adapters/publisher/camoufox_browser/adapter.json` |
| `ffmpeg-stable-ts` | `renderer` | `uv-python` | false | 600 / 120 | false | `adapters/renderer/ffmpeg_stable_ts/adapter.json` |
<!-- AUTO:END -->

## Запуск і перевірка

З кореня репозиторію запусти `start_factory.bat` або `.\bin\factory.exe ui`. Типова адреса — `http://127.0.0.1:8080`. Повторний запуск відкриє наявний Workbench для тієї самої БД й конфігурації. Якщо порт зайнято іншою програмою, сервер спробує до п’яти наступних портів. Явний `--addr` фіксує адресу, а `--addr 127.0.0.1:0` доручає вибір порту системі.

Поточні задачі ведемо в [TASKS.md](TASKS.md), правила роботи на `main` — у [CLAUDE.md](CLAUDE.md). Для перевірки в PowerShell потрібні встановлені середовища адаптерів. Команди зупиняються за ненульового коду виходу.

```powershell
$env:GOCACHE = Join-Path $PWD '.cache\go-build'
$env:GOMODCACHE = Join-Path $PWD '.cache\gomod'
$env:GOPATH = Join-Path $PWD '.cache\gopath'
$env:GOTOOLCHAIN = 'local'
$env:UV_OFFLINE = '1'
$env:PYTHONDONTWRITEBYTECODE = '1'

$unformatted = gofmt -l cmd internal migrations
if ($LASTEXITCODE -or $unformatted) { throw "gofmt $unformatted" }
go vet ./...
if ($LASTEXITCODE) { throw 'go vet' }
go test ./... -count=1
if ($LASTEXITCODE) { throw 'go test' }
.\tools\ruff\ruff.exe check adapters tests
if ($LASTEXITCODE) { throw 'ruff' }
foreach ($manifest in Get-ChildItem -Path 'adapters\*\*\adapter.json') {
    $python = Join-Path $manifest.DirectoryName '.venv\Scripts\python.exe'
    Push-Location $manifest.DirectoryName
    try {
        & $python -m pytest -q
        if ($LASTEXITCODE) { throw "pytest $manifest" }
    } finally { Pop-Location }
}
node --test
if ($LASTEXITCODE) { throw 'node --test' }
go build -o bin\factory.exe .\cmd\factory
if ($LASTEXITCODE) { throw 'go build' }
.\bin\factory.exe map
if ($LASTEXITCODE) { throw 'factory map' }
.\bin\factory.exe map --check
if ($LASTEXITCODE) { throw 'factory map --check' }
.\bin\factory.exe doctor --json
if ($LASTEXITCODE) { throw 'factory doctor' }
```

Після коміту перезбери `bin\factory.exe` з чистого дерева. У виводі `go version -m .\bin\factory.exe` перевір `vcs.revision` та `vcs.modified=false`. Онови граф через `.\scripts\update_graph.ps1`.

## Обслуговування

- `.\bin\factory.exe cleanup --dry-run` покаже, що може прибрати Disk Guard.
- `.\bin\factory.exe backup` створить резервну копію бази.
- `.\scripts\deploy_bio_pages.ps1 -DryRun` перевірить готові Bio-сторінки без публікації.
