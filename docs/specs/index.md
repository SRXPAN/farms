# Карта коду, тестів і джерел правил

[Головна інструкція](../../CLAUDE.md) · [Беклог](../../TASKS.md) · [Модулі](../../PROJECT_MAP.md)

Усі специфікації є розділами [CLAUDE.md](../../CLAUDE.md) і спільні для Claude Code, Codex та Antigravity. [AGENTS.md](../../AGENTS.md) веде до головної інструкції. Єдиний беклог розташований у [TASKS.md](../../TASKS.md). Архівні звіти в `temp/` не визначають поточний стан.

## Робочі стандарти Frankenstein 1.0

Власник затвердив їх 29.12.2026. Застосовуй потрібну частину до поточного завдання. Саме ця редакція в репозиторії слугує інструкцією для агентів. Результати перевірок і чергу робіт ведемо в [єдиному беклозі](../../TASKS.md#release-plan).

| Стандарт | Коли застосовувати | Що показати на прийманні |
|---|---|---|
| [04 · Робота агентів](agent_protocol.md) | Кожне доручення | Межі, відповідальний, перевірки до й після на одній ревізії |
| [03 · Автономність](autonomy_contracts.md) | Відновлення, черга, кошти, інтеграції | Збережені результати, чинна згода, відсутність повторних дій |
| [01 · Дизайн і UX](visual_design.md) | Кожна зміна в Workbench | Дія над правильним об’єктом, реальний стан, безпечне повернення |
| [02 · Режисура](video_style.md) | Сценарій, монтаж, перевірка ролика | Готове відео зі звуком, доречні кадри та оцінка людиною |

Локальна ферма створює вертикальні відео для кількох брендів і керує їх розкладом, публікацією та аналітикою. Версію збірки показує `factory version`.

- **Ядро на Go (`go 1.23+`)** — єдиний `factory.exe`: SQLite (`modernc.org/sqlite`), оркестратор рецептів, черги, Content Sanity Gate, валідатор, диспетчер процесів (Windows Job Objects), локальний Workbench UI.
- **Ізольовані адаптери (`adapters/<stage>/<name>/`)** — не пишемо з нуля те, що вирішили open-source інструменти (`yt-dlp`, `faster-whisper`, FFmpeg/libass, `ExifTool`…). Кожен живе у власному середовищі (`binary` або `uv` + Python 3.11) і говорить із ядром лише через JSON/JSONL-контракт.
- **Local-First.** Оркестрація, черги, SQLite, медіа та рендер працюють локально. Зовнішні виклики залежать від обраних джерел, провайдерів, каналів публікації й інтеграцій. Локальні Piper та Kokoro працюють на CPU, `edge-tts` потребує мережі.
- **Режими продукту.** `topic_autopilot` створює відео за темою з Vision, пам’яттю сюжетів, озвучкою та монтажем за сценами (§2.6). `long_talking_basic` нарізає інтерв’ю й подкасти зі збереженням мови донора. Обидва рецепти використовують спільне ядро.
- **Залізо (Windows 10):** AMD Radeon RX 6600 XT -> `HARDWARE_DEVICE=auto` дає ML на CPU (`faster-whisper` CTranslate2 `cpu/int8`, локальні моделі в `tools/models/`), кодер `h264_amf` з fallback на `libx264`. NVIDIA — опціонально: `cuda` + `h264_nvenc` (`NVENC` не займає `GPU_LOCK`); для Blackwell (`sm_120`) `torch>=2.7` з індексу `cu128`, драйвер `>= 570` (перевіряє `factory doctor`).

| Розділ | Тема |
|---|---|
| [§2.2–§2.6](production.md) | Інгест, рецепти, LLM, рендер, публікація |
| [§3–§4](storage.md) | SQLite, стани, блокування, відновлення |
| [§5, §5.3, §5.12, §5.14](workbench.md) | Workbench, студії, Windows |
| [§5.1–§5.2, §5.4, §5.9](operations.md) | Бекапи, Telegram, автопілот, запуск |
| [§5.5–§5.6, §5.15–§5.16](delivery.md) | Android, QC, рішення за файлом, місії, паспорт каналу |
| [§5.7, §5.10](editorial.md) | Джерела, Vision, озвучка, монтаж, права |
| [§5.8, §5.11, §5.13](growth.md) | Когорти, Shield, облік, реплікація, GeoROI |
| [§5.17](settings.md) | Параметри `.env`: власник, джерело, застосування |
| [§5.18](distribution.md) | Склад пакета, мінімальний ПК, ліцензії |
| [§6](testing.md) | Обов’язкове покриття тестами |

### 0.2. Задача -> де дивитися
| Задача | Код | Спека | Тести |
|---|---|---|---|
| Стани, CAS, ретраї, відновлення | `internal/db/` (`claim.go`, `startup.go`, `stage_lock.go`), `internal/pipeline/bootstrap.go` | §3, §4 | `internal/db`, `internal/pipeline` |
| Протокол адаптерів | `internal/runner/`, `contracts/*.schema.json` | §2.1 | `internal/runner`, pytest адаптера |
| Інгест, тріаж, транскрипт | `adapters/ingestion/{yt_dlp,faster_whisper}`, `internal/triage/`, `internal/pipeline/stages_ingest.go` | §2.2 | pytest адаптера |
| LLM, промпти, Sanity | `internal/llm/`, `config/prompts/`, `internal/sanity/`, `config/{sanity,blacklist}/` | §2.4 | `internal/llm`, `internal/sanity` |
| Теми, Scout, Vision, сценарій | `internal/pipeline/topic_*.go`, `adapters/ingestion/footage_scout/`, `internal/feeds/` | §2.6, §5.7, §5.10 | `internal/pipeline`, pytest |
| Озвучка, вимова, подача | `internal/speech/`, `internal/drama/`, `internal/pipeline/{voice_*,topic_voice,languages}.go`, `adapters/mutator/tts/`, `tools/models/{piper,kokoro}` | §5.7, §5.10 | `internal/speech`, `internal/drama`, pytest `tts`, `tests/workbench_voice.py` |
| Монтаж, титри, донорський кадр | `adapters/renderer/ffmpeg_stable_ts/`, `internal/pipeline/{topic_render,caption_check,donor_frame}.go`, `internal/audioassets/` | §2.4, §5.10 | pytest рендера, `TestM2OfflineRender` |
| QC | `internal/qc/`, `internal/validator/`, `internal/pipeline/stage_qc.go` | §2.4, §5.6 | `internal/qc`, `internal/validator` |
| Рішення за готовим файлом | `internal/verdict/`, `internal/pipeline/{final_*,recheck,review_view}.go`, `internal/db/{video_decisions,delivery_gate}.go`, `adapters/renderer/ffmpeg_stable_ts/{finalcheck,shotmatch,soundmatch}.py`, `config/prompts/final_critic.md` | §5.16 | `internal/verdict`, `internal/pipeline`, `test_finalcheck.py`, `tests/editorial_pilot.py`, `tests/pilot_swap.py` |
| Публікація | `internal/publisher/`, `internal/outbox/`, `internal/meta/`, `adapters/publisher/camoufox_browser/` | §2.5, §5.6 | `internal/publisher`, pytest |
| Маскоти, вигляд сцен, графіка | `internal/mascots/`, `internal/staging/`, `internal/pipeline/{scene_show,stage_*}.go`, `config/mascots/`, `adapters/renderer/ffmpeg_stable_ts/{mascot,lipsync,polish,stage,host,cards,shapes}.py` | §5.10 | `internal/mascots`, `internal/staging`, `test_stage.py`, `TestM2OfflineRenderStage` |
| Хмарне малювання персонажа | `internal/cloudart/`, `internal/db/cloud_art*.go`, `internal/server/{cloud_art,api_cloud_art,api_cloud_agree}.go`, `web/js/art_order*.js`, `adapters/renderer/ffmpeg_stable_ts/{artcut,artset}.py` | §5.10 | `internal/cloudart`, `api_cloud_art_test.go`, `test_artset.py`, `tests/workbench_cloud_art.py`, `tests/cloud_library.py` |
| Бібліотека наборів ведучого й ілюстрацій | `internal/artpack/`, `internal/db/art_library.go`, `internal/pipeline/art_plan.go`, `internal/server/api_art.go`, `web/js/art_library.js`, `adapters/renderer/ffmpeg_stable_ts/art_layers.py`, `scripts/colab/` | §5.10 | `internal/artpack`, `api_art_test.go`, `test_colab.py`, `tests/colab_library.py`, `tests/workbench_library.py` |
| Android | `internal/devices/`, `adapters/publisher/adb_android/`, `config/android_profiles/`, `docs/NEW_PHONE_RUNBOOK.md` | §5.5 | `internal/devices` |
| Планувальник, автопілот, прогрів | `internal/scheduler/`, `internal/orchestrator/` | §5.2, §5.9 | `internal/scheduler`, `internal/orchestrator` |
| Аналітика, Shield, економіка | `internal/analytics/`, `internal/shield/`, `internal/tracker/`, `internal/db/economics.go`, `scripts/tracker_worker/` | §5.8 | Go + `node --test` |
| Порівняння форматів, ціна прийнятого | `internal/ab/`, `internal/db/{format_results,video_cost}.go`, `web/js/format_results.js` | §5.8 | `internal/ab`, `internal/db` |
| GeoROI, реплікація | `internal/allocator/`, `internal/regions/`, `internal/replication/`, `internal/db/geo_*.go` | §5.11, §5.13 | `internal/allocator`, `internal/replication` |
| Обслуговування, Telegram | `internal/diskguard/`, `internal/backup/`, `internal/telegram/`, `internal/digest/`, `internal/qr/`, `internal/server/{api_telegram,api_telegram_people,telegram_desk}.go`, `web/js/telegram{,_link}.js` | §5.1 | ці пакети, `api_telegram_test.go`, `tests/workbench_telegram.py` |
| Workbench UI | `internal/server/api_*.go`, `internal/server/web/{js,styles}/` | §5, §5.3, §5.12 | `tests/workbench_*.py`, `node --test` |
| Doctor, конфіг | `internal/doctor/`, `internal/config/`, `.env.example` | §5.17 | `internal/doctor`, `internal/config`, `settings_spec_test.go` |
| Ключі, підключення сервісів | `internal/vault/`, `internal/connect/`, `internal/config/{store,envfile,live}.go`, `internal/server/{api_integrations,api_connect,api_vault}.go`, `cmd/factory/cli_secrets.go`, `web/js/{connections_info,integrations_form,sys_integrations,sys_vault}.js` | §5.17 | `internal/config`, `api_integrations_test.go`, `tests/workbench_connections.py` |
| Склад пакета, базовий локальний шлях | `scripts/build_desktop.ps1`, `config/{tools,models}_manifest.json` | §5.18 | `tests/local_path.py` |
| Оновлення готовими версіями, відкат | `internal/update/`, `internal/server/{api_updates,quiet}.go`, `cmd/factory/cli_update.go`, `cmd/release/kit.go`, `desktop/src-tauri/src/release.rs`, `web/js/sys_updates.js` | §5.18 | `internal/update`, `api_updates_test.go`, `tests/update_{kit,release,window}.py`, `tests/updates_page.test.mjs` |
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
