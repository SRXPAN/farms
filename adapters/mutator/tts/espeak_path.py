"""Where espeak-ng reads its data from, in a form its C code can open.

espeak-ng opens files with the narrow Windows API, so a folder with Cyrillic in its path (a user name, a disk folder)
gives "phontab: No such file or directory" although the file is there. The adapter runs in its own folder and the part
below it is always Latin, so a relative path works for every buyer.
"""

from __future__ import annotations

import ctypes
import os
from pathlib import Path


def _short(path: str) -> str:
    """The 8.3 name of Windows. Some disks have them switched off, then the path comes back unchanged."""
    buffer = ctypes.create_unicode_buffer(1024)
    size = ctypes.windll.kernel32.GetShortPathNameW(path, buffer, len(buffer))
    return buffer.value if 0 < size < len(buffer) else path


def readable(folder: Path) -> str:
    path = str(folder)
    if path.isascii():
        return path
    try:
        relative = os.path.relpath(path)
    except ValueError:  # another disk
        relative = path
    if relative.isascii():
        return relative
    return _short(path) if os.name == "nt" else path


def piper_data() -> str | None:
    try:
        from piper_tts.phonemize_espeak import ESPEAK_DATA_DIR
    except ImportError:
        try:
            from piper.phonemize_espeak import ESPEAK_DATA_DIR
        except ImportError:
            return None
    return readable(Path(ESPEAK_DATA_DIR))


def guard_phonemizer() -> None:
    """Kokoro reaches espeak through phonemizer, which makes every path absolute right before the call."""
    from phonemizer.backend.espeak.api import EspeakAPI

    given = EspeakAPI._data_path_argument
    if getattr(given, "guarded", False):
        return

    def argument(data_path, version, tempdir=None) -> bytes:
        return readable(Path(given(data_path, version, tempdir).decode("utf-8"))).encode("utf-8")

    argument.guarded = True
    EspeakAPI._data_path_argument = staticmethod(argument)
