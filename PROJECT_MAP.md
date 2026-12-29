# PROJECT_MAP.md — Жива карта модулів і контрактів

> **Примітка:** Секція між маркерами `<!-- AUTO:BEGIN -->` та `<!-- AUTO:END -->` генерується автоматично командою `factory map`. Ручні нотатки поза маркерами зберігаються.

<!-- AUTO:BEGIN -->
## Кореневі файли

| Шлях | Роль |
|---|---|
| `CLAUDE.md` | Єдина інструкція агентів: правила, гейт, карта задач, спека |
| `AGENTS.md` | Вказівник на CLAUDE.md для Codex і Antigravity |
| `PROJECT_MAP.md` | Жива карта файлів, пакетів і контрактів (`factory map`) |
| `TASKS.md` | Єдиний беклог: зроблено й залишилося |
| `.env.example` | Шаблон змінних середовища |
| `.gitignore` | Виключення секретів, кешів, бінарників і медіа |
| `go.mod` | Модуль Go та дозволені залежності |

## Go-пакети (`cmd/`, `internal/`)

| Пакет | Опис | Файли | Тести |
|---|---|---|---|
| `farms/cmd/factory` | Command factory is the Fast-Core Frankenstein Content Factory CLI entrypoint. | `cli_devices.go`, `cli_growth.go`, `cli_maintenance.go`, `cli_media.go`, `cli_ops.go`, `cli_outbox.go`, `cli_publisher.go`, `cli_registry.go`, `cli_replication.go`, `cli_report.go`, `cli_run.go`, `cli_secrets.go`, `cli_setup.go`, `cli_source.go`, `cli_ui.go`, `cli_update.go`, `daemon_service_other.go`, `daemon_service_windows.go`, `main.go`, `report_kinds.go`, `ui_other.go`, `ui_start.go`, `ui_windows.go` | так |
| `farms/cmd/release` | Command release prepares the version files of a Setup: the signed list of components, the list of files and the licences. | `dlls.go`, `kit.go`, `licenses.go`, `main.go`, `pack.go`, `pin.go` | так |
| `farms/internal/ab` | Package ab compares published videos. | `ab.go` | так |
| `farms/internal/allocator` | Package allocator plans regional posting quotas from measured profit and reach. | `budget.go`, `plan.go`, `score.go`, `service.go`, `share.go` | так |
| `farms/internal/analytics` | Package analytics collects bounded public snapshots via the managed ingestion adapter. | `collect.go` | так |
| `farms/internal/artpack` | Package artpack validates offline character libraries before any file becomes visible to a brand. | `pack.go`, `select.go`, `store.go` | так |
| `farms/internal/artpack/testkit` | Package testkit assembles an offline fixture from Factory's own Bolt layers. | `bolt.go` | ні |
| `farms/internal/audioassets` | Package audioassets binds optional backing audio to local, explicit permissions. | `builtin.go`, `disabled.go`, `grants.go`, `inventory.go`, `memes.go`, `overlays.go`, `rights.go` | так |
| `farms/internal/backup` | Package backup creates standalone SQLite snapshots from a live WAL database. | `backup.go`, `copies.go`, `restic.go`, `sync.go`, `sync_other.go`, `sync_windows.go`, `trial.go` | так |
| `farms/internal/biopage` | Package biopage renders static, mobile-first bio link pages for brands. | `biopage.go`, `channel.go`, `template.go` | так |
| `farms/internal/cloudart` | Package cloudart orders drawings of a character from a cloud model and turns them into a pack of the library. | `check.go`, `engine.go`, `fal.go`, `order.go`, `pack.go`, `parts.go`, `picture.go` | так |
| `farms/internal/cloudart/testkit` | Package testkit answers like fal.ai on this computer. | `fal.go` | ні |
| `farms/internal/commons` | Package commons finds CC0 audio on Wikimedia Commons. | `commons.go` | так |
| `farms/internal/components` | Package components turns a bare Setup into a working farm: it reads the signed list of programs, voices and Python packages, downloads them from their publishers, checks every byte, swaps them in and repairs one of them on request. | `base.go`, `catalog.go`, `disk_other.go`, `disk_windows.go`, `download.go`, `export.go`, `install.go`, `lock.go`, `manager.go`, `pack.go`, `proc_other.go`, `proc_windows.go`, `release.go`, `state.go`, `unpack.go` | так |
| `farms/internal/config` | Package config loads, validates, and redacts runtime configuration from .env files and process environment variables. | `android.go`, `backup.go`, `config.go`, `digest.go`, `dotenv.go`, `envfile.go`, `fal.go`, `growth.go`, `live.go`, `llm.go`, `pot.go`, `proxy.go`, `secrets.go`, `singbox.go`, `spending.go`, `store.go`, `telegram.go`, `whisper.go` | так |
| `farms/internal/connect` | Package connect asks a service whether a key works. | `fal.go`, `helper.go`, `media.go`, `meta.go`, `models.go`, `probe.go` | ні |
| `farms/internal/db` | Package db manages SQLite writer/reader pools, migrations, daemon locking, and atomic CAS state transitions. | `account_limits.go`, `account_register.go`, `art_library.go`, `article_facts.go`, `ban_recovery.go`, `biopage_attr.go`, `brand_slug.go`, `calendar.go`, `campaigns.go`, `campaigns_dedicated.go`, `canvas.go`, `claim.go`, `cloud_art.go`, `cloud_art_set.go`, `cover_choice.go`, `db.go`, `delete_items.go`, `delivery_gate.go`, `device_lock.go`, `devices.go`, `devices_proxy.go`, `devices_state.go`, `digest.go`, `economics.go`, `feeds.go`, `feeds_custom.go`, `footage_memory.go`, `footage_rights.go`, `footage_state.go`, `format_results.go`, `geo_clone_share.go`, `geo_ledger.go`, `geo_policy.go`, `geo_replication.go`, `geo_routes.go`, `geo_signals.go`, `growth.go`, `health.go`, `insights.go`, `isolation_guard.go`, `lease.go`, `lock_other.go`, `lock_windows.go`, `media_settings.go`, `meta_channel.go`, `meta_containers.go`, `metrics.go`, `migrate.go`, `mission_queue.go`, `missions.go`, `monetization.go`, `offers.go`, `onboarding.go`, `ops.go`, `outbox.go`, `overdue.go`, `own_text.go`, `passport.go`, `passport_decision.go`, `passport_rights.go`, `pipeline.go`, `pipeline_ops.go`, `producer_economy.go`, `producer_effect.go`, `producer_goals.go`, `producer_learning.go`, `producer_memory.go`, `producer_orders.go`, `producer_plan.go`, `producer_preflight.go`, `producer_review.go`, `producer_signals.go`, `producer_slots.go`, `producer_trial_report.go`, `producer_trials.go`, `producer_week.go`, `proxy_states.go`, `publisher.go`, `publisher_due.go`, `publisher_official.go`, `qc_retry.go`, `quality.go`, `registry.go`, `replication.go`, `replication_rules.go`, `research.go`, `resolution.go`, `restore.go`, `restore_held.go`, `restore_paid.go`, `review.go`, `review_note_save.go`, `revisions.go`, `runtime_state.go`, `scene_picks.go`, `schedule_choice.go`, `script_state.go`, `script_text.go`, `semantic_memory.go`, `series_history.go`, `shield_settings.go`, `shot_bulk.go`, `shot_credits.go`, `shot_hashes.go`, `shot_report.go`, `shot_text.go`, `slot_rules.go`, `source_settings.go`, `source_state.go`, `sources.go`, `spend.go`, `stage_lock.go`, `stage_videos.go`, `startup.go`, `storyboard.go`, `studio_editor.go`, `studio_host.go`, `studio_patch.go`, `studio_queries.go`, `studio_settings.go`, `studio_speech.go`, `studio_u2.go`, `studio_u3.go`, `subscriptions.go`, `support.go`, `token_limits.go`, `topic_ensure.go`, `topic_shots.go`, `topic_videos.go`, `topics.go`, `tracker.go`, `ux_exports.go`, `variant_packages.go`, `variant_usage.go`, `variants.go`, `video_cost.go`, `video_decisions.go`, `video_passport.go`, `views.go`, `vision.go` | так |
| `farms/internal/devices` | Package devices manages physical Android devices via ADB, exclusivity locks, and scrcpy. | `exit.go`, `gateway_check.go`, `provision.go`, `provision_gateway.go`, `proxy_apply.go`, `proxy_gateway.go`, `proxy_gateway_other.go`, `proxy_gateway_windows.go`, `runner.go`, `scrcpy.go`, `service.go`, `warmup.go` | так |
| `farms/internal/digest` | Package digest builds the daily farm report and delivers it once per local day. | `digest.go` | так |
| `farms/internal/direction` | Package direction holds the pure rules between a finished text and its picture: what a scene has to show, how to look for it, whether a shot really shows it and how many seconds there are. | `cast.go`, `fit.go`, `need.go`, `query.go` | так |
| `farms/internal/diskguard` | Package diskguard enforces free space and removes expired factory artifacts. | `disk_other.go`, `disk_windows.go`, `guard.go`, `quotas.go`, `workspace.go` | так |
| `farms/internal/doctor` | Package doctor probes system binaries, environment configuration, GPU, LLM, disk space, and runtime directories before starting the factory. | `checks_adb.go`, `checks_autostart.go`, `checks_bin.go`, `checks_ct2.go`, `checks_env.go`, `checks_keys.go`, `checks_llm.go`, `checks_models.go`, `checks_tts.go`, `checks_whisper_vulkan.go`, `doctor.go`, `growth.go`, `installed.go`, `recheck.go`, `report.go`, `research.go`, `telegram.go`, `yt_runtime.go` | так |
| `farms/internal/drama` | Package drama turns the role of a scene into delivery and montage: how fast and with which pause it is spoken, how long its shots stay, where a transition is heard and how loud the music is. | `drama.go` | так |
| `farms/internal/dupes` | Package dupes finds copies among finished videos and long donor sources (OSS #9). | `dupes.go`, `library.go`, `scan.go`, `signature.go` | так |
| `farms/internal/editorial` | Package editorial holds the pure rules of a script before any footage: genres, length, the choice of an idea and the checks of an editor. | `check.go`, `concepts.go`, `donor.go`, `genres.go`, `length.go`, `own.go` | так |
| `farms/internal/events` | Package events provides secret redaction, rotating structured logging, and the SQLite-backed PipelineEvent bus. | `bus.go`, `logger.go`, `redactor.go` | так |
| `farms/internal/feeds` | Package feeds polls free open-source news and trend APIs using Go stdlib only ($0 cost). | `article_extract.go`, `article_facts.go`, `custom_rss.go`, `feeds.go`, `research_transport.go` | так |
| `farms/internal/healthchecks` | Package healthchecks sends zero-payload liveness pings to external Healthchecks endpoints. | `ping.go` | так |
| `farms/internal/llm` | Package llm renders prompts, routes text and vision requests, and manages rate limits, usage and validated response caching. | `attempts.go`, `cache.go`, `client.go`, `guard.go`, `prompts.go`, `provider.go`, `reply.go`, `router.go`, `sanitize.go`, `transport.go`, `usage.go`, `vision.go` | так |
| `farms/internal/mapgen` | Package mapgen scans the repository and deterministically generates the auto-managed section of PROJECT_MAP.md between AUTO markers. | `mapgen.go`, `scan.go` | так |
| `farms/internal/mascots` | Package mascots finds the on-screen host of a brand: a drawn character from config/mascots or an image the owner put into data/assets/mascots. | `mascots.go` | так |
| `farms/internal/meta` | Package meta provides explicit container operations. | `access.go`, `client.go`, `reach.go` | так |
| `farms/internal/models` | Package models defines shared domain types, enums, and JSON IPC contracts used between the Go orchestrator and external adapters. | `contracts.go`, `states.go` | так |
| `farms/internal/monetize` | Package monetize holds the pure rules of paid and organic videos: duration presets, CTA rotation and UTM links. | `policy.go`, `utm.go` | так |
| `farms/internal/orchestrator` | Package orchestrator manages resource semaphore pools and lock ordering rules to prevent VRAM OOMs and deadlocks across concurrent workers. | `locks.go`, `schedule.go`, `schedule_hours.go`, `warmup.go` | так |
| `farms/internal/outbox` | Package outbox exports validated video variants into manual_outbox packages with strict secret-free metadata. | `export_due.go`, `outbox.go`, `passport.go`, `place.go`, `subtitles.go` | так |
| `farms/internal/pipeline` | Package pipeline coordinates topic and donor workflows from footage selection and transcription through rendering, quality checks and export. | `angle_memory.go`, `angle_semantic.go`, `angle_vectors.go`, `art_plan.go`, `article_extractor.go`, `autopilot.go`, `bootstrap.go`, `caption_check.go`, `client_video.go`, `composition.go`, `donor_draft.go`, `donor_frame.go`, `editor.go`, `engine.go`, `final_check.go`, `final_critic.go`, `final_file.go`, `final_pointing.go`, `final_repair.go`, `final_rules.go`, `final_variety.go`, `footage_search.go`, `helpers.go`, `host.go`, `ingest_media.go`, `item_errors.go`, `languages.go`, `locale_voices.go`, `manifest.go`, `own_scenes.go`, `own_text.go`, `producer_order.go`, `qc_retry.go`, `queue_preview.go`, `recheck.go`, `render_style.go`, `research.go`, `review_view.go`, `scene_cast.go`, `scene_montage.go`, `scene_pick.go`, `scene_show.go`, `scene_stock.go`, `scope.go`, `script_doctor.go`, `script_edit.go`, `script_job.go`, `script_order.go`, `script_review.go`, `script_revise.go`, `script_shots.go`, `script_view.go`, `script_write.go`, `series.go`, `series_work.go`, `shot_files.go`, `shot_match.go`, `shot_scores.go`, `source_warnings.go`, `stage_cuts.go`, `stage_edit.go`, `stage_qc.go`, `stages_fanout.go`, `stages_ingest.go`, `stages_publish.go`, `stages_render.go`, `story_order.go`, `story_plan.go`, `story_preferences.go`, `studio.go`, `studio_voices.go`, `timeline.go`, `topic_facts.go`, `topic_render.go`, `topic_scout.go`, `topic_segments.go`, `topic_storyboard.go`, `topic_voice.go`, `video_plan.go`, `vision.go`, `voice_check.go`, `voice_checkpoint.go`, `voice_files.go`, `voice_plan.go`, `voice_view.go` | так |
| `farms/internal/programs` | Package programs finds the optional programs of this computer and checks the one an owner chose before it is used. | `find.go`, `proc_other.go`, `proc_windows.go`, `programs.go` | ні |
| `farms/internal/publisher` | Package publisher drives isolated, explicitly requested Studio uploads. | `adapter.go`, `adb.go`, `meta_account.go`, `meta_publish.go`, `mission_guard.go`, `publish.go`, `rights.go`, `service.go`, `window.go` | так |
| `farms/internal/qc` | Package qc decides whether a rendered video may be published without a human looking at it. | `hints.go`, `qc.go` | так |
| `farms/internal/qr` | Package qr draws a short text as a QR code: byte mode, versions 1–6, error correction level M (ISO/IEC 18004). | `qr.go` | так |
| `farms/internal/recipes` | Package recipes loads declarative JSON processing recipes and computes brand re-fanout assignments. | `recipes.go` | так |
| `farms/internal/regions` | Package regions defines publishing markets independently of the languages available to TTS. | `regions.go` | так |
| `farms/internal/replication` | Package replication clones high-performing public topic videos across brands and languages. | `auto.go`, `format.go`, `picks.go`, `replication.go`, `shots.go`, `translate.go` | так |
| `farms/internal/research` | Package research builds bounded, extractive evidence before a topic enters production. | `claims.go`, `collect.go`, `dates.go`, `grounds.go`, `hosts.go`, `prompt.go`, `service.go`, `text.go`, `types.go`, `wiki.go` | так |
| `farms/internal/rights` | Package rights decides whether a piece of footage may be edited into a commercial video. | `rights.go` | так |
| `farms/internal/runner` | Package runner executes isolated external adapters inside OS process trees with watchdogs, 16 MB JSONL streaming, secret guards, and batch isolation. | `env.go`, `manifest.go`, `parts.go`, `proc_other.go`, `proc_windows.go`, `runner.go`, `runner_watchdog.go`, `whisper.go` | так |
| `farms/internal/sanity` | Package sanity enforces the Content Sanity Gate for language matching, LLM refusal detection, stopword euphemisms, and speaking-rate duration bounds. | `loader.go`, `sanity.go` | так |
| `farms/internal/scheduler` | Package scheduler runs one bounded sequence at a time for the UI or headless daemon. | `scheduler.go`, `scheduler_allocator.go`, `scheduler_campaigns.go`, `scheduler_replication.go`, `scheduler_stuck.go`, `scheduler_warmup.go` | так |
| `farms/internal/server` | Package server hosts the embedded loopback Workbench, streams live events and shares the scheduler with the headless daemon. | `api_absent.go`, `api_allocator.go`, `api_art.go`, `api_audio_rights.go`, `api_calendar_move.go`, `api_canvas.go`, `api_cloud_agree.go`, `api_cloud_art.go`, `api_connect.go`, `api_connect_rules.go`, `api_copies.go`, `api_cover.go`, `api_dashboard.go`, `api_delete.go`, `api_devices.go`, `api_devices_onboarding.go`, `api_diagnostics.go`, `api_economics.go`, `api_feeds.go`, `api_first_run.go`, `api_footage.go`, `api_growth_f2.go`, `api_health.go`, `api_illustration.go`, `api_integrations.go`, `api_limits.go`, `api_maintenance_ops.go`, `api_mascots.go`, `api_media.go`, `api_missions.go`, `api_model.go`, `api_outbox.go`, `api_passport.go`, `api_pipeline.go`, `api_policy.go`, `api_producer_goal.go`, `api_producer_insights.go`, `api_producer_orders.go`, `api_producer_review.go`, `api_programs.go`, `api_proxy_exit.go`, `api_publisher.go`, `api_readiness.go`, `api_registry.go`, `api_replication.go`, `api_research.go`, `api_review_notes.go`, `api_revisions.go`, `api_schedule.go`, `api_script.go`, `api_script_studio.go`, `api_script_text.go`, `api_setup.go`, `api_shot_inspect.go`, `api_shots_bulk.go`, `api_social.go`, `api_sources.go`, `api_stage.go`, `api_storage.go`, `api_studio.go`, `api_studio_audio.go`, `api_studio_checks.go`, `api_studio_dist.go`, `api_studio_media.go`, `api_studio_nodes.go`, `api_studio_probe.go`, `api_studio_save.go`, `api_studio_scout_actions.go`, `api_studio_shots.go`, `api_studio_u2.go`, `api_studio_u3.go`, `api_studio_verdict.go`, `api_studio_voice.go`, `api_support.go`, `api_telegram.go`, `api_telegram_people.go`, `api_topics.go`, `api_topics_update.go`, `api_ui_extras.go`, `api_ui_extras_dupes.go`, `api_updates.go`, `api_vault.go`, `api_video_review.go`, `api_video_start.go`, `api_workbench.go`, `build.go`, `capacity_other.go`, `capacity_windows.go`, `cloud_art.go`, `commands.go`, `desktop.go`, `events.go`, `export_state.go`, `first_run.go`, `first_run_fs.go`, `first_run_samples.go`, `first_run_save.go`, `gateway_live.go`, `growth.go`, `job_stop.go`, `jobs.go`, `json_guard.go`, `maintenance.go`, `maintenance_runtime.go`, `media_fallback.go`, `previews.go`, `producer_digest.go`, `quiet.go`, `revision_files.go`, `schedule_slot.go`, `server.go`, `shot_upload.go`, `studio_artifacts.go`, `studio_mix.go`, `subtitles.go`, `support_package.go`, `support_scrub.go`, `telegram_desk.go`, `ux_errors.go` | так |
| `farms/internal/shield` | Package shield pauses publishing on consecutive low reach, without inferring the cause. | `shield.go` | так |
| `farms/internal/speech` | Package speech plans how a line is spoken. | `check.go`, `de.go`, `dict.go`, `en.go`, `number.go`, `speech.go`, `uk.go`, `uk_words.go` | так |
| `farms/internal/staging` | Package staging holds the pure rules of how a scene is shown: footage, the drawn host, a scheme made of checked data or a talk of two characters. | `derive.go`, `emotion.go`, `graphic.go`, `plan.go`, `show.go` | так |
| `farms/internal/telegram` | Package telegram provides a single-chat Telegram Bot API client. | `access.go`, `alerts.go`, `bot.go`, `fault.go`, `link.go`, `poll.go` | так |
| `farms/internal/toolchain` | Package toolchain resolves bundled portable binaries under tools/, configures isolated subprocess environments, and auto-detects host hardware capabilities. | `detect.go`, `models_verify.go`, `pc.go`, `pc_other.go`, `pc_windows.go`, `ppocr.go`, `program.go`, `toolchain.go` | так |
| `farms/internal/tracker` | Package tracker signs individual CTA links and pulls an outbound-only D1 mirror. | `tracker.go`, `tracker_sync.go` | так |
| `farms/internal/triage` | Package triage classifies media donors by aspect ratio, cropdetect pillarboxing, duration, and speech density before heavy processing. | `triage.go` | так |
| `farms/internal/update` | Package update replaces an installed version of the program with a signed ready one: it downloads the kit, tries it on a copy of the farm, switches the program and the database together and returns both when the new version does not work. | `boot.go`, `farm.go`, `files.go`, `journal.go`, `manager.go`, `migrate.go`, `prepare.go`, `proc_other.go`, `proc_windows.go`, `release.go`, `switch.go` | так |
| `farms/internal/validator` | Package validator measures rendered videos with ffprobe and one full FFmpeg decoding pass. | `validator.go` | так |
| `farms/internal/vault` | Package vault keeps the credentials of a farm in a file only its owner can open. | `vault.go`, `vault_other.go`, `vault_windows.go` | ні |
| `farms/internal/verdict` | Package verdict turns what was found in a finished video into a score and a state. | `verdict.go` | так |
| `farms/internal/vmaf` | Package vmaf compares the farm's video encoders on the same montage (OSS #8): each encoder re-encodes one master with the renderer's settings, then libvmaf scores it against the master. | `vmaf.go` | так |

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
| `migrations/0023_safe_reassignment.sql` | Match the scheduler and the claim transaction even during per-queue account changes. |
| `migrations/0024_shot_text_hints.sql` | Optional local evidence, independent of Gemini's verdict and any human override. |
| `migrations/0025_missions_priorities_ban_recovery.sql` | Missions, queue priorities, temporary client campaigns and ban recovery. Additive only. |
| `migrations/0026_warmup_start.sql` | A channel in warmup without a start date stayed in phase 1 (1 post / 2 days) forever and never |
| `migrations/0027_wave1_campaigns_biopage.sql` | Wave 1: dedicated client video campaigns + channel attribution support. Additive only. |
| `migrations/0028_f2_semantic_memory_and_facts.sql` | Wave 2 (F2): SQLite-backed semantic embeddings (FastEmbed MiniLM CPU) and |
| `migrations/0029_llm_limits.sql` | Fail closed across process restarts. Store opaque job keys and counts, never request bodies. |
| `migrations/0030_shot_credits_and_video_cost.sql` | Who made the footage and under which terms, as reported by the platform. Empty = unknown. |
| `migrations/0031_mascots_pace_and_removed_videos.sql` | On-screen host of a brand. 'auto' gives every brand its own character and colour, '' switches it off, |
| `migrations/0032_topic_brief.sql` | 0032_topic_brief.sql: editorial focus / angle brief per topic for storyboard generation. |
| `migrations/0033_source_settings.sql` | 0033_source_settings.sql: how a brand checks its feeds and donors, plus feeds added by their own address. |
| `migrations/0034_topic_research.sql` | Explicit per-topic research policy, replaceable cache and immutable variant evidence. |
| `migrations/0035_script_editorial.sql` | The genre of a topic and the state of a script that was written before its footage. |
| `migrations/0036_footage_rights.sql` | What is known about a shot besides its tags, and what the owner decided about its source for one brand. |
| `migrations/0037_show_style.sql` | How the videos of a brand are shown: footage, the drawn host, both, or the choice by the genre of the story. |
| `migrations/0038_voice_studio.sql` | How a brand speaks: corrections of names, the voice of the guest in a dialogue, line by line or whole narration, |
| `migrations/0039_final_decision.sql` | 0039_final_decision.sql: the check of the finished file, who approved it and what a publication was made of. |
| `migrations/0040_art_library.sql` | Local owner decisions are independent of the metadata supplied by the artist. |
| `migrations/0041_producer_goals.sql` | Version 0 means no saved goal. Restoring a goal appends a new version. |
| `migrations/0042_producer_memory.sql` | Owner notes belong to an existing topic. A series joins topics only inside a brand. |
| `migrations/0043_producer_plans.sql` | SQL-міграція |
| `migrations/0044_producer_orders.sql` | One durable held script order per approved row. Cancellation keeps its receipt. |
| `migrations/0045_producer_trials.sql` | SQL-міграція |
| `migrations/0046_producer_learning.sql` | SQL-міграція |
| `migrations/0047_producer_pilot.sql` | SQL-міграція |
| `migrations/0048_cloud_art.sql` | Orders of drawings from a cloud model. A call is counted and its price reserved before it is sent, and never given back |
| `migrations/0049_ux_exports_and_review.sql` | 0049_ux_exports_and_review.sql: persistent export history, review notes/bookmarks, and producer time history (UX3, UX7/F11). |

## Рецепти обробки (`config/recipes/*.json`)

| Файл | ID рецепта | Тип донора |
|---|---|---|
| `config/recipes/long_talking_basic.json` | `long_talking_basic` | `long_talking` |
| `config/recipes/topic_autopilot.json` | `topic_autopilot` | `topic` |

## Адаптери (`adapters/**/adapter.json`)

| Назва | Етап | Runtime | GPU | Timeout / Idle (с) | Batch | Шлях |
|---|---|---|---|---|---|---|
| `article-extract` | `ingestion` | `uv-python` | false | 30 / 30 | false | `adapters/ingestion/article_extract/adapter.json` |
| `faster-whisper` | `ingestion` | `uv-python` | true | 8100 / 120 | true | `adapters/ingestion/faster_whisper/adapter.json` |
| `footage-scout` | `ingestion` | `uv-python` | false | 2400 / 600 | false | `adapters/ingestion/footage_scout/adapter.json` |
| `semantic-embed` | `ingestion` | `uv-python` | false | 300 / 120 | false | `adapters/ingestion/semantic_embed/adapter.json` |
| `yt-dlp` | `ingestion` | `uv-python` | false | 600 / 120 | false | `adapters/ingestion/yt_dlp/adapter.json` |
| `edge-tts` | `mutator` | `uv-python` | false | 900 / 120 | false | `adapters/mutator/tts/adapter.json` |
| `adb-android` | `publisher` | `uv-python` | false | 600 / 120 | false | `adapters/publisher/adb_android/adapter.json` |
| `camoufox-browser` | `publisher` | `uv-python` | false | 1800 / 120 | false | `adapters/publisher/camoufox_browser/adapter.json` |
| `ffmpeg-stable-ts` | `renderer` | `uv-python` | false | 600 / 120 | false | `adapters/renderer/ffmpeg_stable_ts/adapter.json` |
<!-- AUTO:END -->

## Запуск і перевірка

З кореня репозиторію запусти `start_factory.bat` або `.\bin\factory.exe ui`. Типова адреса — `http://127.0.0.1:8080`. Повторний запуск відкриє наявний Workbench для тієї самої БД й конфігурації. Якщо порт зайнято іншою програмою, сервер спробує до п’яти наступних портів. Явний `--addr` фіксує адресу, а `--addr 127.0.0.1:0` доручає вибір порту системі.

Правила, гейт перевірок і карта «задача → файли» — у [CLAUDE.md](CLAUDE.md) (§0–§1), що зроблено й що залишилося — у [TASKS.md](TASKS.md).

## Обслуговування

- `.\bin\factory.exe cleanup --dry-run` покаже, що може прибрати Disk Guard.
- `.\bin\factory.exe backup` створить резервну копію бази.
- `.\scripts\deploy_bio_pages.ps1 -DryRun` перевірить готові Bio-сторінки без публікації.
