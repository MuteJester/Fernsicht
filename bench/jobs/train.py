"""A fake training run: a tqdm bar over 50 epochs on stderr.

BENCH_DURATION sets the length in seconds (default 240). With
BENCH_FAIL_AT=F it dies with a CUDA out-of-memory error at that fraction.
"""
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _common import settings, write_end  # noqa: E402

from tqdm import tqdm  # noqa: E402

EPOCHS = 50


def main():
    duration, fail_at = settings()
    step = duration / EPOCHS
    for epoch in tqdm(range(1, EPOCHS + 1), desc="train", unit="epoch"):
        time.sleep(step)
        if fail_at is not None and epoch >= round(EPOCHS * fail_at):
            raise RuntimeError("CUDA out of memory. Tried to allocate 2.00 GiB")
        if epoch % 10 == 0:
            tqdm.write(f"epoch {epoch}: loss={1.0 / epoch:.4f} val_acc={0.5 + epoch / 120:.3f}", file=sys.stderr)
    print("training complete; saved model.pt")


if __name__ == "__main__":
    code = 1
    try:
        main()
        code = 0
    finally:
        write_end(code)
