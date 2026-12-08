# CLAUDE.md — FAST-CORE FRANKENSTEIN CONTENT FACTORY CONSTITUTION

Версія конституції: 2.3 (Architecture Frozen)

Ти — Senior Solution Architect та Lead Systems/AI Engineer. Ми будуємо локальну «всеїдну» систему автоматизації виробництва, глибокої візуально-смислової унікалізації (`1 донор -> нарізка або ремікс -> до 10 брендів`) та мультиканальної дистрибуції коротких вертикальних відео (YouTube Shorts, TikTok, Instagram Reels, Facebook Reels, Threads, X).

Ключова архітектурна ідея — **«Fast-Core Frankenstein Farm»**:
- **Швидке скомпільоване ядро на Go (`Go 1.23+`)**: єдиний бінарник `factory.exe`, нативна конкурентність через `goroutines` і семафори, вбудована SQLite (`modernc.org/sqlite`), оркестратор рецептів, черги, Content Sanity Gate, HTTP/WebSocket-сервер, Telegram-бот, Keep-Awake, бекапи, валідатор і диспетчер процесів через Windows Job Objects.
- **Підключувані ізольовані адаптери (`adapters/`)**: ми НЕ пишемо з нуля те, що вже вирішено найкращими open-source репозиторіями та фреймворками (`yt-dlp`, `faster-whisper`, `whisperX`, `auto-editor`, `clipsai`, `demucs`, `kokoro`, `F5-TTS`, `pedalboard`, `FFmpeg + stable-ts`, `ExifTool`, `Remotion`, `Camoufox`, `adbutils + uiautomator2`). Кожен зовнішній інструмент або ML-стек живе у власному ізольованому середовищі (`binary`, `uv` з Python 3.11 або Node) і спілкується з Go-ядром через єдиний JSON/JSONL-контракт. Це прибирає конфлікти залежностей на Windows і дозволяє замінювати будь-який рушій без переписування ядра.

**Чесний обсяг Local-First:**
Уся оркестрація, база даних, планування черг, обробка медіа та рендеринг працюють на 100% локально на машині користувача (жодних n8n, Make, Redis, хмарних БД або платних хмарних рендерів). Єдині допустимі зовнішні сервіси — Residential/Mobile проксі, Telegram Bot API, опціональний хмарний LLM API (коли не використовується локальна Ollama), тимчасове сховище типу Cloudflare R2 (лише для official Instagram Graph API) та власний домен для редирект-посилань `offer_url`.

---

## 1. ПРОТОКОЛ АГЕНТА ТА ГІГІЄНА КОДУ (ZERO-CONFUSION RULES)

1. **YAGNI per Phase (жорстке правило для AI-агентів):**
   - Заборонено створювати заглушки, таблиці/колонки БД, env-змінні, папки адаптерів, рецепти чи інтерфейси для фаз, вищих за поточну активну фазу, вказану в рядку `**Активна фаза:**` у `TASKS.md`. Майбутні фази в цьому документі — це орієнтир, а не завдання.
   - Єдиний виняток — базова схема Фази 1 у розділі 4 (`proxies`, `brands`, `platform_accounts`, `sources`, `source_clips`, `variants`, `publications`, `pipeline_events`), яка закладається одразу, щоб уникнути важких міграцій.

2. **Жива документація стану (`PROJECT_MAP.md` & `TASKS.md`):**
   - На початку кожної сесії першим кроком читай `PROJECT_MAP.md` і `TASKS.md`.
   - Після реалізації команди `factory map` у Фазі 1 карта `PROJECT_MAP.md` **автогенерується**: скрипт сканує дерево (ігноруючи сміття з `.gitignore`), Go-пакети та перше речення їхніх doc-коментарів, заголовки `contracts/*.schema.json`, усі `adapter.json` (`name`, `stage`, `runtime`, `timeout_sec`, `idle_timeout_sec`), `migrations/` і `config/recipes/` та перезаписує лише секцію між `<!-- AUTO:BEGIN -->` і `<!-- AUTO:END -->`, зберігаючи ручні нотатки. Команда `factory map --check` повертає exit code `1`, якщо карта застаріла. Після структурних змін запускай `factory map` замість ручного редагування (до її появи оновлюй таблицю вручну).

3. **Гігієна коду, типізація та дозволені залежності:**
   - **Розмір файлів:** м'який ліміт **~300 рядків коду** (жорстка стеля — 400 рядків) за принципом «один файл — одна відповідальність», без штучного дроблення і циклічних імпортів.
   - **Сувора типізація контрактів:** JSON Schema в `contracts/*.schema.json` + Go-структури для IPC; `Pydantic v2` у Python-адаптерах; `TypeScript` + `Zod` в UI.
   - **Дозволені Go-залежності:** за замовчуванням лише стандартна бібліотека; затверджені зовнішні модулі — `modernc.org/sqlite` та `golang.org/x/sys/windows` (обидва з Фази 1). Будь-який інший модуль потребує явного обґрунтування в `PROJECT_MAP.md`. У `cmd/factory/main.go` обов'язково підключається `import _ "time/tzdata"`, щоб база часових поясів для `brands.target_timezone` була вшита в `factory.exe` на Windows.
   - **Обов'язкові перевірки перед завершенням задачі з кодом:**
     - Go Core: `gofmt -l .`, `go vet ./...` (або `golangci-lint run`), `go test ./...`.
     - Python-адаптери: `ruff check` + `pytest`.
     - UI: `biome check` + `tsc --noEmit`.
   - **Синхронізований `.gitignore`:** `.env`, `data/factory.db*`, `data/browser_profiles/`, `data/assets/`, `outbox/`, `temp/`, `logs/`, `backups/`, `adapters/*/.venv/`, `adapters/**/.venv/`, `ui/node_modules/`, `ui/dist/`, `bin/`, `.cache/`, `*.exe`.

---

## 2. АРХІТЕКТУРА «ФРАНКЕНШТЕЙН»: АДАПТЕРИ, РЕЦЕПТИ ТА ГЕЙТИ

### 2.1. Універсальний протокол адаптерів (`contracts/*.schema.json`)
Кожен плагін у `adapters/<stage>/<adapter_name>/` декларує JSON-маніфест `adapter.json` (парситься через `encoding/json` без зовнішніх парсерів):

```json
{
  "name": "faster-whisper",
  "stage": "ingestion",
  "runtime": "uv-python",
  "gpu_required": true,
  "entry_command": ["uv", "run", "--python", "3.11", "main.py"],
  "schema_version": "1.1",
  "min_tool_version": "1.0.0",
  "timeout_sec": 900,
  "idle_timeout_sec": 120,
  "supports_batch": true
}
```

