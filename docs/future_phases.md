# Майбутні фази 3–6 — детальні специфікації

> **YAGNI:** читати лише тоді, коли фаза стає активною в `TASKS.md`. До цього заборонено створювати під неї код, таблиці, env-змінні, папки адаптерів чи заглушки. Інваріанти ядра (раннер, SQLite, машини станів, локи) — у `CLAUDE.md`; тут лише те, що додає кожна фаза.

## Hard Architectural Bans (ЗАБОРОНЕНО ДОДАВАТИ)
- Локальна генерація AI-відео/важких зображень (`Flux`, `SDXL`, `Wan`, `Stable Diffusion`, `ComfyUI`) на Windows + AMD RX 6600 XT 8 GB без CUDA.
- Важкий локальний voice cloning (`XTTS`, `F5-TTS`, `Bark`, `Tortoise`) на CPU — лише `kokoro-onnx`, `edge-tts`, `piper`.
- Зовнішні оркестратори (`n8n`, `Airflow`, `Prefect`, `Temporal`) — єдиний оркестратор це Go-ядро + нодовий канвас.

---

## Фаза 2.7 — Topic-First Autopilot (Хвиля 3) — реалізовано, інваріанти в `CLAUDE.md` §2.6

Режим «тема -> ролик»: користувач вводить лише тему (`"GTA 6"`), ферма сама знаходить чисті вихідники, ріже й тегує плани, пише сценарій із кадрівкою, озвучує й монтує. Донорський `long_talking_basic` лишається паралельним режимом.

1. **Дані (`migrations/0002_topics.sql`, `internal/db/topics.go`):**
   - `topics` (`id`, `brand_id`, `query`, `search_modifiers`, `language`, `status`, `created_at`, `updated_at`);
   - `topic_angles` (`id`, `topic_id`, `angle_title`, `hook_summary`, `used_at`) — пам'ять уже знятих кутів, щоб не повторюватися;
   - `topic_shots` (`id`, `topic_id`, `source_url`, `file_path`, `thumb_path`, `duration_ms`, `visual_tags`, `is_clean`, `last_used_at`, `usage_count`) — пул чистих планів 2–5 с, що перевикористовуються з ротацією.
2. **`adapters/ingestion/footage_scout/`** (`uv-python`, через `internal/runner`): `yt-dlp ytsearchN:` із модифікаторами чистого футажу (`official trailer`, `gameplay no commentary`, `cinematic 4k`), ліміти тривалості й `<= 1080p`, без звуку (`-an`), відкидання перших/останніх 10–15 с, `PySceneDetect` -> плани 2–5 с у `data/assets/topics/{topic_slug}/shots/` (лише ASCII-імена), contact sheet (пронумерована сітка 9–16 кадрів) для економного Vision.
3. **Gemini Vision (`internal/llm/`):** multimodal-запит (зображення + JSON-відповідь) до OpenAI-сумісного endpoint Gemini; розмітка contact sheet `shot_id -> visual_tags, is_clean`; відбраковка вебкамер, чужих субтитрів, логотипів/водяних знаків. Хмарний виклик — без `GPU_LOCK`; ключ лише з `.env`.
4. **Сценарій і кадрівка:** `config/prompts/topic_storyboard.md` (тема + свіжа фактура + використані `topic_angles` + доступні чисті `topic_shots`) -> `script` + `scenes[{narration, shot_id, mood}]`; Content Sanity Gate (мова, відмови, blacklist, темп `130..160 слів/хв`).
5. **`adapters/mutator/tts/`:** `edge-tts` на старті (без навантаження на GPU) -> `.mp3/.wav` + word-level timestamps; після TTS — `tts_duration_sec <= max_duration_sec - cta_tail_sec`.
6. **Рендер `multi_scene`** (`adapters/renderer/ffmpeg_stable_ts/`): `audio_path` + `scenes[{shot_path, duration_ms}]` + word timestamps -> склейка планів строго під таймкоди голосу у `9:16` (легкий динамічний кроп/рух), караоке `.ass` у Safe Zones, `loudnorm` + опційна фонова музика (`sidechaincompress`), `h264_amf`/`libx264`, Pre-Flight `ffprobe`.
7. **Рецепт і UI:** `config/recipes/topic_autopilot.json`; вкладка **Topics** у Workbench: форма теми (тема, бренд, кількість роликів) -> `Scout Footage` / `Generate Video` -> галерея планів із бракуванням -> перегляд у Outbox & Preview.

