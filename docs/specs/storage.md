# SQLite, стани, блокування, відновлення

[Правила й гейт](../../CLAUDE.md) · [Карта коду](index.md) · [§5.15, місії](delivery.md)

## 3. ДАНІ ТА МАШИНИ СТАНІВ (`data/factory.db`)

### 3.1. Правила SQLite
- SQLite — єдине джерело правди для станів і розкладу (`scheduled_at`); жодних окремих планувальників.
- **Writer:** `SetMaxOpenConns(1)`; сирий `db.BeginTx` заборонено — усі записи через `WithWriteTx` з явним `BEGIN IMMEDIATE`. **Reader:** `MaxOpenConns=4`, `PRAGMA query_only=1`, короткі тайм-аути, обов'язкове закриття `sql.Rows`; періодичний `wal_checkpoint(PASSIVE)`.
- DSN: `journal_mode(WAL)`, `foreign_keys(1)`, `busy_timeout(10000)`.
- Час — лише UTC `2006-01-02T15:04:05.000Z` (рядкове порівняння в SQL).
- **CAS-захват:** `UPDATE ... SET status=?, worker_boot_id=?, locked_at=? WHERE id=? AND status=? RETURNING ...`; відкрита транзакція під час роботи адаптера заборонена.
- Зміни схеми — лише версіоновані міграції (`schema_migrations`). Таблиці наступних фаз додаються міграціями своєї фази.

Початкові обмеження до міграції `0012` наведено для перевірки сумісності. Від `0012` два часткові індекси замінено на унікальний `(variant_id, account_id) WHERE status != 'SUPERSEDED'`. Бренд може мати кілька акаунтів на платформі. Решта правил чинні. Див. [§5.9](operations.md).

- Ключові інваріанти схеми: `UNIQUE(origin_platform, external_id)`, `UNIQUE(source_id, start_ms, end_ms)` (цілі мс), `UNIQUE(clip_id, brand_id)`, частковий унікальний `(variant_id, platform) WHERE status != 'SUPERSEDED'`, частковий унікальний `(brand_id, platform) WHERE account_status != 'BANNED'`, `UNIQUE(platform, handle)`; паролі/URL проксі в БД не зберігаються (`secret_ref`).

**Докази тем (`0034`, `research.go`):** `topic_research` тримає налаштування, ключ кешу й останній звіт теми, запис лише за номером `revision`. `variant_research` — незмінна копія звіту, з якого написано відео; вона вставляється в одній транзакції з варіантом, лише поки ревізія чинна. Перед озвучкою застарілу копію можна замінити звітом із тими самими фактами. Повні статті сюди не пишуться, лише короткі цитати.

**Сценарій до кадрів (`0035`, `script_text.go`):** `topic_editorial` — жанр теми, немає рядка — старий маршрут. `variant_editorial` — ключ замовлення, схвалення, звіт редактора й попередня версія тексту; рядок є лише у відео нового маршруту й вставляється в одній транзакції з варіантом. Схвалення та правка звіряють `updated_at` і сам текст, тож застаріла ревізія нічого не змінює.

**Кадри та права (`0036`, `footage_rights.go`, `scene_picks.go`):** `topic_shots` отримала `sha256`, дату зйомки `taken_at` і `look` (що побачив Vision). `footage_rights` — рішення власника про джерело для одного бренду: підстава, доказ, платформи, вимога назвати автора. Ключ — `source_key` сторінки або сам файл для завантаженого кліпу. Рішення діє на всі кадри джерела й не переходить до іншого бренду. Подання `editorial_pool` прибирає заборонені джерела для кожного маршруту. Вибір кадру, причина, підпис і запасні плани лежать у сцені `script_json` полем `pick`. Доказ не потрапляє в паспорт і журнали, з посилань зрізається підпис.

**Вигляд сцен (`0037`, `studio_host.go`, `stage_videos.go`):** одна нова колонка `studio_brand_settings.show_style` (`auto`, `shots`, `host`, `mixed`). Вибір замовлення лежить у ключі тексту `variant_editorial`, план сцени — у `script_json` полем `show`, результат — у `render_manifest.stage`. Окремих таблиць немає. Збереження вигляду звіряє ревізію історії, скидає QC, маніфест і старий файл, а текст, схвалення й голос лишає.

**Голос бренду (`0038`, `studio_speech.go`):** п’ять колонок `studio_brand_settings`: `pronunciation` (JSON-словник), `guest_voice_id`, `voice_mode` (`auto`, `lines`, `whole`), `voice_roles`, `voice_check`. Часткове збереження не чіпає інших полів. Репліки, титри й подача лежать у `render_manifest` полями `speech`, `captions`, `beats` і `donor_frame`, а записи — у `temp/…/voice/`. Паспорт отримує підсумок без шляхів.

**Рішення за файлом (`0039`, `video_decisions.go`, `delivery_gate.go`, `studio_editor.go`):** `video_decisions` зберігає кожну перевірку: SHA-256 файла, сценарію й доказів, версію правил, стан, бали, частку перевіреного, звіт і хто схвалив (`auto`, `manual`, `force`). Чинний лише останній запис для поточних відбитків. `publication_make` заповнює тригер під час створення публікації, зміни заборонено. `llm_cache_hits` рахує відповіді з кешу. `auto_editor` (типово вимкнено) і `use_feedback` (типово ввімкнено) — колонки `studio_brand_settings`. READY для ролика за жанром ставить лише `CompleteReview` або `ApproveReviewed` за тими самими відбитками.