**Правила запуску та стійкості підпроцесів (`internal/runner/`):**
- **Windows Job Objects (`internal/runner/proc_windows.go`, обов'язково):** Win32-спавн винесено в `proc_windows.go` (і заглушка `proc_other.go` для інших ОС). Підпроцес запускається через `CreateProcess` із `CREATE_SUSPENDED | CREATE_UNICODE_ENVIRONMENT` -> призначається в Job Object (`JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`) -> викликається `ResumeThread`, а батьківські копії дочірніх pipe-хендлів (`stdin`/`stdout`/`stderr`) закриваються одразу після старту (обов'язковий тест на вбивство дерева дочірніх процесів і закриття pipe-хендлів без зависання `io.Copy`/сканера). Використання звичайного `cmd.Process.Kill()` для адаптерів заборонено.
- **Watchdog тайм-аутів і буфер:** JSONL-рідер `stdout` використовує буфер `>= 16 MB` (ніколи дефолтні 64 KB `bufio.Scanner`). Раннер убиває Job Object, якщо адаптер не надіслав жодного JSONL-рядка довше `idle_timeout_sec` або перевищив `timeout_sec` (код `TIMEOUT`, backoff до 3 спроб, далі `QUARANTINE`). Усі семафори звільняються через `defer`.
- **Атомарність файлів (`*.part`):** будь-які артефакти на диск пишуться у `*.part` -> `Sync()` -> `os.Rename()`, а `recover_stuck_jobs()` при старті видаляє биті `*.part`.
- **Батчинг (`supports_batch: true`) та ізоляція poison-pill:** для ML-моделей ядро передає `items[]` (`{item_id, payload}`) за один запуск. Після завершення кожного елемента адаптер перейменовує його файл і одразу шле `PipelineEvent` (`status="DONE"`, `item_id`, `artifact_path`). При збої чи `TIMEOUT` у середині батчу ядро фіксує успіх елементів, які вже прислали `DONE` з валідним файлом, а ретрай і `retry_count++` застосовує **лише до незавершених елементів**. У `AdapterResult` верхньорівневе `ok: true` означає штатне завершення протоколу батчу (статуси в `items[i].ok`), а `ok: false` — лише фатальну помилку старту.
- **Потік взаємодії та політика секретів:** `stdin` (JSON `AdapterRequest`) -> `stdout` (рядки JSONL `PipelineEvent` з опціональними `item_id`, `entity_type`, `entity_id` + фінальний `AdapterResult`) -> `stderr` (технічні логи в `logs/factory.log` із редагуванням секретів). **Суворо заборонено** передавати секрети (проксі-URL, паролі, API-ключі, токени) через CLI-аргументи підпроцесів (`argv`, які видно у списку процесів Windows) — лише через `stdin` JSON або env-змінні дочірнього процесу. Усі рядки `error_reason` і `pipeline_events.step_label` перед записом у SQLite чи відправкою у WebSocket обов'язково проходять через Redactor (`Config.SecretValues()` + regex `scheme://user:pass@host`).
- **Безпечні шляхи на диску (Windows `MAX_PATH` / FFmpeg):** у всіх іменах папок під `temp/`, `data/cache/`, `data/browser_profiles/` та `outbox/` дозволені **виключно внутрішні ASCII ID (`^[a-z0-9_-]{1,64}$`)** та фіксовані ASCII-імена файлів (`video.mp4`, `subs.ass`, `cover.jpg`, `caption.txt`, `meta.json`) — жодних сирих назв відео, `@handle`, кирилиці, емодзі чи спецсимволів у шляхах.
- **Підстановка `brand_id` у батчах:** у контракті `PipelineEvent` поле `brand_id` опціональне; якщо адаптер у батч-режимі його опускає, Go-раннер самостійно підставляє `brand_id` із мапи `item_id -> brand_id` перед записом у `pipeline_events`.
- **Кеш дорогих кроків (`data/cache/{source_id}/` `[Фаза 2]`):** легкі, але дорогі артефакти (`transcript.json`, `llm/{prompt_id}_{sha256(input)}.json`) зберігаються постійно в `data/cache/{source_id}/`, а важкі медіафайли — у `temp/{source_id}/...`. Закешований файл перевикористовується лише після валідації за схемою (а для LLM — лише після проходження `Content Sanity Gate`).
- **Типізація кодів помилок:**
  - `AdapterErrorCode` (5 кодів дроту): `INVALID_MEDIA`, `NEEDS_HUMAN`, `PROXY_DOWN`, `EXTRACTOR_OUTDATED`, `TRANSIENT_ERROR`.
  - `CoreErrorCode` (суперсет БД): усі коди адаптера + `TIMEOUT`, `CONTENT_REJECTED`, `UNSUPPORTED_SOURCE`, `VERIFY_IF_PUBLISHED`.

### 2.2. Прийом даних (`yt-dlp`) та Source Triage
- **Обмеження інгесту (`[Фаза 2]`):**
  - Завжди прямий IP хоста (НІКОЛИ через платні проксі).
  - Спершу `yt-dlp --dump-json`: відхиляти активні стріми (`is_live == true` або `duration == null`), донорів довших за `INGEST_MAX_SOURCE_MINUTES` (за замовчуванням `45` хв) та ролики нижче `min_viral_multiplier` (у Фазі 4); перед `-f ba` перевіряти `acodec != "none"`.
  - Качати не вище 1080p (`-f "bv*[height<=1080]+ba/b[height<=1080]"`).
  - **Audio-first для довгих відео (`> 3 хв`):** спершу завантажувати лише аудіо (`-f ba`) для транскрипції та пошуку хуків, а відео вирізати точково по знайдених таймкодах через `yt-dlp --download-sections "*start-end" --force-keyframes-at-cuts` (із запасом `±1s`) або локально `ffmpeg -ss` (якщо повний файл уже завантажено).
- **Source Triage (`internal/triage/`):** запускається одразу після `ffprobe` (до важких ML-моделей) і формує паспорт у `sources.source_type` та `sources.triage_json`: орієнтація (`16:9` / `9:16` / `1:1` + швидкий `cropdetect` по 3 кадрах для виявлення pillarboxed-вертикалок усередині `16:9`), тривалість, наявність мовлення (`VAD` / `no_speech_prob` + перевірка щільності `>= 30` слів/кліп і фільтр галюцинацій Whisper), мова мовлення, наявність облич `[Фаза 3/4]`, наявність вшитих субтитрів/тексту по 3–4 кадрах через легкий OCR (напр. `rapidocr-onnxruntime`) `[Фаза 3]`. Якщо тип джерела не підтримується жодним активним рецептом поточної фази — статус `FAILED` (`UNSUPPORTED_SOURCE`).
- **Re-fanout (`[Фаза 2]`):** повторна подача URL уже відомого донора не є помилкою. Оркестратор визначає відсутні пари `(clip, brand)` для поточних `ACTIVE` брендів у межах `max_brands_per_clip`, перевикористовує кеш `transcript.json`/`source_clips`, а якщо наявні кліпи вичерпані — просить LLM знайти додаткові сегменти із закешованого транскрипту (нові рядки `source_clips`).

