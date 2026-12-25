from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

SCOUT_DIR = Path(__file__).resolve().parent
if str(SCOUT_DIR) not in sys.path:
    sys.path.insert(0, str(SCOUT_DIR))

import text_hints


class TestTextHints(unittest.TestCase):
    def test_letterbox_preserves_centered_coordinates(self) -> None:
        import numpy as np

        img = np.zeros((1080, 1080, 3), dtype=np.uint8)
        canvas, scale, dx, dy = text_hints._letterbox(img, 640, 384)
        self.assertEqual(canvas.shape, (384, 640, 3))
        self.assertGreater(dx, 0)
        self.assertEqual(dy, 0)
        self.assertAlmostEqual(scale, 384 / 1080, places=3)

    def test_detector_finds_large_centered_text_and_clean_frame(self) -> None:
        root = SCOUT_DIR.parents[2]
        spec = json.loads((root / "config" / "ppocr.json").read_text("utf8"))
        model = root / "tools" / "models" / "opencv" / spec["model"]
        if not model.is_file():
            self.skipTest("ppocr model weights not present")
        import cv2 as cv
        import numpy as np

        det = text_hints.Detector(root)
        with tempfile.TemporaryDirectory() as tmp:
            clean_p = Path(tmp) / "clean.jpg"
            cv.imwrite(str(clean_p), np.full((720, 1280, 3), 24, dtype=np.uint8))
            self.assertEqual(det.detect(clean_p), [])

            banner_p = Path(tmp) / "banner.jpg"
            banner = np.full((720, 1280, 3), 30, dtype=np.uint8)
            cv.putText(banner, "LOGIC FILMS", (240, 390), cv.FONT_HERSHEY_SIMPLEX, 3.6, (235, 235, 235), 8, cv.LINE_AA)
            cv.imwrite(str(banner_p), banner)
            boxes = det.detect(banner_p)
            self.assertTrue(len(boxes) > 0, "expected PP-OCR to detect large centered LOGIC FILMS banner")

            low_c_p = Path(tmp) / "bright_white_banner.jpg"
            bright = np.full((216, 384, 3), 192, dtype=np.uint8)
            cv.putText(bright, "LOGIC FILMS", (52, 118), cv.FONT_HERSHEY_SIMPLEX, 1.35, (254, 254, 254), 3, cv.LINE_AA)
            cv.imwrite(str(low_c_p), bright)
            self.assertTrue(len(det.detect(low_c_p)) > 0, "expected CLAHE pass to catch bright white text on bright bg")


if __name__ == "__main__":
    unittest.main()
