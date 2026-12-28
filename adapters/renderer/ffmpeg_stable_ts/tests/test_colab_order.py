"""One approved order keeps one limit: batches, restarts, a second window, a lost answer and a restored checkpoint.

The painter is a stand-in and the clock is a number, so nothing here waits or reaches a cloud."""
import json
import os
import shutil
import subprocess
import sys
import threading
from pathlib import Path
from zipfile import ZipFile

import pytest

LAB = Path(__file__).resolve().parents[4] / "scripts" / "colab"
sys.path.insert(0, str(LAB))
import ledger
import painter

ROWS = [{"name": f"d{i}.png", "role": "illustration", "prompt": "dragon", "seed": i} for i in range(5)]
ORDER = {"max_images": 2, "max_minutes": 1, "model": "m", "revision": "r"}


class Clock:
    now = 100.0

    def __call__(self):
        return self.now


class Desk:
    """One server: a folder, a clock and the calls it has made."""

    def __init__(self, folder, order=ORDER, took=1.0):
        self.folder, self.order, self.took, self.clock, self.calls = folder, order, took, Clock(), []
        self.open()

    def open(self):
        self.book = ledger.Ledger(self.folder, self.order, self.clock)

    def draw(self, job):
        self.calls.append(job["name"])
        self.clock.now += self.took
        return painter.rehearse(job)

    def play(self, run=None, limit=2, seconds=30, **more):
        return painter.paint(ROWS, self.order, run or self.draw, self.folder, limit=limit, seconds=seconds, real=True, spent=self.book, **more)


def test_three_batches_share_one_limit(tmp_path):
    d = Desk(tmp_path / "c")
    for _ in range(3):
        done = d.play(limit=1)
    assert len(d.calls) == len(done) == 2
    d.open()  # the kernel was started again
    assert len(d.play()) == 2 and len(d.calls) == 2 and "вичерпано" in d.book.why()
    look = d.book.outlook(3)
    assert look["used_images"] == 2 and "Не більше 2" in look["guarantee"] and "не зупиняє" in look["no_guarantee"]


def test_a_new_server_goes_on_from_the_checkpoint(tmp_path):
    one = Desk(tmp_path / "one")
    one.play(limit=1)
    painter.keep(one.folder, tmp_path / "checkpoints.zip")
    assert painter.restore(tmp_path / "checkpoints.zip", tmp_path / "two") == 1
    two = Desk(tmp_path / "two")
    assert two.book.known
    two.play()
    two.play()
    assert one.calls + two.calls == ["d0.png", "d1.png"]
    # The same file twice changes nothing, and an older file never gives calls back.
    painter.restore(tmp_path / "checkpoints.zip", two.folder)
    painter.restore(tmp_path / "checkpoints.zip", two.folder)
    assert two.book.state()["calls"] == 2


def test_two_servers_are_added_up(tmp_path):
    """They cannot see each other. What was spent on both is counted as soon as the records meet."""
    a, b = Desk(tmp_path / "a"), Desk(tmp_path / "b")
    a.play()
    b.play()
    painter.keep(b.folder, tmp_path / "b.zip")
    painter.restore(tmp_path / "b.zip", a.folder)
    assert a.book.state()["calls"] == 4 and a.book.why()


def test_a_second_window_is_refused(tmp_path):
    d, inside, go, errors = Desk(tmp_path / "c"), threading.Event(), threading.Event(), []
    other = ledger.Ledger(d.folder, ORDER, d.clock)

    def slow(job):
        inside.set()
        assert go.wait(10)
        return d.draw(job)

    def work():
        try:
            d.play(slow, limit=1)
        except Exception as exc:  # noqa: BLE001 - shown by the main thread
            errors.append(exc)

    t = threading.Thread(target=work)
    t.start()
    assert inside.wait(10)
    with pytest.raises(ledger.Busy, match="іншому вікні"):
        painter.paint(ROWS, ORDER, d.draw, d.folder, limit=2, seconds=30, real=True, spent=other)
    with pytest.raises(ledger.Busy):
        ledger.Ledger(d.folder, ORDER)
    go.set()
    t.join(10)
    assert not errors and len(d.calls) == 1
    painter.paint(ROWS, ORDER, d.draw, d.folder, limit=2, seconds=30, real=True, spent=other)
    assert len(d.calls) == 2