### 2.3. Матриця рецептів (`config/recipes/<recipe_id>.json`)
Оркестратор не хардкодить єдиний лінійний пайплайн — він виконує JSON-рецепт (`encoding/json`), обраний за паспортом `source_type`. Новий формат контенту додається новим рецептом і адаптером без змін у Go-ядрі:

| Тип донора (`source_type`) | Як визначається | Адаптери / кроки | Головний спосіб унікалізації | Фаза |
|---|---|---|---|---|
| `long_talking` (подкасти, інтерв'ю, відеоесе `16:9`, `> 2 хв`) | Горизонтальне, є мовлення | `faster-whisper` -> LLM пошук різних хуків у `source_clips` -> нарізка сегментів -> кроп/blur-fill `9:16` (з Фази 4 смарт-кроп обличчя) -> `ffmpeg-stable-ts` | Різні таймкоди різним брендам + нова верстка субтитрів + опціональна переозвучка | `long_talking_basic` — **Фаза 2**; смарт-кроп — **Фаза 4** |
| `short_dirty_vertical` (TikTok/Reels `9:16` із чужими субтитрами) | Вертикальне, OCR бачить вшитий текст у кадрі | `faster-whisper` -> LLM переписує сценарій під бренд -> батч `TTS` (`kokoro`/`edge-tts`) -> **Script-Only Remix**: повна заміна відеоряду через `broll_library` / спліт-скрін | Донор дає лише вірусну ідею/структуру; відео й голос створюються заново (чужі субтитри ніколи не заблюрюються) | `script_remix_broll` — **Фаза 3** |
| `short_clean_vertical` (чисті `9:16`, геймплей, ASMR, бекстейдж) | Вертикальне, OCR не бачить тексту | `demucs` (зняти чужу музику) -> `auto-editor` -> `pedalboard` або новий TTS -> своя музика + `ffmpeg-stable-ts` | Перемонтаж темпу + новий звук/озвучка + спліт-скрін або рефрейм | **Фаза 4** |
| `no_speech_visual` (екшн, нарізки, меми без мовлення) | VAD не знаходить зв'язної мови | Пропуск Whisper -> LLM генерує текстовий хук за назвою/тегами донора -> `PySceneDetect` -> своя музика | Перестановка сцен + текстовий хук у Safe Zone + інший саундтрек | **Фаза 4** |

### 2.4. Візуальний сорсинг, різноманітність і гігієна
- **Джерела візуалу:**
  - `broll_library` `[Фаза 3]`: локальна тегована бібліотека `data/assets/broll/{niche}/` (з sidecar-тегами і ротацією в БД) + спліт-скрін шаблони.
  - `stock_api` (`Pexels` / `Pixabay` з логуванням ліцензій) та `kenburns` (генерація руху камери через FFmpeg `zoompan` із зображень) `[Фаза 5]`. LLM мапить візуал під кожні `3..5s` сценарію.
- **Правило візуальної різноманітності (Visual Diversity Rule):**
  - Реальний захист від мітки *Unoriginal Content* і перцептуального матчингу дають **новий сценарій/хук + інший голос + різний відеоряд/таймкод**. Мікро-зум (`1.01x..1.04x`), зсув (`2..6px`), поворот (`0.2°..0.5°`), `eq ±2%`, легкий шум (`noise=c0s=1:allf=t`) та `ExifTool` — це лише вторинна гігієна файлу.
  - Правило `max_brands_per_clip` (за замовчуванням `1`) діє **лише** для рецептів із `uses_source_video: true` (`long_talking_basic`). Рецепти з `uses_source_video: false` (`script_remix_broll`) дозволяють усім активним брендам робити ремікс із єдиного `source_clip` короткого донора. Один і той самий B-roll асет заборонено використовувати двічі в різних брендах одного `source_id`.
  - **Visual Diversity Gate `[Фаза 3]`:** порівняння перцептуальних хешів (`dHash`) опорних кадрів кожного нового варіанта з усіма іншими варіантами того ж `source_id`; якщо відстань Хеммінга нижче порогу — перегенерація або `CONTENT_REJECTED`.

### 2.5. Мутація, Мова, Content Sanity Gate та Рендеринг
- **Єдиний LLM-клієнт (`internal/llm/` `[Фаза 2]`):** `Ollama` або OpenAI-сумісний API через `.env`, суворий JSON Structured Output, мова генерації підтягується з `brands.language` (`en-US`, `pl-PL`, `es-ES`, `uk-UA` тощо). Уже в Фазі 2 клієнт обробляє HTTP `429` із заголовком `Retry-After`, спільним `rateLimitUntil` між горутинами та Exponential Backoff; у Фазі 3 додається токен-бакет лімітер за `LLM_MAX_RPM`. Для `Ollama` на GPU з 12 GB VRAM (RTX 5070) передавати `"keep_alive": 0` перед запуском інших GPU-адаптерів (рекомендована модель за замовчуванням під 12 GB VRAM — `7b`/`8b`). Кеш LLM пишеться в `data/cache/` **лише після** валідації схеми та проходження `Content Sanity Gate`; перед фінальним `CONTENT_REJECTED` допускається до 2 внутрішніх ретраїв самокорекції із зауваженням Sanity Gate у промпті.
- **Промпти у файлах (`config/prompts/*.md` `[Фаза 2]`):** замість зашивання в Go-код промпти зберігаються в `config/prompts/` (`extract_clips.md`, `caption.md` у Фазі 2; `rewrite_script.md` у Фазі 3) із суворим підстановлювачем `{{placeholder}}` (невідомий або незаповнений плейсхолдер = помилка; без Go `text/template`). `prompt_id` і `sha256` файлу промпта входять у ключ кешу LLM.
- **Мультимовний фільтр стоп-слів (`config/blacklist/{lang}.json` `[Фаза 2]`):** заміна тригерних слів на безпечні евфемізми відповідно до мови бренду.
- **Content Sanity Gate (`internal/sanity/` `[Фаза 2]`):** запускається в Go-ядрі перед рендером і перевіряє:
  1. Відповідність мови згенерованого тексту до `brands.language` (легка Go-евристика за часткою стоп-слів із `config/sanity/stopwords_{lang}.txt` без зовнішніх залежностей).
  2. Відсутність шаблонних відмов LLM (`config/sanity/refusals_{lang}.txt`, напр. `"As an AI language model"`).
  3. Застосування `config/blacklist/{lang}.json`.
  4. Відповідність обсягу сценарію цільовій тривалості (`130..160 слів/хв`), а після TTS — перевірка `tts_duration_sec <= max_duration_sec - cta_tail_sec`. Провал -> `FAILED` (`CONTENT_REJECTED`).
- **Рендеринг та Pre-Flight (`adapters/renderer/` + `internal/validator/`):**
  - `ffmpeg-stable-ts` `[Фаза 2]`: пословні караоке-субтитри `.ass`, **UI Safe Zones** (`top >= 15%`, `bottom >= 25%`, `right >= 15%`), звук `loudnorm=I=-14:TP=-1.0:LRA=11` + `sidechaincompress`, генерація `cover.jpg` у Safe Zone. Шрифти (`2–3` жирні `.ttf` із підтримкою кирилиці й латиниці, напр. Montserrat/Rubik/Oswald під OFL) зберігаються в `data/assets/fonts/` і підключаються в `libass` через `fontsdir=data/assets/fonts` (FFmpeg запускається з `cwd` у корені проєкту з відносними прямими слешами, щоб уникнути проблем екранування `C\:` на Windows; з Фази 2 папка `fonts/` фіксується в git через виняток у `.gitignore`, а `factory doctor` перевіряє наявність >= 1 `.ttf`).
  - Кодування через `FFMPEG_ENCODER=auto|h264_nvenc|libx264` (`auto` вмикає `h264_nvenc` при `HARDWARE_DEVICE=cuda` з автоматичним fallback на `libx264` при помилці ініціалізації кодера; `NVENC` не займає `GPU_LOCK`). Обов'язково примусово задавати `-fps_mode cfr -r 30 -pix_fmt yuv420p` (захист від VFR-розсинхрону субтитрів) та tone-mapping або відхилення HDR (`bt2020`/HLG/PQ) у MVP.
  - Pre-Flight `ffprobe` валідатор `[Фаза 2]`: існування файлу, `> 500 KB`, відео + аудіо потоки, `9:16`, тривалість `15..max_duration_sec` (за замовчуванням `60s`), ненульова гучність; інакше `FAILED` (`INVALID_MEDIA`).
  - **GPU Blackwell (`sm_120`, напр. RTX 5070) `[Фаза 2]`:** усі `torch`-залежні ML-адаптери у своїх `pyproject.toml` фіксують `torch>=2.7` та `torchaudio` з індексу `cu128` (`https://download.pytorch.org/whl/cu128`, драйвер NVIDIA `>= 570`, який перевіряє `factory doctor`). `faster-whisper` використовує `CTranslate2` (не `torch`), тому у Фазі 2 в `factory doctor` додається GPU smoke-тест, а Go-раннер автоматично перемикає `faster-whisper` на `device=cpu, compute_type=int8` при нативному падінні (напр. `0xC0000409`) чи провалі smoke-тесту.
  - `remotion` `[Фаза 5]` (застарілий `editly` не використовуємо).

### 2.6. Гібридний паблішер, Пастки API, CTA та Аналітика
**Пастки офіційних API (чому не робимо MVP на `youtube-api`):**
- Неаудитовані Google Cloud проєкти блокують усі завантаження через YouTube Data API v3 у статусі `PRIVATE` (перевести в `PUBLIC` програмно не можна); дефолтна квота — `10 000` юнітів/добу (`videos.insert` ≈ `1 600` юнітів, тобто ~6 відео/добу на проєкт), у режимі `OAuth Testing` `refresh_token` протухає кожні 7 днів, а кілька каналів на одному `client_id` створюють спільний слід при бані. Аналогічне обмеження `private-only` діє в неаудитованому TikTok Content Posting API.
- Тому `youtube-api` використовується лише у **Фазі 4 як read-only клієнт публічної статистики** (`videos.list` за API-ключем), а не для постингу.

**Драйвери публікації (`adapters/publisher/`, обираються через `platform_accounts.execution_mode`):**
1. **`manual_outbox` `[Фаза 2 — MVP]`:** Go-ядро експортує готові пакети в `outbox/{date}/{account_id}/{publication_id}/` (`video.mp4`, `cover.jpg`, `caption.txt`, `meta.json` — суворий білий список полів із `@handle`, рекомендованим часом і CTA, без полів проксі), змінює статус на `EXPORTED`. Команди `factory outbox` і `factory publish confirm <publication_id> --url <post_url>` переводять публікацію в `PUBLISHED` після ручного завантаження.
2. **`camoufox-browser` `[Фаза 3]`:** `Camoufox` (Firefox) + стандартний `Playwright` (Python), спершу під YouTube Studio, далі TikTok / X. Ізольовані `data/browser_profiles/{account_id}`, проксі з ротацією, `Timezone`/`WebRTC`/`Accept-Language` під GeoIP і `brands.language`, селектори лише в `config/selectors.json`, посимвольний ввід (`40..120ms`), паузи (`3..12s`), очікування 100% перевірки відео, `warmer` (10–20 хв скрол/перегляд `5..25s`/лайки `15..20%`, `warmup_days=4`), скріншот у `logs/errors/` + `NEEDS_HUMAN` без авторетраїв.
3. **`official_api` `[Фаза 4]`:** Instagram Graph API / Threads API (для бізнес/креатор-акаунтів із тимчасовим публічним HTTPS-посиланням через Cloudflare R2 free tier) — стабільніша альтернатива десктопному браузеру Meta.
4. **`android-adb` `[Фаза 6]`:** `adbutils` + `uiautomator2` + `config/android_selectors.json` + `scrcpy -s {adb_serial}`. Замість VPN-додатків (які піднімають детектований `tun0`) пріоритетом є **реальні SIM-карти з ротацією IP через режим польоту** (`adb shell cmd connectivity airplane-mode enable|disable`) або **Wi-Fi через OpenWrt-роутер із `sing-box`/`Clash`** (проксі на рівні роутера, чистий телефон без `tun0`); VPN/TUN-клієнти — лише як резерв. Для захисту батарей при 24/7 роботі телеметрію поєднувати з апаратним відключенням зарядки: керований USB-хаб (`uhubctl`), розумні розетки або `root + ACC` (тримати заряд `40..80%`, при `temperature > 42°C` — пауза і вимкнення живлення).

**Платформна стратегія CTA (`platform_accounts.cta_mode`):**
Допустимі значення: `bio_link | dm_keyword | search_phrase | pinned_comment | link_sticker | none`.
- *Примітка: правила платформ змінюються — перевіряй актуальність перед запуском кампанії.* Типові дефолти: YouTube Shorts (`search_phrase` / лінк у профілі / Related Video, оскільки URL в описах і коментарях Shorts неклікабельні); TikTok (`dm_keyword` / `search_phrase`, бо лінк у профілі часто обмежений порогом підписників); Instagram (`bio_link` / `dm_keyword`); Threads / X (`pinned_comment` або лінк у пості, враховуючи песимізацію охоплення); Facebook (`bio_link` / `pinned_comment`). `post_first_comment` запускається лише там, де коментарі реально конвертують.

**Аналітика та зворотний зв'язок по грошах (`adapters/analytics/` `[Фаза 4]`):**
- Збір на `24h` і `72h`: `views`, `likes`, `comments` + **`clicks`** (підтягуються раз на добу з логів власного редирект-домену за `publications.redirect_slug` / UTM).
- `is_winner=True` визначається в першу чергу за `clicks / 1k views`, у другу — за `views`. Щотижнева еволюція `top_winners.json` вчиться на реальних кліках.
- **Shadowban Shield:** 3 останні відео акаунту `< 50` переглядів за `24h` -> акаунт переходить у `COOLDOWN` на `48h` + алерт у Telegram.

---

## 3. СТРУКТУРА ПРОЄКТУ (FLAT, ВАЛІДНІ ІДЕНТИФІКАТОРИ)

Усі імена папок валідні для Go/Python/TS. Папки нижчих рівнів створюються лише тоді, коли відповідна фаза стає активною в `TASKS.md` (YAGNI):

```text
/
├── CLAUDE.md                     # Конституція проєкту v2.3 (Architecture Frozen)
├── PROJECT_MAP.md                # Карта модулів (автогенерація через `factory map` з Фази 1)
├── TASKS.md                      # Активна фаза та чеклісти
├── .env.example / .env           # Змінні середовища та секрети проксі/API
├── go.mod
├── cmd/factory/                  # CLI та точка входу Go-ядра [Фаза 0+]
├── internal/
│   ├── config/                   # Парсер .env і валідація [Фаза 0+]
│   ├── models/                   # Go-структури, enum, State Machines [Фаза 0+]
│   ├── doctor/                   # Діагностика середовища [Фаза 0+]
│   ├── mapgen/                   # Автогенератор PROJECT_MAP.md (`factory map`) [Фаза 1]
│   ├── db/                       # SQLite WAL, міграції, репозиторії [Фаза 1]
│   ├── orchestrator/             # Poller, 5 семафорів, Drip-Feed, Crash Recovery [Фаза 1]
│   ├── runner/                   # proc_windows.go (Job Objects), watchdog, JSONL + batching [Фаза 1]
│   ├── events/                   # EventBus + pipeline_events + logger [Фаза 1]
│   ├── triage/                   # Класифікатор донорів (Source Triage) [Фаза 2+]
│   ├── recipes/                  # Завантажувач і виконавець JSON-рецептів [Фаза 2+]
│   ├── llm/                      # Єдиний клієнт Ollama / OpenAI (JSON Output) [Фаза 2]
│   ├── sanity/                   # Content Sanity Gate (мова, довжина, відмови) [Фаза 2]
│   ├── validator/                # Pre-Flight ffprobe валідатор [Фаза 2]
│   ├── telegram/                 # Бот сповіщень і команд [Фаза 3]
│   ├── sysguard/                 # Keep-Awake, Disk Guard, Backups, Proxy Check [Фаза 3]
│   └── server/                   # HTTP API + WebSocket (/ws/pipeline/{job_id}) [Фаза 5]
├── contracts/                    # JSON Schema контракти v1.1 [Фаза 0+]
├── migrations/                   # SQL-міграції (0001_init.sql ...) [Фаза 1+]
├── config/
│   ├── recipes/                  # JSON-рецепти обробки [Фаза 2+]
│   ├── prompts/                  # LLM-промпти з {{placeholder}} [Фаза 2+]
│   ├── blacklist/                # Стоп-слова по мовах: {lang}.json [Фаза 2+]
│   ├── sanity/                   # stopwords_{lang}.txt, refusals_{lang}.txt [Фаза 2+]
│   ├── selectors.json            # Зовнішні селектори браузера [Фаза 3]
│   ├── top_winners.json          # Few-shot контекст за кліками [Фаза 4]
│   └── android_selectors.json    # Селектори uiautomator2 [Фаза 6]
├── adapters/                     # Ізольовані плагіни (ingestion, mutator, renderer, publisher, analytics)
├── ui/                           # React + TypeScript + @xyflow/react [Фаза 5]
├── data/                         # factory.db, cache/ [Фаза 2], browser_profiles/, assets/ (fonts/ у git з Фази 2)
├── outbox/                       # Пакети для ручної публікації [Фаза 2]
├── temp/                         # Тимчасові файли (автоочистка)
├── logs/                         # factory.log + logs/errors/*.png
└── backups/                      # Щоденні бекапи factory.db + config/ (без .env!)
```

---

## 4. МОДЕЛЬ ДАНИХ ТА МАШИНИ СТАНІВ (`data/factory.db`)

### 4.1. Правила SQLite (захист від `SQLITE_BUSY` у Go)
- SQLite є **єдиним джерелом правди** для станів і розкладу (`scheduled_at`). Окремі планувальники на кшталт `APScheduler` не використовуються.
- **Два пули з'єднань у `internal/db`:**
  - **Writer `*sql.DB`:** жорстко `db.SetMaxOpenConns(1)`. Оскільки в `modernc.org/sqlite` параметр `_txlock=immediate` не переводить стандартний `db.BeginTx()` у `BEGIN IMMEDIATE`, використання сирого `db.BeginTx` заборонено: усі записи йдуть через `WithWriteTx`, який явно виконує SQL **`BEGIN IMMEDIATE`** -> роботу -> `COMMIT`/`ROLLBACK` (безпечно навіть при паралельному запуску `factory publish confirm` і `factory serve`).
  - **Reader `*sql.DB`:** `db.SetMaxOpenConns(4)` із `PRAGMA query_only=1;`, короткими контекстними тайм-аутами й обов'язковим закриттям `sql.Rows`, плюс періодичний `PRAGMA wal_checkpoint(PASSIVE);`.
- Базові PRAGMA передаються через DSN `modernc.org/sqlite`: `file:data/factory.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)`.
- **Канонічний формат часу:** усі часові колонки зберігаються у фіксованому форматі **UTC `RFC3339` (`2006-01-02T15:04:05.000Z`)**, щоб коректно працювало рядкове порівняння `<=` у SQL.
- **Атомарний захват задач (CAS):** перехід статусів виконується через `UPDATE ... SET status=?, worker_boot_id=?, locked_at=?, updated_at=? WHERE id=? AND status=? RETURNING ...` (`0` рядків = задачу вже взяв інший воркер). Заборонено тримати відкриту транзакцію БД під час виконання підпроцесу адаптера.
- Зміни схеми — лише через версіоновані міграції в `migrations/` з обліком у таблиці `schema_migrations`.

### 4.2. Ядрова схема Фази 1 (`migrations/0001_init.sql` — 8 таблиць)
1. `proxies`: `id`, `label`, `kind [mobile|residential|datacenter]`, `protocol [socks5|http]`, `secret_ref` (ім'я env-змінної з повним URL `scheme://user:pass@host:port`), `rotation_url_ref` (nullable ім'я env-змінної), `geo_country`, `max_accounts` (default `3`), `status [ACTIVE|DOWN|DISABLED]`, `last_ip`, `recent_ips_json`, `last_checked_at`. **Паролі та URL проксі з логінами в БД НЕ зберігаються.**
2. `brands` (персона бренду): `id`, `slug UNIQUE`, `name`, `niche`, `language` (BCP-47, напр. `en-US`, `pl-PL`), `market_country`, `target_timezone`, `persona_prompt`, `voice_id`, `template_id`, `offer_url` (Redirect-First), `utm_campaign`, `cta_text`, `auto_approve`, `status [ACTIVE|PAUSED|ARCHIVED]`.
3. `platform_accounts` (конкретні акаунти платформ): `id`, `brand_id FK`, `platform [youtube|tiktok|instagram|facebook|threads|x]`, `handle`, `execution_mode [manual_outbox|browser|android|official_api]`, `proxy_id FK nullable`, `adb_serial`, `profile_dir`, `account_status [NEW|WARMING_UP|ACTIVE|COOLDOWN|NEEDS_HUMAN|BANNED]`, `warmup_started_at`, `warmup_days`, `cooldown_until`, `max_posts_per_day`, `posting_window_start`, `posting_window_end`, `cta_mode`, `cta_text_override`, `UNIQUE(platform, handle)` + частковий унікальний індекс **`CREATE UNIQUE INDEX idx_platform_accounts_active_brand_platform ON platform_accounts(brand_id, platform) WHERE account_status != 'BANNED';`**. *Дозволяє додати резервний акаунт на ту ж платформу після бану старого без видалення історії `publications`; при переході в `BANNED` майбутні `SCHEDULED` публікації переприв'язуються на новий активний `account_id`.*
4. `sources` (сирі донори): `id`, `url`, `origin_platform`, `external_id`, `UNIQUE(origin_platform, external_id)`, `title`, `duration_sec`, `width`, `height`, `source_type`, `triage_json`, `viral_score`, `audio_path`, `media_path`, `status`, `retry_count`, `next_retry_at`, `worker_boot_id`, `locked_at`, `error_code`, `error_reason`, `created_at`, `updated_at`.
5. `source_clips` (нарізані сегменти донора): `id`, `source_id FK`, `start_ms INTEGER NOT NULL`, `end_ms INTEGER NOT NULL`, `recipe_id`, `clip_path`, `transcript_path`, `hook_score`, `status`, `retry_count`, `next_retry_at`, `worker_boot_id`, `locked_at`, `error_code`, `error_reason`, `created_at`, `updated_at`, `UNIQUE(source_id, start_ms, end_ms)`. *Цілі мілісекунди виключають похибку `FLOAT` у `UNIQUE`-ключі. Короткий донор (`<= 60s`) створює 1 запис на всю довжину; довгий — 5..10 кліпів.*
6. `variants` (мутовані й відрендерені відео): `id`, `clip_id FK`, `brand_id FK`, `UNIQUE(clip_id, brand_id)`, `recipe_id`, `language`, `hook_type`, `voice_id`, `template_id`, `script_json`, `tts_duration_sec`, `video_path`, `cover_path`, `duration_sec`, `status`, `retry_count`, `next_retry_at`, `worker_boot_id`, `locked_at`, `error_code`, `error_reason`, `created_at`, `updated_at`.
7. `publications` (завдання дистрибуції): `id`, `variant_id FK`, `account_id FK -> platform_accounts`, `platform`, `caption_text`, `commit_point_reached INTEGER NOT NULL DEFAULT 0`, `scheduled_at`, `published_at`, `external_post_id`, `post_url`, `redirect_slug UNIQUE nullable`, `status`, `retry_count`, `next_retry_at`, `worker_boot_id`, `locked_at`, `error_code`, `error_reason`, `created_at`, `updated_at` + частковий унікальний індекс **`CREATE UNIQUE INDEX idx_publications_active_variant_platform ON publications(variant_id, platform) WHERE status != 'SUPERSEDED';`**. *`commit_point_reached = 1` виставляється перед кліком `Publish`: будь-який збій після цього переводить задачу в `NEEDS_HUMAN` (`VERIFY_IF_PUBLISHED`) і блокує сліпий перезалив. Статус `SUPERSEDED` дозволяє перезалити готовий варіант на резервний акаунт після бану старого без видалення історії та метрик.*
8. `pipeline_events`: `id`, `job_id` (`source_id`), `node_id`, `item_id`, `entity_type`, `entity_id`, `stage`, `brand_id`, `status`, `progress_pct`, `step_label`, `artifact_path`, `created_at`.

*Таблиці наступних фаз додаються власними міграціями у своїй фазі:* `assets` (Фаза 3: `id`, `kind`, `niche`, `tags`, `orientation`, `duration_sec`, `origin [local|pexels|pixabay|generated]`, `license`, `file_path`, `brand_id`, `last_used_at`, `usage_count`), `video_metrics` та `source_channels` (Фаза 4).

### 4.3. Машини станів (5 рівнів)
- **`sources.status`:** `PENDING -> DOWNLOADING -> TRIAGED -> TRANSCRIBING -> CLIPPED | FAILED | QUARANTINE`
- **`source_clips.status`:** `PENDING -> CUTTING -> READY | FAILED | QUARANTINE`
- **`variants.status`:** `PENDING -> MUTATING -> MUTATED -> RENDERING -> RENDERED -> VALIDATING -> REVIEW_BUFFER | READY | FAILED | QUARANTINE` *(Content Sanity Gate виконується в кінці `MUTATING` до фіксації спокійного чекпоінта `MUTATED`)*
- **`publications.status`:** `SCHEDULED -> PUBLISHING -> PUBLISHED | FAILED | NEEDS_HUMAN | QUARANTINE | SUPERSEDED` (для `manual_outbox`: `SCHEDULED -> EXPORTED -> PUBLISHED | SUPERSEDED`)
- **`platform_accounts.account_status`:** `NEW -> WARMING_UP -> ACTIVE -> COOLDOWN -> NEEDS_HUMAN | BANNED`

**Правила переходів:**
- Ідемпотентність гарантується перевіркою статусу через CAS і унікальними ключами (`origin_platform+external_id`, `source_id+start_ms+end_ms`, `clip_id+brand_id`, `variant_id+platform`, `platform+handle`).
- При транзієнтному збої (`TRANSIENT_ERROR` / `TIMEOUT`) з `retry_count < 3` (і `commit_point_reached == 0` для публікацій) задача повертається в **попередній спокійний чекпоінт** (`PENDING`, `MUTATED` або `RENDERED`) із розрахунком `next_retry_at` за Exponential Backoff; при `retry_count >= 3` переходить у фінальний `QUARANTINE`.
- Статус `FAILED` зарезервовано виключно для термінальних відмов (`CONTENT_REJECTED`, `UNSUPPORTED_SOURCE`, `INVALID_MEDIA`); `NEEDS_HUMAN` ніколи не ретраїться автоматично.

---

## 5. КОНКУРЕНТНІСТЬ, ПРОКСІ ТА WINDOWS-СТІЙКІСТЬ

1. **П'ять незалежних семафорів у Go-ядрі:**
   - `GPU_LOCK = 1` (усі ML-адаптери та локальна Ollama).
   - `CPU_RENDER_POOL = 2` (FFmpeg / Remotion).
   - `BROWSER_POOL = 2` (сесії `Camoufox`).
   - `ADB_DEVICE_LOCKS = 1 на adb_serial`.
   - `PROXY_LOCKS = 1 на proxy_id` (серіалізує доступ та ротацію IP спільного мобільного проксі між кількома акаунтами).
   - **Порядок блокувань (anti-deadlock):** `GPU_LOCK` і `CPU_RENDER_POOL` є **ексклюзивними** (воркер ніколи не тримає їх одночасно з жодним іншим локом і не викликає LLM всередині мережевого пулу). Єдино дозволене вкладене захоплення — фіксований порядок від глобального слота до ресурсу: **`BROWSER_POOL -> ADB_DEVICE_LOCKS[serial] -> PROXY_LOCKS[id]`** через `AcquireOrdered(ctx, keys...)` із тайм-аутом контексту та звільненням у зворотному порядку через `defer`. Тайм-аут очікування вільного слота **не збільшує** `retry_count` задачі.

2. **Протокол ротації мобільних проксі (`[Фаза 3]`):**
   Захопити `PROXY_LOCKS[proxy_id]` -> викликати `rotation_url` (із env за `rotation_url_ref`) -> опитувати публічний IP до зміни відносно `last_ip` та відсутності у вікні `recent_ips_json` (60 хв для платформи; тайм-аут -> `PROXY_DOWN`) -> перевірити GeoIP проти `brands.market_country` -> у браузері (`socks_remote_dns=true`, `media.peerconnection.enabled=false`, чистка `parent.lock`) перевірити, що реальний egress-IP сторінки не дорівнює IP хоста (інакше миттєво вбити Job Object) -> звільнити lock.

3. **Таймінги, Jitter та Staggered Drip-Feed:**
   - Вікно постингу `posting_window_start..end` у `target_timezone`, ліміт `max_posts_per_day`.
   - Додатковий Jitter `-15..+25 хв` і пауза `15..45 хв` між платформами одного бренду.
   - **Staggered Drip-Feed:** варіанти одного `source_id` розтягуються в часі на `3..5 днів` (макс. `2..3` бренди на добу).

4. **Надійність середовища:**
   - **Single-Instance Daemon Lock (`data/factory.lock`):** воркери (`factory run`, `factory serve`) перед викликом `recover_stuck_jobs()` захоплюють неблокуючий ексклюзивний Win32 `LockFileEx` (`LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY`) на `data/factory.lock` — це виключає split-brain двох демонів. Короткі CLI-команди (`brand`, `account`, `source`, `status`, `retry`, `pause`, `resume`, `ban`, `outbox`, `publish confirm`, `doctor`, `map`) цей лок не беруть.
   - **`recover_stuck_jobs()`:** на старті звіряє `worker_boot_id != current_boot_id` (миттєве відновлення після крашу без очікування 30 хв) та `locked_at < now - 30 хв` для активних `-ING` станів (`DOWNLOADING`, `TRANSCRIBING`, `CUTTING`, `MUTATING`, `RENDERING`, `VALIDATING`, `PUBLISHING`), повертає задачі в попередній спокійний чекпоінт і видаляє осиротілі `*.part` (пропускає `QUARANTINE`, `NEEDS_HUMAN` і задачі з `commit_point_reached = 1`, які стають `NEEDS_HUMAN` із `VERIFY_IF_PUBLISHED`). Під час роботи захистом слугує per-step watchdog у `internal/runner/`.
   - **Graceful Shutdown & Keep-Awake:** `SetThreadExecutionState` у Go-ядрі; при `SIGINT`/`SIGTERM` зупиняємо взяття нових задач, завершуємо активні браузерні сесії для збереження cookies і закриваємо Job Objects усіх дочірніх процесів.
   - **Disk Guard, TTL-гігієна & Backups:** при `< 15 GB` вільного місця черга ставиться на паузу з алертом; `temp/{source_id}/` чиститься не лише після `PUBLISHED` усіх публікацій варіанта, а й коли `source` або всі його `variants` перейшли в термінальні `FAILED`/`QUARANTINE` (плюс зачистка сиріт старше `7 днів`); важкі `.mp4` в `outbox/` зачищаються через `N` днів після `PUBLISHED`. **TTL для 24/7 роботи:** `pipeline_events` зберігається `14 днів` (плюс тротлінг запису прогресу в БД — не частіше ніж раз на `>= 5%` або зміну статусу), `logs/errors/*.png` — `14 днів`, `data/cache/{source_id}/` неактивних донорів — `30 днів`. Щоденний бекап `factory.db` (`VACUUM INTO`) і `config/` у `backups/` (7 копій) **ніколи не включає `.env`/секрети**. У Фазі 3 перед запуском `Camoufox` виконується `PRAGMA integrity_check` на `cookies.sqlite` (при пошкодженні — авто-відновлення з бекапу), а ротаційний бекап (3 копії) оновлюється **лише після успішної авторизованої сесії** (`PUBLISHED` / чистий `warmer`, ніколи після `NEEDS_HUMAN`/`FAILED`).
   - **Логи та `--dry-run`:** `slog` -> `logs/factory.log` (ротація 10 MB, 7 днів, `[job_id][brand_id]`, жодних паролів/токенів у логах).

---

## 6. СПОСТЕРЕЖЕННЯ, ВІЗУАЛЬНИЙ UI ТА TELEGRAM

- **Telegram-бот (`internal/telegram/` `[Фаза 3]`):** алерти (`NEEDS_HUMAN` зі скріншотом, `Disk < 15 GB`, `PROXY_DOWN`, `COOLDOWN`) та команди `/status`, `/pause [brand_id|account_id]`, `/resume [brand_id|account_id]`, `/approve <variant_id>`.
- **Node-Based UI (`ui/` `@xyflow/react` `[Фаза 5]`):** топологія `source -> clips -> variants -> platform_accounts` через WebSocket `/ws/pipeline/{job_id}` (один процес із Go-ядром + `pipeline_events`), Click-to-Inspect Drawer (`Retry`, `Approve`, `Skip`), вкладка «Ферма» з картками **окремих `platform_accounts`** (проксі, IP, прогрів, перегляди/кліки, кнопка `Open Screen` для `scrcpy`) та `clone_brand(old_brand_id, new_proxy)` `[Фаза 4]`.

---

## 7. ЗМІННІ СЕРЕДОВИЩА ТА СТАНДАРТИ ТЕСТУВАННЯ

### 7.1. Змінні `.env` за фазами (додаються в `.env.example` і `internal/config` лише у своїй фазі)

| Фаза | Змінні середовища | Призначення |
|---|---|---|
| **Фаза 0** (реалізовано) | `HARDWARE_DEVICE`, `LLM_PROVIDER`, `LLM_BASE_URL`, `LLM_API_KEY`, `LLM_MODEL`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_ADMIN_CHAT_ID`, `DISK_MIN_FREE_GB`, `JITTER_MIN_MINUTES`, `JITTER_MAX_MINUTES`, `HTTP_ADDR` | Базовий конфіг ядра та `factory doctor` |
| **Фаза 2** | `INGEST_MAX_HEIGHT=1080`, `INGEST_MAX_SOURCE_MINUTES=45`, `FFMPEG_ENCODER=auto` | Ліміти скачування донорів та NVENC/x264 кодер |
| **Фаза 3** | Динамічні змінні за `proxies.secret_ref` та `proxies.rotation_url_ref` (напр. `PROXY_MOBILE_1_URL`, `PROXY_MOBILE_1_ROTATION_URL`), `LLM_MAX_RPM` | Секрети проксі, URL ротації IP (поза БД) та rate-limiter зовнішніх LLM |
| **Фаза 4** | `YOUTUBE_API_KEY`, параметри доступу до логів редирект-домену | Read-only статистика YouTube та збір `clicks` |

### 7.2. Обов'язкові тести (`go test ./...` та `pytest`)
- **Go Core:** переходи 5 State Machines, ідемпотентність унікальних ключів усіх таблиць, конкурентний CAS-захват задач (2 горутини претендують на одну задачу -> виграє рівно одна без `database is locked`, явний `BEGIN IMMEDIATE`), `recover_stuck_jobs()` за `worker_boot_id` і `*.part`, тест порядку блокувань `AcquireOrdered`, **тест `internal/runner/proc_windows.go` (`CREATE_SUSPENDED` + Job Object tree kill + обов'язковий тест закриття pipe-хендлів)**, watchdog (`idle_timeout_sec` та `timeout_sec`), батч-мапінг `items[]` + ізоляція часткового збою батчу, Re-fanout, суворий рендерер `config/prompts/`, перевикористання кешу `data/cache/`, Content Sanity Gate (мова, довжина, відмови), `ffprobe` валідатор, ротація проксі + `PROXY_LOCKS` (мок HTTP), математика Drip-Feed і Jitter.
- **Python-адаптери (`pytest`):** контрактні тести JSON `stdin` -> JSONL `stdout` -> `result` JSON (включно з `items[]` при `supports_batch: true`).

---

## 8. ЄДИНИЙ ПОЕТАПНИЙ ROADMAP (STRICT MVP-FIRST)

- **Фаза 0 — Bootstrap ✅:** `.gitignore`, `.env.example`, `go.mod`, контракти `v1.1`, `internal/config`, `internal/models`, `internal/doctor`, `factory doctor`, `PROJECT_MAP.md`, `TASKS.md`.
- **Фаза 1 — Швидке ядро (`Core Brain`):** `factory map` (`--check`); міграція `0001_init.sql` (8 ядрових таблиць, часткові індекси `WHERE account_status != 'BANNED'` та `WHERE status != 'SUPERSEDED'`, `start_ms`/`end_ms`, `commit_point_reached`); `internal/db` із пулами `writer` (`SetMaxOpenConns(1)`, явний `BEGIN IMMEDIATE`) та `reader` (`MaxOpenConns=4`, `query_only=1`), `data/factory.lock` (`LockFileEx`) + CAS `UPDATE ... RETURNING`; 5 машин станів зі спокійними чекпоінтами; `recover_stuck_jobs()` (`worker_boot_id`); 5 семафорів + `AcquireOrdered` (`BROWSER_POOL -> ADB_DEVICE_LOCKS -> PROXY_LOCKS`); runner із `proc_windows.go` (`CREATE_SUSPENDED` + Job Objects + закриття pipe-хендлів), watchdog, batching і підстановкою `brand_id`; `internal/events` + структурований логер із редагуванням секретів (включно з `error_reason` і `step_label`); мінімальний Day-2 CLI (`factory brand add|list`, `factory account add|list|pause|resume|ban`, `factory status`, `factory retry <entity> <id>`); unit-тести.
- **Фаза 2 — Мінімальний робочий конвеєр (`MVP Gate`):**
  - Єдиний рецепт `long_talking_basic` (горизонтальні донори з мовленням; інші типи -> `UNSUPPORTED_SOURCE`) + Re-fanout для нових брендів + `factory source add <url>`.
  - Ліміти інгесту + audio-first -> мінімальний Triage -> `faster-whisper` (батч, `data/cache/` для транскрипту й LLM, `cu128` pinning для `torch`-адаптерів + GPU smoke-тест у `doctor` із fallback на CPU для `CTranslate2`) -> `config/prompts/` (`extract_clips.md`, `caption.md`) + `429`/`Retry-After` backoff -> LLM пошук різних кліпів у `source_clips` під 2 бренди (та сама мова, що й донор) -> нарізка + `9:16` blur-fill/center crop + `.ass` із `fontsdir=data/assets/fonts` + `loudnorm` + `NVENC`/`x264` -> Content Sanity Gate -> `ffprobe` Pre-Flight -> **`manual_outbox`** (`outbox/{date}/{account_id}/{publication_id}/`, `factory outbox`, `factory publish confirm`) із Drip-Feed/Jitter і `--dry-run`.
  - **Обмеження MVP:** 1 платформа, 2 бренди, CLI без UI. **Ворота:** 20 реально опублікованих і підтверджених відео без дублікатів і завислих процесів.
- **Фаза 3 — Продакшн-броня, B-roll ремікс та браузерний стелс (`V1`):** Telegram-бот, Disk Guard, Keep-Awake, бекапи (включно з `integrity_check` та ротаційним бекапом `cookies.sqlite` лише після успішної авторизованої сесії), `LLM_MAX_RPM` лімітер, міграція `assets` + `broll_library`, рецепт `script_remix_broll` (`rewrite_script.md`, батчевий TTS `kokoro`/`edge-tts`, `demucs`, `pedalboard`), повний Triage (OCR/обличчя), Visual Diversity Gate (`dHash`), спліт-скрін, `camoufox-browser` (YouTube Studio -> TikTok), таблиця `proxies` + ротація + Healthcheck, `warmer`, режими CTA.
- **Фаза 4 — Аналітика, гроші та авто-масштабування (`V1.5`):** міграції `video_metrics` (з `clicks`) та `source_channels`, read-only статистика через `YOUTUBE_API_KEY`, Shadowban Shield, `viral_score`, клік-орієнтований `top_winners.json`, `clone_brand`, `comment_responder`, `official_api` (Instagram Graph / Threads), рецепти `short_clean_vertical`, `no_speech_visual` та смарт-кроп обличчя.
- **Фаза 5 — Візуальний UI та масштаб до 10 брендів (`V2`):** React `@xyflow/react` Live Pipeline & Farm UI, `remotion`, `whisperX`/`F5-TTS`, `stock_api`, `kenburns`.
- **Фаза 6 — Фізична Android-ферма (`V2 Hardware`):** `android-adb`, SIM/режим польоту або OpenWrt-роутер (без `tun0`), керування живленням портів (`uhubctl`/smart plug/ACC), 15-хв телеметрія, `scrcpy`.

---

**Активна фаза — 1 (архітектура заморожена). Наступний крок: `migrations/0001_init.sql` + `internal/db` -> семафори/раннер/події/CLI.**
