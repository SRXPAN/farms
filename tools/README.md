# Portable Toolchain Bundle (`tools/`)

Ця директорія призначена для автономного (portable) пакування середовища `farms`, щоб усю папку проєкту можна було перенести або запакувати в лаунчер без ручного налаштування системного `PATH`.

Ядро `factory.exe` (через пакет `internal/toolchain`) автоматично шукає утиліти у `tools/` **в першу чергу**, а за відсутності робить fallback на системний `PATH`:

- `tools/ffmpeg/` — `ffmpeg.exe`, `ffprobe.exe`
- `tools/yt-dlp/` — `yt-dlp.exe`
- `tools/exiftool/` — `exiftool.exe` та папка залежностей `exiftool_files/`
- `tools/uv/` — `uv.exe`, `uvx.exe`
- `tools/ruff/` — `ruff.exe` (лінтер Python-адаптерів)
- `tools/python/` — ізольована установка Python 3.11 (`UV_PYTHON_INSTALL_DIR`)
- `tools/python-cache/` — локальний кеш wheel-пакетів (`UV_CACHE_DIR`, включно з `pytest`, `ruff`, `pydantic`, `faster-whisper`, `stable-ts`)
- `tools/models/` — локальний кеш ML-моделей (`HF_HOME`, включно з `faster-whisper-tiny` та `faster-whisper-small`)

Уміст бінарників і кешу в `tools/` ігнорується `.gitignore` (окрім цього `README.md`). Для перевірки активних шляхів використовуй `factory doctor`.
