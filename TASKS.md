# Беклог ферми

Версія `1.0.0-rc6` на `main`. Остання міграція БД — `0022_tracker_settlement.sql`. Правила роботи — [CLAUDE.md](CLAUDE.md), код — [PROJECT_MAP.md](PROJECT_MAP.md).

**Це єдиний список робіт.** Хто закрив пункт, переносить його в «Зроблено» з хешем коміту в тому самому коміті. Нові знахідки додавай сюди, а не в окремі звіти. Аудити в `temp/` (gitignored) — архів, усе відкрите з них уже тут.

**Режим зараз:** ручне виробництво з перевіркою файла в Outbox. Автономна публікація та автоматичний GeoROI — після закриття P0 і перевірок на обладнанні.

## Зроблено

| Коміт | Що |
|---|---|
| `634d80f` | QC прив’язано до версії відео: правка сцени йде через ревізію, схвалення лише після нового QC. Відновлення не чіпає живі задачі й зайняті телефони (міжпроцесний тест). Дохід `pending` відокремлено від підтвердженого (`0022`). Пороги QC зі студії реально застосовуються (LUFS, freeze, A/V, тривалість). yt-dlp з Node-рантаймом, Doctor це перевіряє. Голоси Piper: en-GB Cori, de-DE Thorsten. |
| `65f50a9` | Онбординг Android-телефонів, авто-теми зі стрічок, один повтор ремонтованого QC. |
| `24c803b` | GeoROI: регіональні квоти, маршрути клонів, ручні замки в Workbench. |
| `c3ad2ff`, `33f3313`, `ba855cc` | Node Studio: 9 студій у три колонки, налаштування бренду (`0017`), тест вузла без зміни станів. |
| `c9e7186` | Правила реплікації в CLI та API, проксі телефону перед кожною ADB-публікацією, медіа з Outbox після чистки `temp/`, `official_api` для Meta. |

## Залишилося — код

### P0 · блокують автономну роботу
- [ ] **Видалення шоту ламає клони.** Клон ділить `file_path` з оригіналом, а `handleShotDelete` видаляє файли без підрахунку посилань. Потрібні облік споживачів і відкладене видалення за нуля. `internal/server/api_topics.go`, `internal/replication/shots.go`, `internal/db/topic_shots.go`.
- [ ] **Бан каналу відкочується сам.** Перенос SCHEDULED на інший акаунт падає на `UNIQUE(variant_id, account_id)` і rollback лишає акаунт ACTIVE. Розвести бан і перенос, спірні слоти — на перевірку, враховувати `geo_targets`. `internal/db/registry.go` (`SetAccountAction`, файл на стелі — логіку виносити окремо).
- [ ] **Meta ігнорує override видимості.** `--visibility private` для Meta-акаунта не блокує публічну відправку. Відхиляти до першої зовнішньої дії, перевіряти `RowsAffected` для EXPORTED. `internal/publisher/service.go`, `internal/db/meta_containers.go`.

### P1 · налаштування студій без ефекту
Критерій закриття — тест, що зміна поля змінює запит адаптера, промпт або рішення QC/Shield (повторний GET не рахується).
- [ ] Монтаж: `sub_font`, `sub_size`, `sub_color`, `sub_outline`, `sub_pos_pct`, `camera_motion`, `yunet_crop`, `duck_db`, `sfx_freq_pct`, `render_encoder` не доходять до `internal/pipeline/topic_render.go`.
- [ ] Сценарій: `tone_preset`, `custom_instruction`, `angle_strictness`, `pin_hook` не читає `internal/pipeline/topic_storyboard.go`.
- [ ] Кадри: `min_scene_sec`, `filter_black`, `vision_frames` ігнорує `adapters/ingestion/footage_scout`.
- [ ] Озвучка: `vad_keep_pause_ms`, `voice_lufs` не споживає `adapters/mutator/tts` і `multi_scene.py`.
- [ ] Аналітика: `shield_min_views` не впливає на `internal/analytics/collect.go`.
- [ ] Вимкнені активи (`.disabled.json`) не фільтрує `internal/audioassets` — вимкнений файл може потрапити в рендер.
- [ ] Блеклист `fr-FR` у студії повертає `en` (`internal/server/api_studio_u2.go`).
- [ ] Перед відправкою publisher перевіряє старе вікно HH:MM, а не тижневу сітку (`internal/publisher/service.go` проти `internal/orchestrator/schedule_hours.go`).
- [ ] PUT U3 перезаписує весь об’єкт: дві вкладки затирають одна одну. Потрібні ревізія або патч полів (`internal/db/studio_u3.go`).
- [ ] Масові Retry/Delete джерел діють на всю БД, а не на видимі ID (`internal/db/studio_u2.go`).
- [ ] Імпорт шоту підставляє 3000 мс при збої probe і записує clean без хешів (`api_studio_u2.go`).
- [ ] Студія каналу пропонує непідтримувані режими й ADB без пристрою (`web/js/studio_channel.js`).