Інваріанти ядра (раннер, `WithWriteTx`, ASCII-шляхи, секрети поза БД/логами/`meta.json`, `factory.lock`) діють без змін.

---

## Фаза 3 — Продакшн-броня, B-roll ремікс і браузерний стелс (`V1`)

### Рецепт `script_remix_broll` (донор `short_dirty_vertical`)
- **Як визначається:** вертикальне `9:16`, OCR бачить вшиті чужі субтитри/текст.
- **Кроки:** `faster-whisper` -> LLM переписує сценарій під бренд (`config/prompts/rewrite_script.md`) -> батчевий TTS (`kokoro` / `edge-tts`) -> **Script-Only Remix**: повна заміна відеоряду через `broll_library` / спліт-скрін. Донор дає лише вірусну ідею; відео й голос створюються заново (чужі субтитри ніколи не блюряться).
- `demucs` (зняти чужу музику), `pedalboard` (обробка голосу).
- Sanity Gate для сценарію: темп `130..160 слів/хв` від цільової тривалості, після TTS — `tts_duration_sec <= max_duration_sec - cta_tail_sec`, інакше `FAILED (CONTENT_REJECTED)`.
- `max_brands_per_clip` діє лише для рецептів з `uses_source_video: true`; рецепти з `uses_source_video: false` дозволяють усім активним брендам ремікс одного `source_clip`. Один B-roll асет заборонено використовувати двічі в різних брендах одного `source_id`.

### Повний Triage
- OCR вшитого тексту по 3–4 кадрах (`rapidocr-onnxruntime`), детекція облич (`[Фаза 3/4]`).

### Візуальний сорсинг і різноманітність
- `broll_library`: `data/assets/broll/{niche}/` із sidecar-тегами та ротацією в БД; шаблони спліт-скріну.
- Міграція `assets`: `id`, `kind`, `niche`, `tags`, `orientation`, `duration_sec`, `origin [local|pexels|pixabay|generated]`, `license`, `file_path`, `brand_id`, `last_used_at`, `usage_count`.
- **Visual Diversity Rule:** реальний захист від *Unoriginal Content* — новий сценарій/хук + інший голос + інший відеоряд/таймкод. Мікро-зум `1.01x..1.04x`, зсув `2..6px`, поворот `0.2°..0.5°`, `eq ±2%`, шум `noise=c0s=1:allf=t`, `ExifTool` — лише вторинна гігієна.
- **Visual Diversity Gate:** `dHash` опорних кадрів нового варіанта проти всіх варіантів того ж `source_id`; відстань Хеммінга нижче порогу -> перегенерація або `CONTENT_REJECTED`.

### LLM
- Токен-бакет лімітер `LLM_MAX_RPM` поверх наявного `429`/`Retry-After` backoff.

### Драйвер публікації `camoufox-browser`
- YouTube Studio і TikTok Studio реалізовані в Блоці 3B. Поточний контракт описано в §2.5 `CLAUDE.md`. Решта пунктів нижче лишається поза обсягом 3B.
- `warmer`: 10–20 хв скрол/перегляди `5..25 с`, лайки `15..20%`, `warmup_days=4`.
- Бекап `cookies.sqlite`: перед запуском `PRAGMA integrity_check` (при пошкодженні — відновлення з бекапу); ротаційний бекап (3 копії) — **лише після успішної авторизованої сесії** (`PUBLISHED` / чистий `warmer`, ніколи після `NEEDS_HUMAN`/`FAILED`).

