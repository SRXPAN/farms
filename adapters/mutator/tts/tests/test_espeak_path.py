"""espeak-ng inside a folder with a Cyrillic name: the user of a buyer's PC may be called Іван."""

import os
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

ADAPTER = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ADAPTER))
import espeak_path

SPEAK = """import sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
import espeak_path
from piper_tts.phonemize_espeak import EspeakPhonemizer
where = sys.argv[2]
data = espeak_path.readable(Path(where)) if sys.argv[3] == "readable" else where
print(len(EspeakPhonemizer(data).phonemize("en-us", "Hello world")[0]))
"""

KOKORO = """import sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
import espeak_path
if sys.argv[3] == "readable":
    espeak_path.guard_phonemizer()
from kokoro_onnx.config import EspeakConfig
from kokoro_onnx.tokenizer import Tokenizer
print(len(Tokenizer(EspeakConfig(data_path=sys.argv[2])).phonemize("Hello world", "en-us")))
"""


def test_an_ordinary_path_stays_as_it_is():
    assert espeak_path.readable(Path("C:/tools/espeak-ng-data")) == str(Path("C:/tools/espeak-ng-data"))


def test_a_cyrillic_folder_above_the_adapter_is_left_out(tmp_path, monkeypatch):
    home = tmp_path / "Іван Петренко"
    (home / "pkg").mkdir(parents=True)
    monkeypatch.chdir(home)
    assert espeak_path.readable(home / "pkg") == "pkg"


@pytest.mark.skipif(os.name != "nt", reason="the narrow file API is a matter of Windows")
@pytest.mark.parametrize(("package", "folder", "script"), [("piper_tts", "espeak-ng-data", SPEAK), ("espeakng_loader", "espeak-ng-data", KOKORO)])
def test_the_engine_speaks_from_a_cyrillic_folder(tmp_path, package, folder, script):
    source = Path(pytest.importorskip(package).__file__).parent / folder
    home = tmp_path / "Користувач"
    shutil.copytree(source, home / "data")

    def say(how: str) -> subprocess.CompletedProcess:
        return subprocess.run([sys.executable, "-c", script, str(ADAPTER), str(home / "data"), how], cwd=home, capture_output=True, text=True, check=False, timeout=60)

    assert say("absolute").returncode != 0, "espeak opens Cyrillic paths itself now, espeak_path.py is no longer needed"
    out = say("readable")
    assert out.returncode == 0, out.stderr
    assert int(out.stdout) > 5