### P1 · надійність
- [ ] Whisper: `items[i].ok=false` губить `INVALID_MEDIA`, помилка стає `TRANSIENT_ERROR` (`faster_whisper/main.py`, `internal/pipeline/stages_ingest.go`).
- [ ] Watchdog: сліпі зони під час запису stdin і після EOF stdout, `INFINITE` очікування (`internal/runner/runner.go`, `proc_windows.go`). Потрібен тест зависання.
- [ ] Помилки читання налаштувань маскуються дефолтами (`internal/pipeline/studio.go`, `api_studio_nodes.go`), перемикач автопілота може втратити запис.
- [ ] Автозапуск лише `AtLogOn`; watchdog вважає HTTP 200 здоров’ям і не знає реального порту (`scripts/install_autostart.ps1`, `autostart_loop.ps1`).
- [ ] Тихі блокування публікації (`Report.Blocked`) не доходять до сповіщень (`internal/scheduler/scheduler.go`).
- [ ] Прогрів: manual_outbox одразу ACTIVE, WARMING_UP без дати не виходить, graduation переводить сесію в NEEDS_LOGIN (`internal/orchestrator/warmup.go`).
- [ ] Реплікація: явне правило дає порожній GeoRoute і MUTATED без маршруту, варіант і CREATED у різних транзакціях, «48 год» насправді 72h (`internal/replication/auto.go`, `replication.go`).
- [ ] GeoROI: 70/20/10 рахує створені, а не опубліковані слоти; `fixed_cents` не віднімаються; змішані вікна доходу (`internal/allocator/`, `internal/db/geo_signals.go`).
- [ ] Bio-атрибуція не прив’язує `tracking_url` публікації (`internal/biopage/`).
- [ ] `go test -race` ніколи не проганявся — потрібен MinGW-w64 GCC.
- [ ] `TestM2OfflineRender` падає «cropped subject in frame 74» (`smart_crop.py`).

### Пілоти після P0
Кожен зберігає старий маршрут як резерв.
- [ ] PP-OCR (OpenCV zoo) у `footage_scout`: позначка «Можливі титри», без автовидалення. Приймання на 100 розмічених шотах.
- [ ] Облік походження кадрів (автор, умови, хеш, сцена) в експорт Outbox.
- [ ] Зовнішній heartbeat (healthchecks) для циклу планувальника й бекапу.
- [ ] restic через `BACKUP_SYNC_CMD` на інший носій, перевірене відновлення.
- [ ] toxiproxy-тест втрати відповіді: без подвійної публікації й доходу.
- [ ] Далі за вимірами: семантичні повтори тем (fastembed), рух кадру, whisper.cpp Vulkan, VMAF для пресетів кодера.

## Залишилося — перевірити на обладнанні (оператор)

- [ ] Перед першим запуском нового EXE — перевірена копія БД на іншому носії, відпрацювати міграції на копії.
- [ ] Вхід і відновлення сесій YouTube та TikTok Studio, один приватний ролик на платформу: правильний акаунт, ID, видимість, рестарт без дубля.
- [ ] Контрольний прогін `rewards_70s` з Vision, озвучкою та QC. Прогрів нового каналу й вечірній `/digest`.
- [ ] Перший план GeoROI звірити з виплатами, витратами, когортами 72 год. До того режим «Вручну».
- [ ] Android (за потреби): `factory devices dump`, `scrcpy`, тестова публікація після `ALLOW_EXPERIMENTAL_ADB=true`. Після відправки ADB чекає ручного URL.
- [ ] Зовнішні інтеграції за потреби: трекер, стоки, bgutil, синхронізація бекапів, автозапуск Windows після рестарту.
- [ ] Права на голоси й музику перед монетизацією (картки Lessac, Thorsten, Cori, Siwis, `data/assets/rights.json`).

## Відкладено

Ідеї без рішення про обсяг — [docs/future_phases.md](docs/future_phases.md). Звідти в цей список переносимо лише після рішення власника.
