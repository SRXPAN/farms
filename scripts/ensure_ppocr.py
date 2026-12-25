"""Install the optional PP-OCRv3 detector from OpenCV Zoo, or verify it offline with --check."""

import argparse
import json
import sys
from pathlib import Path

from model_download import ensure

ROOT = Path(__file__).resolve().parents[1]
REV = "b32d27c8f138ffd625efc52e2d82f8b7d54dabc7"
DIRECTORY = f"/opencv/opencv_zoo/{REV}/models/text_detection_ppocr"
NOTICE_SHA = "609aaac97719da6b71cd3ffd08b5de08b75f582e5c50a196fab522b6d5087714"


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="no writes or network")
    args = parser.parse_args()
    base = ROOT / "tools" / "models" / "opencv"
    cfg = json.loads((ROOT / "config" / "ppocr.json").read_text("utf8"))
    model = cfg["model"]
    if Path(model).name != model or not model.endswith(".onnx") or not base.resolve().is_relative_to(ROOT):
        raise SystemExit("Unexpected model location")
    try:
        ensure(base / (model + ".LICENSE"), f"https://raw.githubusercontent.com{DIRECTORY}/LICENSE",
               NOTICE_SHA, args.check)
        ensure(base / model, f"https://media.githubusercontent.com/media{DIRECTORY}/{model}", cfg["sha256"], args.check)
        if (base / model).stat().st_size != cfg["size_bytes"]:
            raise ValueError("unexpected detector size")
    except (OSError, ValueError) as exc:
        print("FAIL PP-OCR", type(exc).__name__, file=sys.stderr)
        return 1
    print("OK PP-OCR", model, cfg["sha256"][:12])
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
