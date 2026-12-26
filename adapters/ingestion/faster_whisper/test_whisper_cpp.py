from __future__ import annotations

import hashlib
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

DIR = Path(__file__).resolve().parent
if str(DIR) not in sys.path:
    sys.path.insert(0, str(DIR))

import whisper_cpp


class TestWhisperCpp(unittest.TestCase):
    def test_parse_whisper_cpp_json_builds_farm_contract(self) -> None:
        raw = {
            "result": {"language": "en"},
            "transcription": [
                {
                    "offsets": {"from": 100, "to": 1450},
                    "text": " Hello world",
                    "tokens": [
                        {"text": "[_BEG_]", "offsets": {"from": 0, "to": 0}},
                        {"text": " Hello", "offsets": {"from": 100, "to": 600}},
                        {"text": " world", "offsets": {"from": 650, "to": 1400}},
                    ],
                },
                {
                    "offsets": {"from": 1600, "to": 2800},
                    "text": "Second line.",
                    "tokens": [
                        {"text": " Sec", "offsets": {"from": 1600, "to": 1900}},
                        {"text": "ond", "offsets": {"from": 1900, "to": 2200}},
                        {"text": " line.", "offsets": {"from": 2250, "to": 2800}},
                    ],
                },
            ],
        }
        parsed = whisper_cpp.parse_whisper_cpp_json(raw)
        self.assertEqual(parsed["language"], "en")
        self.assertEqual(parsed["backend"], "whisper_cpp_vulkan")
        self.assertEqual(parsed["device"], "vulkan")
        self.assertAlmostEqual(parsed["duration_sec"], 2.8, places=3)
        self.assertEqual(len(parsed["segments"]), 2)
        self.assertEqual([w["word"] for w in parsed["segments"][0]["words"]], ["Hello", "world"])
        self.assertEqual([w["word"] for w in parsed["segments"][1]["words"]], ["Second", "line."])

    def test_sha256_mismatch_and_missing_binary_fail_fast(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            model = root / "ggml-small.bin"
            model.write_bytes(b"fake-weights")
            good = hashlib.sha256(b"fake-weights").hexdigest()
            whisper_cpp.verify_sha256(model, good)
            with self.assertRaises(ValueError):
                whisper_cpp.verify_sha256(model, "0" * 64)
            with self.assertRaises(ValueError):
                whisper_cpp.verify_sha256(model, "")
            with self.assertRaises(ValueError):
                whisper_cpp.resolve_model({"whisper_cpp_model": str(model)}, root)
            pinned = {"whisper_cpp_model": str(model), "whisper_cpp_sha256": good}
            self.assertEqual(whisper_cpp.resolve_model(pinned, root), model.resolve())
            with self.assertRaises(FileNotFoundError):
                whisper_cpp.resolve_binary({}, root)
            with self.assertRaises(FileNotFoundError):
                whisper_cpp.resolve_model({}, root)

    def test_language_is_detected_unless_given(self):
        seen = []

        def fake_run(cmd, **_):
            seen.append(cmd)
            Path(cmd[cmd.index("-of") + 1] + ".json").write_text('{"transcription": []}', encoding="utf-8")
            return subprocess.CompletedProcess(cmd, 0, "", "")

        with tempfile.TemporaryDirectory() as td, \
                mock.patch.object(whisper_cpp, "_to_wav_16k"), mock.patch.object(whisper_cpp.subprocess, "run", fake_run):
            for hint in (None, "uk"):
                whisper_cpp.transcribe_file(Path("w"), Path("m"), Path("a"), Path(td), "i", hint)
        self.assertEqual([c[c.index("-l") + 1] for c in seen], ["auto", "uk"])


if __name__ == "__main__":
    unittest.main()