def test_a_dead_process_leaves_the_call_spent_and_the_lock_free(tmp_path):
    folder = tmp_path / "c"
    code = ("import os, sys; sys.path.insert(0, sys.argv[1]); import painter, ledger, json; rows, order = json.loads(sys.argv[3]);"
            "painter.paint(rows, order, lambda job: os._exit(7), painter.Path(sys.argv[2]), limit=2, seconds=30, real=True,"
            " spent=ledger.Ledger(painter.Path(sys.argv[2]), order))")
    assert subprocess.run([sys.executable, "-c", code, LAB, folder, json.dumps([ROWS, ORDER])], env=os.environ | {"PYTHONUTF8": "1"}, check=False).returncode == 7
    d = Desk(folder)
    s = d.book.state()
    assert s["calls"] == 1 and s["unknown"] == ["d0.png"] and 25 < s["seconds"] <= 31  # the lost call costs all the time it could take
    assert d.play().keys() == {"d1.png"} and d.calls == ["d1.png"]  # it is not repeated by itself
    d = Desk(tmp_path / "wide", ORDER | {"max_images": 3})
    with pytest.raises(KeyboardInterrupt):
        d.play(lambda job: (_ for _ in ()).throw(KeyboardInterrupt))
    assert "d0.png" not in d.play(limit=1) and "d0.png" in d.play(again=("d0.png",)) and d.book.why()
    assert d.book.state()["unknown"] == []


def test_a_failed_call_is_spent_too(tmp_path):
    d = Desk(tmp_path / "c")

    def fail(job):
        d.calls.append(job["name"])
        raise TimeoutError

    for _ in range(2):
        with pytest.raises(TimeoutError):
            d.play(fail)
    assert d.play() == {} and len(d.calls) == 2
    d.book.hold = None
    with pytest.raises(ledger.Busy):
        d.book.call("x.png", dict, 1)
    with d.book, pytest.raises(ledger.Spent):
        d.book.call("x.png", dict, 1)


def test_the_time_of_the_order(tmp_path):
    d = Desk(tmp_path / "c", ORDER | {"max_images": 9}, took=12)
    assert len(d.play(limit=9, seconds=30)) == 3  # the batch ends after 30 seconds, the third call may run over
    d.clock.now += 5  # the server stands connected between the batches
    assert len(d.play(limit=9, seconds=30)) == 4 and d.book.state()["seconds"] == 53  # a fifth call would not fit into the minute
    look = d.book.outlook(5)
    assert look["forecast_minutes"] == 1.0 and look["used_minutes"] <= look["max_minutes"]
    d.clock.now += 60
    before = len(d.calls)
    d.play(limit=9, seconds=30)
    assert len(d.calls) == before and "Час замовлення" in d.book.why()


def test_records_are_checked(tmp_path):
    d = Desk(tmp_path / "c")
    d.play(limit=1)
    with d.book.path.open("ab") as f:
        f.write(b'{"id": "cut by a power lo')
    d.open()
    d.play()
    assert len(d.calls) == 2 and d.book.state()["calls"] == 2
    good = d.book.path.read_bytes()
    d.book.path.write_bytes(b"{}\n" + good)
    with pytest.raises(ValueError, match="пошкоджено"):
        d.play()
    bad = tmp_path / "bad.zip"
    with ZipFile(bad, "w") as z:
        z.writestr(ledger.NAME, b'{"event":"end"}\n' + good)
    with pytest.raises(ValueError):
        painter.restore(bad, tmp_path / "new")
    # Changed jobs do not refill the same permission. A new permission is a new order.
    shutil.copytree(d.folder, tmp_path / "next")
    (tmp_path / "next" / ledger.NAME).write_bytes(good)
    assert ledger.Ledger(tmp_path / "next", ORDER).why() and not ledger.Ledger(tmp_path / "next", ORDER | {"order": "2"}).why()


def test_no_promise_of_a_money_limit():
    order = {"approved": True, "model": "m", "revision": "a" * 40, "license": "l", "source": "a/b", "weights": {"x": "y"}, "min_vram_mib": 1,
             "budget_units": 1, "max_images": 1, "max_minutes": 1}
    assert not painter.ready(order) and "жорсткої" in painter.ready(order | {"hard_budget": True})
    with pytest.raises(ValueError, match="журналу"):
        painter.paint(ROWS, ORDER, None, Path("x"), limit=1, seconds=1, real=True)
