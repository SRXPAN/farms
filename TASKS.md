# TASKS.md — Дорожня карта та поточний статус

**Активна фаза:** Production Ready (Stages 0–3 / M1–M4 + 6A + 6B + Node Workbench завершено на `main`, схема БД `0016_m4_scale_indexes_and_leases.sql`) · 1.0.0

## Завершені етапи та підсистеми
- [x] **Фази 0–2 (Фундамент і MVP-конвеєр):** Go-ядро + `modernc.org/sqlite` (WAL, `BEGIN IMMEDIATE`, `factory.lock`, Job Objects), `yt-dlp`, `faster-whisper`, FFmpeg `9:16` (`h264_amf` / `libx264`), Content Sanity Gate, `ffprobe` валідатор, Drip-Feed, `manual_outbox`.
- [x] **Фаза 2.5 і 2.7 (Workbench & Topic-First Autopilot):** вбудований HTTP UI (`go:embed`, anti-CSRF/loopback), `footage_scout` (`PySceneDetect`), Gemini Vision + `topic_storyboard` із пам’яттю кутів, `edge-tts`/`piper`, `multi_scene` рендер.
- [x] **Фаза 3–5 (Обслуговування, Studio, Автономний цикл, Аналітика):** Disk Guard, `VACUUM INTO` бекапи, Telegram-бот, Camoufox YouTube/TikTok Studio, Drip-Feed календар, когорти, Shield, Feedback Loop, опційний Meta CLI.
- [x] **Фаза 6 (Блоки 6A & 6B):** пресети `short_40s` / `rewards_70s`, детермінована ротація CTA `80/20`, Automated QC, `RecoverStartup`, режим тиші й `/digest`, фізична Android-ферма (`adb_android`, захист батареї/температури, Circuit Breaker, `scrcpy`).
- [x] **W1–W4 та Етап 0 (Надійність, Редакція, Аналітика, 24/7):** єдиний `scheduler.lock`, штатний вихід із `ACTION_REQUIRED`/`NEEDS_HUMAN`, ізоляція проксі + pre-flight без витоку IP, публічні KPI, жорсткий QC (чорний старт/freeze/A/V), когорти `2h..30d`, адаптивний `Shadowban Shield`, `llm_usage` і P&L/RPM, незалежні stage-локи (`collect`, `produce`, `publish`) з heartbeat та crash-recovery, `WARMING_UP` Ramp-Up, повний Meta Graph цикл у планувальнику, `autostart_loop.ps1` watchdog.
- [x] **Етап 1 (F1 + M2+):** `Hard Architectural Bans` у `CLAUDE.md`, `0014_f1_content_upgrades.sql`, `internal/feeds/` (5 `$0` авто-джерел + `auto_draft`), Pexels/Pixabay B-roll, `kokoro-onnx` CPU TTS + Silero VAD, `rembg` overlays + `colorkey` меми, OpenCV YuNet smart crop, `YTDLP_POT_PROVIDER_URL`, крос-брендові `dhash`/`phash`.
- [x] **Етап 2 (M3 + F2):** `0015_m3_f2_monetize_scale.sql`, QC-gated CTA слоти, Cloudflare Worker трекер (`scripts/tracker_worker/`) + `internal/tracker`, авто-реплікація хітів (`internal/replication/`), генератор Bio-сторінок (`internal/biopage/` + `brand_offers`), `sing-box` Wi-Fi проксі шлюз (`internal/devices/proxy_gateway*.go`).
- [x] **Етап 3 (M4):** `0016_m4_scale_indexes_and_leases.sql`, знято обмеження 1 акаунт на пару бренд–платформа, `AUTOPILOT_PERSIST`, інспекція та відновлення stage-лізів, авто-реплікація у планувальнику, lifecycle `sing-box`.
- [x] **UI & Dev-стек:** живий нодовий канвас із Live-Інспектором 420px (`canvas_*.js`, `inspector*.js`), світла/темна теми, аудит геометрії (`workbench_smoke.py`, `workbench_audit.py`), `GitNexus` + `Serena` + `Playwright MCP` + `Repomix`, єдина гілка розробки `main`.

## Операційні перевірки власника (на цільових акаунтах і залізі)
- [ ] **Канали та Studio:** перевірити живий вхід у YouTube/TikTok Studio (`factory account login`), селектори публікації, фактичну видимість і відновлення сесій.
- [ ] **Фізичний Android (за потреби):** відкалібрувати профілі через `factory devices dump`, перевірити `scrcpy` і першу тестову публікацію (`ALLOW_EXPERIMENTAL_ADB=true`).
- [ ] **Зовнішній трекер і автозапуск (за потреби):** задеплоїти `scripts/tracker_worker/`, заповнити `TRACKER_*` / `PEXELS_API_KEY` / `PIXABAY_API_KEY` / `BACKUP_SYNC_CMD` у `.env`, запустити `scripts\install_autostart.ps1`.
- [ ] **Бойовий прогін:** прогнати `rewards_70s`, прогрів нового акаунта (`WARMING_UP`), вечірній `/digest` і перевірку якості хмарної Vision та озвучки на реальних темах.

## Архітектурні межі
- Детальний беклог поза активним скоупом — у [`docs/future_phases.md`](docs/future_phases.md).
- Суворі заборони зафіксовані в [`CLAUDE.md`](CLAUDE.md#hard-architectural-bans-заборонено-додавати): без локальної генерації AI-відео/картинок (`Flux`/`SDXL`/`ComfyUI`), без важкого voice cloning (`XTTS`/`F5-TTS`) і без зовнішніх оркестраторів (`n8n`/`Airflow`/`Temporal`).
