"""Install the optional CLIP ViT-B/32 weights (MIT, 606 MB) for shot matching, or verify them with --check."""

import argparse
import sys
from pathlib import Path

from model_download import ensure

BASE = Path(__file__).resolve().parents[1] / "tools" / "models" / "clip"
FILES = {
    "vision": ("e0c24ed0fa57fa3e4f97f30de74c51d944036ace", {
        "config.json": "43bfed060ab82f57833bdd09acdcc2731995cb984651732a9d2b399e63113b9c",
        "preprocessor_config.json": "ce945ef831c9972c135b5b198a03d8eeb70478cd69c0238f24caf1903a9965e6",
        "model.onnx": "c68d3d9a200ddd2a8c8a5510b576d4c94d1ae383bf8b36dd8c084f94e1fb4d63"}),
    "text": ("48ca1db27cb4063eb311ec2aa7f087a808112876", {
        "config.json": "4d5923d94bbc4e29864de837df14c138c12b93a0b738c64f3ca41f0c539e17b7",
        "special_tokens_map.json": "2cdb3b8331a60c92fc1e55a13e9fd61fd2293c5a51275fdcccd62b780052530e",
        "tokenizer.json": "b68d571997a1f81bf521fb73806740ddb91e4ed6666cb6e996c066bb289cf55b",
        "tokenizer_config.json": "6bdcee9ccce2a16ca2b4c0c5ed00b42c50ea225f4472a8c4c1e963a2902c2881",
        "model.onnx": "4dbe762b11e36488304471e439cde89da053ad7acaddbf9e096745d142ec8d8b"}),
}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="no writes or network")
    args = parser.parse_args()
    try:
        for part, (rev, files) in FILES.items():
            for name, sha in files.items():
                ensure(BASE / part / name, f"https://huggingface.co/Qdrant/clip-ViT-B-32-{part}/resolve/{rev}/{name}",
                       sha, args.check, cap=400_000_000 if name == "model.onnx" else 4_000_000)
    except (OSError, ValueError) as exc:
        print("FAIL CLIP", type(exc).__name__, exc, file=sys.stderr)
        return 1
    print("OK CLIP", BASE)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
