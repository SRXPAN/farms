# Налаштування: власник, джерело, застосування

[Правила й гейт](../../CLAUDE.md) · [Карта коду](index.md) · [Склад пакета](distribution.md) · [Беклог](../../TASKS.md#release-plan)

### 5.17. Класифікація параметрів

Таблиці нижче — єдиний опис параметрів `.env`. `TestSettingsSpec` (`internal/server/settings_spec_test.go`) звіряє їх зі зразком `.env.example`, `internal/config`, формами інтеграцій, Doctor і кодом, що читає значення. Новий параметр без рядка тут, зайве поле форми або рядок без споживача зупиняють тест. Справжній `.env` тест не відкриває.

- **Власник.** `ПК` — одне значення на встановлену копію. `акаунт` — належить конкретному каналу чи профілю платформи. `бренд*` та `акаунт*` — за змістом належить бренду чи акаунту, але сьогодні зберігається одне на весь ПК, тож кілька брендів ділять одне значення. Для Meta ядро дозволяє лише один канал на платформу.
- **Вид.** `секрет` — не показувати, не журналювати. `приватне` — адреса, шлях чи команда, які можуть видати людину або містити доступ. `відкрите` — без обмежень.
- **Де змінити.** `форма: …` — картка «Налаштування → Підключення» (`/api/integrations`). `API: …` — той самий запит приймає значення, але картка форми не показує. `файл` — лише редагування `.env`.
- **Перевірка.** Ім’я рядка Doctor. `формат` — дивиться тільки на наявність і вигляд значення. `мережа` — справді звертається до сервісу. `мережа у вікні` — Doctor дивиться на вигляд, а «Підключити», «Замінити» й «Перевірити» роблять один безплатний запит до сервісу.
- **Діє.** `одразу` — читається перед кожним запитом чи використанням, також роботою, що вже триває. `робота` — наступна дія з вікна або наступний цикл автопілота, розпочата робота закінчується зі старим значенням. `запуск` — потрібен перезапуск ядра.
- **Порожнє.** Що станеться, якщо значення стерти. `помилка` — вся конфігурація стає невалідною й нові роботи не починаються.

#### Модель, яка пише текст

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `LLM_PROVIDER` | ПК | відкрите | завжди | вибір: gemini, openai, lmstudio, ollama | форма: llm | `llm` мережа | робота | помилка | `internal/llm/client.go` PrimaryLLM |
| `LLM_BASE_URL` | ПК | приватне | ні | адреса сервера моделі | форма: llm | `llm` мережа | робота | адреса провайдера | `internal/llm/client.go` PrimaryLLM |
| `LLM_API_KEY` | ПК | секрет | для хмари | aistudio.google.com/apikey або кабінет провайдера | форма: llm | `llm` мережа | одразу | помилка для хмари | `internal/llm/client.go` PrimaryLLM |
| `LLM_MODEL` | ПК | відкрите | завжди | назва зі списку провайдера | форма: llm | `llm` мережа | робота | помилка | `internal/llm/client.go` PrimaryLLM |
| `LLM_ROUTING_MODE` | ПК | відкрите | ні | single або hybrid | форма: llm:local | `llm:local` мережа | робота | single | `internal/llm/client.go` LocalLLM |
| `LOCAL_LLM_BASE_URL` | ПК | приватне | для hybrid | адреса LM Studio | форма: llm:local | `llm:local` мережа | робота | http://localhost:1234/v1 | `internal/llm/client.go` LocalLLM |
| `LOCAL_LLM_MODEL` | ПК | відкрите | для hybrid | назва моделі в LM Studio | форма: llm:local | `llm:local` мережа | робота | у hybrid конфігурація невалідна | `internal/llm/client.go` LocalLLM |
| `LLM_PRICED_MODEL` | ПК | відкрите | для межі в USD | назва моделі, якої стосується ціна | файл | немає | робота | ціна невідома | `internal/llm/usage.go` |
| `LLM_INPUT_USD_PER_MILLION` | ПК | відкрите | для межі в USD | прайс провайдера | файл | немає | робота | ціна невідома | `internal/llm/usage.go` |
| `LLM_OUTPUT_USD_PER_MILLION` | ПК | відкрите | для межі в USD | прайс провайдера | файл | немає | робота | ціна невідома | `internal/llm/usage.go` |
| `LLM_MONTHLY_CAP_USD` | ПК | відкрите | ні | рішення власника | файл | немає | робота | межі в USD немає | `internal/llm/usage.go` |
| `LLM_DAILY_TOKEN_LIMIT` | ПК | відкрите | ні | рішення власника | файл | немає | робота | 500000 | `internal/llm/guard.go` |
| `LLM_VIDEO_TOKEN_LIMIT` | ПК | відкрите | ні | рішення власника | файл | немає | робота | 96000 | `internal/llm/guard.go` |
| `LLM_MAX_OUTPUT_TOKENS` | ПК | відкрите | ні | системне | файл | немає | робота | 8192 | `internal/llm/guard.go` |
| `LLM_BREAKER_FAILURES` | ПК | відкрите | ні | системне | файл | немає | робота | 4 | `internal/llm/guard.go` |

#### Матеріали й дослідження

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `PEXELS_API_KEY` | ПК | секрет | ні | pexels.com/api | форма: stocks:pexels | `stocks:pexels` мережа у вікні | робота | вимкнено | `internal/pipeline/topic_scout.go` |
| `PIXABAY_API_KEY` | ПК | секрет | ні | pixabay.com/api/docs | форма: stocks:pixabay | `stocks:pixabay` мережа у вікні | робота | вимкнено | `internal/pipeline/topic_scout.go` |
| `RESEARCH_PRIMARY` | бренд* | відкрите | ні | сайти першоджерел теми | форма: research | `research` формат | робота | вимкнено | `internal/pipeline/research.go` RESEARCH_ |
| `RESEARCH_NEWS` | бренд* | відкрите | ні | новинні сайти теми | форма: research | `research` формат | робота | вимкнено | `internal/pipeline/research.go` RESEARCH_ |
| `RESEARCH_DOMAINS` | бренд* | відкрите | ні | довідкові сайти теми | форма: research | `research` формат | робота | вимкнено | `internal/pipeline/research.go` RESEARCH_ |
| `RESEARCH_CONTACT` | ПК | секрет | для пошуку MediaWiki | пошта оператора, її бачить Wikimedia | форма: research | `research` формат | робота | вимкнено | `internal/pipeline/research.go` |
| `YTDLP_POT_PROVIDER_URL` | ПК | приватне | ні | локальний bgutil-ytdlp-pot-provider | форма: bgutil:pot | `bgutil:pot` мережа | робота | вимкнено | `internal/pipeline/stages_ingest.go` PotProviderURL |
| `INGEST_MAX_HEIGHT` | ПК | відкрите | ні | системне | файл | `config` формат | робота | 1080 | `internal/pipeline/stages_ingest.go` IngestMaxHeight |
| `INGEST_MAX_SOURCE_MINUTES` | ПК | відкрите | ні | значення в студії «Джерела» важливіше | файл | `config` формат | робота | 45 | `internal/pipeline/stages_ingest.go` IngestMaxSourceMinutes |

#### Голос, обладнання, монтаж

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `TTS_PROVIDER` | ПК | відкрите | ні | auto, edge, local. Рушій бренду в студії «Озвучка» важливіший | API: tts:kokoro | `tts:kokoro` запуск голосу | робота | auto | `internal/pipeline/studio.go` TTSProvider |
| `HARDWARE_DEVICE` | ПК | відкрите | завжди | визначає Doctor | API: gpu | `gpu` пристрій | робота | помилка | `internal/pipeline/bootstrap.go` HardwareDevice |
| `FFMPEG_ENCODER` | ПК | відкрите | ні | визначає Doctor | файл | `config` формат | робота | auto | `internal/pipeline/qc_retry.go` FFMPEGEncoder |
| `WHISPER_BACKEND` | ПК | відкрите | ні | системне | форма: whisper:vulkan | `whisper:vulkan` лише в повному Doctor | робота | faster_whisper | `internal/pipeline/stages_ingest.go` Whisper |
| `WHISPER_CPP_PATH` | ПК | приватне | для whisper.cpp | шлях після scripts/install_whisper_vulkan.ps1 | форма: whisper:vulkan | `whisper:vulkan` лише в повному Doctor | робота | tools/whisper-cpp | `internal/pipeline/stages_ingest.go` Whisper |
| `WHISPER_CPP_MODEL` | ПК | приватне | для whisper.cpp | шлях після scripts/install_whisper_vulkan.ps1 | форма: whisper:vulkan | `whisper:vulkan` лише в повному Doctor | робота | tools/models/whisper | `internal/pipeline/stages_ingest.go` Whisper |

#### Канали, платформи, реклама

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `PROXY_*` | акаунт | секрет | ні | постачальник проксі. Канал зберігає лише назву змінної | форма: проксі | перевірка виходу у вікні каналу | одразу | пряме підключення | `internal/publisher/adapter.go` Proxy |
| `META_ACCESS_TOKEN` | акаунт* | секрет | для Instagram і Threads через Meta | developers.facebook.com, застосунок власника | форма: meta:instagram, meta:threads | `meta:instagram` мережа у вікні | одразу | вимкнено | `internal/meta/client.go` |
| `IG_USER_ID` | акаунт* | приватне | для Instagram через Meta | Graph API, професійний акаунт | форма: meta:instagram | `meta:instagram` мережа у вікні | робота | вимкнено | `internal/meta/client.go` |
| `THREADS_USER_ID` | акаунт* | приватне | для Threads через Meta | Threads API | форма: meta:threads | `meta:threads` мережа у вікні | робота | вимкнено | `internal/meta/client.go` |
| `META_MEDIA_BASE_URL` | ПК | приватне | для публікації через Meta | власний HTTPS-хостинг файлів | форма: meta:instagram, meta:threads | `meta:instagram` мережа у вікні | робота | публікація через Meta не працює | `internal/publisher/meta_publish.go` |
| `TRACKER_ORIGIN` | ПК | приватне | ні | адреса власного Worker, scripts/tracker_worker | форма: tracker | `tracker` мережа у вікні | робота | вимкнено | `internal/tracker/tracker.go` |
| `TRACKER_PULL_TOKEN` | ПК | секрет | для трекера | випадкові 32–256 символів, те саме у Worker | форма: tracker | `tracker` мережа у вікні | одразу | вимкнено | `internal/tracker/tracker.go` |
| `TRACKER_SIGNING_SECRET` | ПК | секрет | для підписаних посилань | інші випадкові 32–256 символів, те саме у Worker | форма: tracker | `tracker` мережа у вікні | робота | посилання не підписуються | `internal/tracker/tracker.go` |
| `TRACKER_APPEND_CAPTION` | ПК | відкрите | ні | true або false | форма: tracker | `tracker` мережа у вікні | робота | false | `internal/tracker/tracker.go` |
| `TRACKER_API_URL` | ПК | приватне | ні | стара назва TRACKER_ORIGIN | файл | `tracker` формат | робота | TRACKER_ORIGIN | `internal/tracker/tracker.go` |
| `TRACKER_API_TOKEN` | ПК | секрет | ні | стара назва TRACKER_PULL_TOKEN | файл | `tracker` формат | одразу | TRACKER_PULL_TOKEN | `internal/tracker/tracker.go` |

#### Розклад і автопілот

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `AUTOPILOT_ENABLED` | ПК | відкрите | ні | перемикач у вікні важливіший | файл | `autopilot` формат | запуск | false | `internal/server/growth.go` Growth |
| `AUTOPILOT_PERSIST` | ПК | відкрите | ні | системне | файл | `autopilot` формат | запуск | true | `internal/server/growth.go` Persist |
| `AUTOPILOT_TICK_SEC` | ПК | відкрите | ні | системне | файл | `autopilot` формат | запуск | 300 | `internal/server/growth.go` Growth |
| `SHADOWBAN_MIN_VIEWS` | бренд* | відкрите | ні | значення в студії «Аналітика» важливіше | файл | `autopilot` формат | робота | 50 | `internal/analytics/collect.go` Growth |
| `ALLOCATOR_MODE` | ПК | відкрите | ні | вибір у студії «Аналітика» важливіший | файл | `config` формат | робота | auto | `internal/scheduler/scheduler_allocator.go` AllocatorMode |
| `JITTER_MIN_MINUTES` | ПК | відкрите | завжди | системне | файл | `config` формат | робота | помилка | `internal/pipeline/stages_publish.go` JitterMinMinutes |
| `JITTER_MAX_MINUTES` | ПК | відкрите | завжди | системне | файл | `config` формат | робота | помилка | `internal/pipeline/stages_publish.go` JitterMaxMinutes |

#### Телефони

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `ALLOW_EXPERIMENTAL_ADB` | ПК | відкрите | для публікації з телефону | після калібрування | файл | `config` формат | робота | false | `internal/publisher/adb.go` AndroidPublisher |
| `ADB_PATH` | ПК | приватне | ні | знаходить Doctor | форма: adb | `adb` запуск програми | робота | пошук у tools і PATH | `internal/devices/runner.go` |
| `SCRCPY_PATH` | ПК | приватне | ні | знаходить Doctor | форма: scrcpy | `scrcpy` запуск програми | робота | пошук у tools і PATH | `internal/devices/scrcpy.go` ToolAvailability |
| `ANDROID_MIN_BATTERY_PCT` | ПК | відкрите | ні | системне | файл | `config` формат | робота | 15 | `internal/devices/runner.go` Android |
| `ANDROID_MAX_TEMP_C` | ПК | відкрите | ні | системне | файл | `config` формат | робота | 43 | `internal/devices/runner.go` Android |
| `SINGBOX_PATH` | ПК | приватне | ні | знаходить Doctor | форма: singbox | `singbox` запуск програми | одразу | пошук у tools і PATH | `internal/server/maintenance_runtime.go` SingBox |
| `SINGBOX_BIND_HOST` | ПК | приватне | ні | адреса ПК у мережі телефонів | файл | `config` формат | запуск | 127.0.0.1 | `internal/devices/proxy_gateway.go` SingBox |
| `SINGBOX_PORT_BASE` | ПК | відкрите | ні | системне | файл | `config` формат | запуск | 18100 | `internal/devices/proxy_gateway.go` SingBox |

#### Сповіщення, копії, обслуговування

| Параметр | Власник | Вид | Потрібен | Як отримати | Де змінити | Перевірка | Діє | Порожнє | Споживач |
|---|---|---|---|---|---|---|---|---|---|
| `TELEGRAM_BOT_TOKEN` | ПК | секрет | ні | @BotFather | форма: telegram | `telegram` мережа | одразу | вимкнено | `internal/telegram/bot.go` TelegramBotToken |
| `TELEGRAM_CHAT_ID` | ПК | приватне | для Telegram | числовий ID приватного чату | форма: telegram | `telegram` мережа | одразу | вимкнено | `internal/telegram/bot.go` TelegramChatID |
| `TELEGRAM_ALLOWED_USER_IDS` | ПК | приватне | ні | числові ID людей | форма: telegram | `telegram` мережа | одразу | лише власник чату | `internal/telegram/bot.go` |
| `TELEGRAM_QUIET_MODE` | ПК | відкрите | ні | рішення власника | форма: telegram | `telegram` мережа | одразу | false | `internal/server/maintenance.go` Digest |
| `TELEGRAM_DIGEST_HOUR` | ПК | відкрите | ні | рішення власника | форма: telegram | `telegram` мережа | одразу | 21 | `internal/server/maintenance.go` Digest |
| `HEALTHCHECKS_CYCLE_URL` | ПК | секрет | ні | healthchecks.io або власний сервер | форма: healthchecks | `healthchecks` мережа у вікні | робота | вимкнено | `internal/healthchecks/ping.go` |
| `HEALTHCHECKS_BACKUP_URL` | ПК | секрет | ні | healthchecks.io або власний сервер | форма: healthchecks | `healthchecks` мережа у вікні | одразу | вимкнено | `internal/healthchecks/ping.go` |
| `BACKUP_KEEP_COUNT` | ПК | відкрите | ні | рішення власника | файл | `config` формат | одразу | 14 | `internal/server/maintenance.go` BackupKeepCount |
| `BACKUP_SYNC_CMD` | ПК | секрет | ні | довільна команда власника | форма: backup:sync | `backup:sync` формат | одразу | вимкнено | `internal/backup/sync.go` |
| `RESTIC_REPOSITORY` | ПК | секрет | для restic | тека, диск або сховище власника | форма: backup:restic | `backup:restic` формат | одразу | вимкнено | `internal/backup/sync.go` |
| `RESTIC_PASSWORD_FILE` | ПК | приватне | для restic | шлях до захищеного файла, не сам пароль | форма: backup:restic | `backup:restic` формат | одразу | вимкнено | `internal/backup/sync.go` |
| `OUTBOX_RETENTION_DAYS` | ПК | відкрите | ні | рішення власника | файл | `config` формат | одразу | 7 | `internal/diskguard/guard.go` OutboxRetentionDays |
| `DISK_MIN_FREE_GB` | ПК | відкрите | ні | рішення власника | API: disk | `disk` вимір | робота | 15 | `internal/diskguard/guard.go` DiskMinFreeGB |
| `HTTP_ADDR` | ПК | відкрите | завжди | системне. Програма Windows сама вибирає порт 8080–8099 | файл | `config` формат | запуск | помилка | `cmd/factory/cli_ui.go` HTTPAddr |

#### Службові змінні процесу

Їх виставляють Windows, програма або ядро. У `.env` і формах їх не має бути.

| Змінна | Хто задає | Споживач |
|---|---|---|
| `FRANKENSTEIN_ROOT` | розробник або адміністратор: інша тека ферми | `desktop/src-tauri/src/paths.rs` |
| `FACTORY_SHUTDOWN_TOKEN` | програма Windows, одноразовий секрет зупинки | `cmd/factory/cli_ui.go` |
| `FACTORY_EFFECTIVE_DEVICE` | запуск адаптера вручну. Ядро передає пристрій у запиті | `adapters/ingestion/faster_whisper/main.py` |
| `FACTORY_VIDEO_ENCODER` | запуск адаптера вручну. Ядро передає кодер у запиті | `adapters/renderer/ffmpeg_stable_ts/main.py` |
| `FACTORY_BACKUP_FILE` | ядро для команди копіювання | `scripts/backup_restic.ps1` |
| `FACTORY_BACKUP_DIR` | ядро для команди копіювання | `internal/backup/sync.go` |
| `FFMPEG_PATH`, `ANDROID_HOME`, `ANDROID_SDK_ROOT` | Windows, лише передаються адаптерам | `internal/toolchain/toolchain.go` |
| `UV_PYTHON_INSTALL_DIR`, `UV_CACHE_DIR`, `UV_OFFLINE` | ядро за теками tools | `internal/toolchain/toolchain.go` |
| `HF_HOME`, `HF_HUB_OFFLINE`, `TRANSFORMERS_OFFLINE` | ядро за теками tools | `internal/toolchain/toolchain.go` |
| `U2NET_HOME` | адаптер монтажу для своїх ваг | `adapters/renderer/ffmpeg_stable_ts/overlays.py` |
| `FRANKENSTEIN_RELEASE_KEY` | розробник: шлях до ключа підпису переліку компонентів, не сам ключ. У пакет не входить | `cmd/release/main.go` |

#### Порядок джерел

1. Змінна процесу Windows важливіша за все, **навіть порожня**. Форма показує таке поле закритим і пояснює причину.
2. Непорожнє значення з `.env`. Дублікати не об’єднуються, діє останній рядок.
3. Сховище ключів `.env.vault`. Рядок `КЛЮЧ=` без значення у `.env` його не ховає.
4. Типове значення з колонки «Порожнє».
5. Вибір бренду чи каналу в SQLite важливіший там, де про це сказано в колонці «Як отримати».

Решта коду користується `LookupSecret` або `Config.Value`, які враховують увесь порядок. Невідоме ім’я в `.env` нічого не змінює: Doctor (`check .env`) називає його й підказує схожий параметр. Перелік імен — `config.KnownKeys`, його звіряє той самий тест.

#### Сховище ключів

- Усі параметри виду `секрет` лежать у `.env.vault`: шифрує Windows (DPAPI) для облікового запису, який їх увів. Файл доступний лише йому та SYSTEM. Інший користувач, інший ПК або скинутий адміністратором пароль Windows його не відкриють, тоді ключі вводять знову.
- `.env.vault-service` з’являється лише після окремої згоди: копія для служби `FarmWorkbench` або автозапуску без входу. Її шифрує комп’ютер, а доступ обмежує список прав файла, тож адміністратор цього ПК зможе її прочитати. Діє рівно доти, доки власник її не вимкне.
- Перенесення старих відкритих ключів робить лише власник: «Перенести в сховище» або `factory secrets protect`. Спершу запис, потім читання з диска й порівняння кожного значення, лише тоді стирання рядків у `.env` та `.env.bak`. При збої `.env` лишається як був. Відкат: «Повернути у файл» або `factory secrets unprotect`.
- Копії, пакет, діагностика й відповіді API не містять жодного з трьох файлів. Після відновлення на іншому ПК ключі вводять заново.
- `factory secrets status | find --dir ТЕКА | protect | unprotect | service-on | service-off | start-over` друкує лише назви параметрів. `find` шукає значення ключів у файлах теки та повертає код 1, коли щось знайдено.

#### Введення, заміна, відкликання

- Порожнє секретне поле лишає старий ключ, відкрите — стирає значення. Видалення — лише дія «Від’єднати».
- Новий ключ перевіряється до запису. Неправильний, без прав або з чужою адресою не зберігається (`422`, `kept`), робоче підключення не змінюється. Коли сервіс недоступний, власник може зберегти без перевірки, і картка скаже про це.
- Відповіді сервісу: `ok | bad_key | permission | limit | network | setting`. `limit` означає, що ключ правильний.
- Після «Від’єднати» фонова робота не надсилає нових запитів зі старим ключем: клієнти моделі, Meta, трекера й Telegram читають його перед кожним запитом, пошук у стоках, що триває, зупиняється. Запит, який уже в дорозі, повернути не можна.
- Змінена адреса або акаунт зупиняє розпочату роботу з «підключення змінено»: новий ключ не йде на стару адресу.
- Один офіційний акаунт Meta обслуговує один канал кожної платформи (`db.ErrOfficialTaken`), тому відео іншого бренду туди не потрапить. Проксі має кожен канал свій.