**Хмарні замовлення (`0048`, `cloud_art.go`, `cloud_art_set.go`):** `cloud_orders` тримає опис, згоди, межі, стан, вибраного персонажа й версію в бібліотеці. `cloud_calls` — один рядок на платний запит: резерв суми, `seed`, ID і адреси провайдера, стан `PLANNED → SENDING → SENT → DONE/FAILED/CANCELED`, для обриву `UNKNOWN → LOST`. `CloudClaim` перевіряє межі й переводить рядок у `SENDING` однією транзакцією, мережа працює поза нею. Після запуску всі `SENDING` стають `UNKNOWN`. Чернетки лежать у `data/cloud_art/<id>` і зникають разом із замовленням, версії в бібліотеці лишаються. Для відкату досить видалити ключ: таблиці нічого іншого не змінюють.

**Бібліотека наборів (`0040`, `art_library.go`):** три нові таблиці. `art_library` — версія набору для бренду: відбиток, маніфест, наповнення, стан `pending → approved → revoked`, ревізія для CAS і рішення власника. `art_cast` закріплює версію за відео, `art_pictures` пов’язує ілюстрацію з темою та дозволеними сценами. Файли лежать поза БД у `data/assets/mascots/_library/<sha256>` і не змінюються. Відкликання не видаляє файлів: паспорти вже готових відео лишаються відтворюваними, а залежні чернетки не виходять. Обраний набір бренду зберігає наявна колонка `studio_brand_settings.mascot` як `art_<sha256>`.

**Видалення (`delete_items.go`, `api_delete.go`):** `DELETE /api/variants|topics|sources/{id}` бере блокування виробництва й публікації, видаляє рядки однією транзакцією, а файли — після неї. Відео з можливим постом на платформі (`PUBLISHED`, `DRAFT_UPLOADED`, `ACTION_REQUIRED`, commit point, посилання чи метрики) не видаляється, і тема або джерело з ним теж. Пам'ять кутів залишається. `removed_videos` (`0031`) не дає конвеєру знову створити видалене донорське відео.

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
- **5 семафорів:** `GPU_LOCK=1` на весь процес, спільний для всіх пулів (ML-адаптери з `gpu_required` і **локальна** LLM), `CPU_RENDER_POOL=2` (FFmpeg) — ексклюзивні, ніколи не тримаються разом з іншими локами; `BROWSER_POOL=2`, `ADB_DEVICE_LOCKS[serial]`, `PROXY_LOCKS[id]` — вкладено лише в порядку `BROWSER_POOL -> ADB_DEVICE_LOCKS -> PROXY_LOCKS` через `AcquireOrdered` з тайм-аутом і звільненням у зворотному порядку. Тайм-аут очікування слота не збільшує `retry_count`.
- **Single-instance (`data/factory.lock`, `LockFileEx`):** кожен прохід конвеєра (`factory run` і кнопки Run/Dry-Run у Workbench — спільний `pipeline.RunPass`) бере лок на час проходу -> CLI і UI ніколи не обробляють задачі одночасно. Короткі команди (`brand`, `account` крім login, `source`, `status`, `retry`, `outbox`, `publish confirm`, `doctor`, `map`) лок не беруть.
- **`recover_stuck_jobs()`** на старті проходу, а також одразу після запуску `factory ui` / `factory daemon` (§5.4): `worker_boot_id != current` або `locked_at` старше 30 хв для `-ING` станів -> спокійний чекпоінт, чистка `*.part`; `QUARANTINE`/`NEEDS_HUMAN` не чіпає; `PUBLISHING` з `commit_point_reached = 1` -> `NEEDS_HUMAN (VERIFY_IF_PUBLISHED)`.
- **Міграція на копії:** установлена програма з новими міграціями спершу робить `backups/factory_*.db` і застосовує їх до копії (`update.Migrate`). Робоча база змінюється лише після успіху. Заміна версій і відкат — [§5.18](distribution.md#updates).
- **Відновлення з копії** (`internal/db/restore.go`): копію доводять до поточної схеми окремим файлом, потім одна транзакція замінює всі таблиці без тригерів і повертає тригери. Копія з новішої версії відхиляється без змін. Перед цим ферма зупиняє роботи й робить захисну копію, після — вимикає автопілот і просить увійти в канали, чиїх профілів на цьому ПК немає. Пости з черги копії, які могли вийти після неї (час уже настав або поточна база пам’ятає їх надісланими), у тій самій транзакції переходять в `ACTION_REQUIRED` і чекають звірки на платформі (`restore_held.go`), решта черги не змінюється.
- **Логи:** `slog` -> `logs/factory.log` (ротація 10 MB / 7 днів, редагування секретів); `pipeline_events` — TTL 14 днів, тротлінг прогресу (>= 5% або зміна статусу).

Спільний `factory.lock` стосується ручних проходів. Планувальник працює з окремими локами етапів за [§5.9](operations.md). Для повного `RecoverStartup` потрібні також `collect`, `produce`, `publish`. Під час `RecoverProduction` заборонено змінювати доставки й телефони. До загального відновлення виконай спеціальну обробку браузера й ADB за [§5.6](delivery.md).