### Проксі
- Таблиця `proxies` уже є в `0001_init.sql`; паролі й URL проксі в БД не зберігаються — лише `secret_ref`/`rotation_url_ref` (імена env-змінних, напр. `PROXY_MOBILE_1_URL`, `PROXY_MOBILE_1_ROTATION_URL`).
- **Протокол ротації:** захопити `PROXY_LOCKS[proxy_id]` -> викликати rotation URL -> опитувати публічний IP до зміни відносно `last_ip` і відсутності у вікні `recent_ips_json` (60 хв; тайм-аут -> `PROXY_DOWN`) -> перевірити GeoIP проти `brands.market_country` -> у браузері (`socks_remote_dns=true`, `media.peerconnection.enabled=false`, чистка `parent.lock`) перевірити, що egress-IP сторінки != IP хоста (інакше миттєво вбити Job Object) -> звільнити лок. Healthcheck проксі.
- Тест: ротація + `PROXY_LOCKS` з мок-HTTP.

### Режими CTA (`platform_accounts.cta_mode`)
`bio_link | dm_keyword | search_phrase | pinned_comment | link_sticker | none`. Правила платформ змінюються — перевіряти перед кампанією. Типові дефолти: YouTube Shorts — `search_phrase` / лінк у профілі (URL в описах Shorts неклікабельні); TikTok — `dm_keyword` / `search_phrase`; Instagram — `bio_link` / `dm_keyword`; Threads / X — `pinned_comment` або лінк у пості; Facebook — `bio_link` / `pinned_comment`. `post_first_comment` — лише там, де коментарі конвертують.

### Telegram-бот (`internal/telegram/`)
Поточна реалізація 3A та команди описані в `CLAUDE.md` §5.1. Поза блоком залишаються пауза, відновлення та скріншоти браузерних сесій.

### `internal/sysguard/` і демон `factory serve`
- **Keep-Awake:** `SetThreadExecutionState`.
- **Graceful Shutdown:** на `SIGINT`/`SIGTERM` не брати нових задач, завершити браузерні сесії (збереження cookies), закрити Job Objects.
- **Disk Guard:** при вільному місці `< DISK_MIN_FREE_GB` черга на паузу + алерт.
- **TTL-гігієна:** `temp/{source_id}/` чиститься після `PUBLISHED` усіх публікацій або коли source/всі variants у `FAILED`/`QUARANTINE` (+ сироти > 7 днів); важкі `.mp4` в `outbox/` — через N днів після `PUBLISHED`; `logs/errors/*.png` — 14 днів; `data/cache/{source_id}/` неактивних донорів — 30 днів.
- **Бекапи 3A** — щоденний `VACUUM INTO` для SQLite, типово 14 копій. Секрети з `.env` не копіювати.

### Чому не постимо через офіційні API (контекст для Фаз 3–4)
Неаудитовані Google Cloud проєкти завантажують через YouTube Data API v3 лише `PRIVATE`; квота `10 000` юнітів/добу (`videos.insert` ≈ `1 600`, ~6 відео/добу на проєкт); у режимі `OAuth Testing` `refresh_token` протухає кожні 7 днів; кілька каналів на одному `client_id` дають спільний слід при бані. Аналогічне `private-only` у неаудитованому TikTok Content Posting API. Тому `youtube-api` — лише read-only статистика у Фазі 4.

---

## Фаза 4 — Аналітика, гроші та авто-масштабування (`V1.5`)

Поточний обсяг 0.4.0-phase4 описано в CLAUDE.md §5.2. Нижче залишено перспективні розширення. Реалізований колектор використовує yt-dlp та publication_metrics, кліки вводяться вручну. Клієнт Meta приймає готовий HTTPS URL.

