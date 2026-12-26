# Обов’язкове покриття тестами

[Правила й гейт](../../CLAUDE.md) · [Карта коду](index.md) · [Офлайн-перевірка монтажу](editorial.md)

## 6. ОБОВ'ЯЗКОВІ ТЕСТИ
- **Go Core:** переходи 5 машин станів; ідемпотентність унікальних ключів; конкурентний CAS (2 горутини -> рівно один переможець без `database is locked`); `recover_stuck_jobs()`; `AcquireOrdered`; **`proc_windows.go`** (tree kill + закриття pipe-хендлів); watchdog; батч `items[]` + ізоляція часткового збою; абсолютний `workdir`; Re-fanout і мовний фільтр брендів; суворий рендерер промптів; кеш `data/cache/`; Sanity Gate; `ffprobe` валідатор; Drip-Feed по `source_id` + Jitter; ізоляція битого пакета outbox; межі кліпів `<= 60 с`; провайдери LLM (`GPU_LOCK` лише локально, JSON-mode fallback); doctor по обраному провайдеру; захист і медіа Workbench; міграція копії бекапу; пресети тривалості та `>= 61 с`; ротація CTA 80/20 і UTM; QC на реальних файлах (придатний, короткий, тихий, без звуку); відновлення при старті; звіт Telegram і режим тиші; публікація ADB через окремий процес-телефон (`internal/devices/process_test.go`): підтвердження до кліку, аудиторія, активний профіль, перегрів.
- **Наскрізний офлайн-прогін (`internal/server/soak_test.go`, `FARMS_MEDIA_SMOKE=1`):** тимчасова ферма зі справжніми адаптерами й моделями, HTTP API Workbench, LLM лише як мок на loopback. Стрічка → Trafilatura → скаут і PP-OCR → сценарій → озвучка → монтаж → збій QC і самовиправлення → відновлення після аварії без нового LLM → відсів перефразованого кута → Outbox і паспорт → `PublicationGuard` для P1–P4 → сторінка каналу. Без встановлених адаптерів чи моделей тест пропускається.
- **Python-адаптери (`pytest`):** контракт `stdin` JSON -> JSONL `stdout` -> `result` (включно з `items[]`) і UTF-8 stdio; `cut_section` + `pad_ms`; DASH `has_audio_stream`; вікно рендера та синхрон субтитрів (реальний FFmpeg); footage_scout (реальні PySceneDetect + FFmpeg, плани без аудіо); edge-tts таймкоди; реальний `multi_scene`.

---

**Що зроблено й що залишилося — лише в `TASKS.md`.**