### Рецепти
| `source_type` | Як визначається | Кроки | Унікалізація |
|---|---|---|---|
| `short_clean_vertical` (геймплей, ASMR, бекстейдж) | вертикальне, OCR не бачить тексту | `demucs` -> `auto-editor` -> `pedalboard` або новий TTS -> своя музика + рендерер | перемонтаж темпу + новий звук + спліт-скрін/рефрейм |
| `no_speech_visual` (екшн, меми) | VAD не знаходить зв'язної мови | пропуск Whisper -> LLM хук за назвою/тегами -> `PySceneDetect` -> своя музика | перестановка сцен + текстовий хук у Safe Zone + інший саундтрек |
- Смарт-кроп облич для `long_talking`.

### Аналітика (`adapters/analytics/`)
- Збір на `24h` і `72h`: `views`, `likes`, `comments` + **`clicks`** (раз на добу з логів власного редирект-домену за `publications.redirect_slug` / UTM).
- `is_winner`: спершу `clicks / 1k views`, потім `views`; щотижнева еволюція `config/top_winners.json` (few-shot для LLM).
- **Shadowban Shield:** 3 останні відео акаунта `< 50` переглядів за `24h` -> `COOLDOWN` на `48h` + алерт.
- Read-only статистика YouTube за `YOUTUBE_API_KEY` (`videos.list`).
- Міграції `video_metrics` (з `clicks`) і `source_channels` (+ `viral_score`, `min_viral_multiplier` на інгесті).
- `clone_brand(old_brand_id, new_proxy)`, `comment_responder`.

### Драйвер `official_api`
Instagram Graph API / Threads API для бізнес/креатор-акаунтів; тимчасове публічне HTTPS-посилання через Cloudflare R2 (free tier).

---

## Фаза 5 — Workbench UI 2.0
Погоджений обсяг охоплює керування автопілотом, темами та каналами, аналітику, редактор кадрівки й календар публікацій. Модулі HTML, CSS і vanilla JS вбудовані в Go-бінарник. Деталі в CLAUDE.md §5.3 та TASKS.md.

### Відкладені ідеї масштабування
- `ui/`: React + TypeScript + `@xyflow/react` (наступник Workbench Фази 2.5): топологія `source -> clips -> variants -> platform_accounts` через WebSocket `/ws/pipeline/{job_id}` (той самий процес, що й Go-ядро, + `pipeline_events`), Click-to-Inspect Drawer (`Retry`, `Approve`, `Skip`), вкладка «Ферма» з картками `platform_accounts` (проксі, IP, прогрів, перегляди/кліки, `Open Screen` для `scrcpy`). Перевірки: `biome check` + `tsc --noEmit`; `Zod` для контрактів.
- `remotion` (застарілий `editly` не використовуємо), `whisperX` (`F5-TTS` — ЗАБОРОНЕНО ДОДАВАТИ назавжди, див. Hard Architectural Bans вище).
- `stock_api` (`Pexels` / `Pixabay` з логуванням ліцензій), `kenburns` (FFmpeg `zoompan` із зображень); LLM мапить візуал під кожні `3..5 с` сценарію.

---

## Фаза 6, Блок 6B — Фізична Android-ферма (`V2 Hardware`)
Блок 6A (пасивний режим і монетизація) реалізовано, опис у `CLAUDE.md` §5.4. Нижче лише обсяг 6B.

- Драйвер `android-adb`: `adbutils` + `uiautomator2` + `config/android_selectors.json` + `scrcpy -s {adb_serial}`; `ADB_DEVICE_LOCKS[serial]`.
- Мережа: пріоритет — реальні SIM із ротацією IP через режим польоту (`adb shell cmd connectivity airplane-mode enable|disable`) або Wi-Fi через OpenWrt-роутер із `sing-box`/`Clash` (проксі на рівні роутера, без детектованого `tun0`); VPN/TUN — лише резерв.
- Живлення 24/7: керований USB-хаб (`uhubctl`), розумні розетки або `root + ACC` (заряд `40..80%`, при `> 42°C` — пауза й вимкнення живлення); телеметрія кожні 15 хв.
