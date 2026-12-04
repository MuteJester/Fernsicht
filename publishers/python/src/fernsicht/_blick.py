"""blick: a progress bar that reports to a local fernsicht supervisor.

Under ``fernsicht run`` (``FERNSICHT_JOB`` is set) the bar prints
``__fernsicht__ {json}`` lines to stdout; the supervisor strips them from
the output and records the progress. Anywhere else it is a plain
one-line terminal bar on stderr, and it never writes to stdout.
"""

from __future__ import annotations

import json
import os
import sys
import time
import warnings
from typing import Any, Generic, Iterable, Iterator, TypeVar

T = TypeVar("T")

_PREFIX = "__fernsicht__ "
# Minimum seconds between progress lines (supervised) or redraws (tty).
_EMIT_INTERVAL = 0.5
# Keyword arguments accepted by 0.1 that no longer mean anything.
_LEGACY_KWARGS = ("server_url", "max_viewers")


def _supervised() -> bool:
    return bool(os.environ.get("FERNSICHT_JOB"))


def _pop_legacy(kwargs: dict[str, Any], where: str) -> None:
    for name in _LEGACY_KWARGS:
        if name in kwargs:
            kwargs.pop(name)
            warnings.warn(
                f"{where}(): `{name}` is ignored since fernsicht 1.0 "
                "(there is no server or viewer any more)",
                DeprecationWarning,
                stacklevel=3,
            )
    if kwargs:
        raise TypeError(f"{where}() got unexpected keyword argument(s): {', '.join(kwargs)}")


class FernsichtBar(Generic[T]):
    """A progress bar that reports to fernsicht when run under it.

    Usage::

        from fernsicht import blick
        for item in blick(range(1000), desc="Processing"):
            process(item)

        with manual(total=500) as bar:
            for batch in loader:
                train(batch)
                bar.update(len(batch))
    """

    def __init__(
        self,
        iterable: Iterable[T] | None = None,
        desc: str | None = None,
        total: int | None = None,
        unit: str = "it",
        disable: bool = False,
        file: Any = None,
    ) -> None:
        self._iterable = iterable
        self._desc = desc
        self._unit = unit
        self._disable = disable
        self._file = file if file is not None else sys.stderr
        if total is None and iterable is not None and hasattr(iterable, "__len__"):
            total = len(iterable)  # type: ignore[arg-type]
        # int() so numpy integers and floats such as 100.0 work: the
        # supervisor's line protocol only takes whole numbers.
        self._total = int(total) if total is not None else None
        self._n: float = 0
        self._supervised = _supervised()
        self._started = False
        self._closed = False
        self._start_time = time.monotonic()
        self._last_emit = float("-inf")
        self._drew = False
        self._reported_n: float | None = None

    # -- state -------------------------------------------------------------

    @property
    def n(self) -> int:
        return int(self._n)

    @property
    def total(self) -> int | None:
        return self._total

    @property
    def desc(self) -> str | None:
        return self._desc

    def __len__(self) -> int:
        if self._total is None:
            raise TypeError("progress bar has no known total")
        return self._total

    # -- updates -------------------------------------------------------------

    def update(self, n: int = 1) -> None:
        if self._disable or self._closed:
            return
        self._ensure_started()
        self._n += n
        now = time.monotonic()
        if now - self._last_emit >= _EMIT_INTERVAL:
            self._last_emit = now
            self._report()

    def set_description(self, desc: str | None = None) -> None:
        self._desc = desc
        if self._disable or self._closed or not self._started:
            return
        if self._supervised:
            self._emit({"event": "label", "label": self._label()})

    def close(self) -> None:
        if self._closed:
            return
        self._closed = True
        if self._disable:
            return
        if not self._started and self._n == 0 and not (
            self._iterable is None and self._total
        ):
            # Nothing ran (an empty iterable, or a manual bar with no
            # total that was never updated): report no job at all
            # rather than a 0-item one.
            return
        self._ensure_started()
        if self._reported_n != self._n:
            self._report()
        if self._supervised:
            self._emit({"event": "end"})
        elif self._drew:
            self._file.write("\n")
            self._file.flush()

    # -- iteration / context -------------------------------------------------

    def __iter__(self) -> Iterator[T]:
        if self._iterable is None:
            raise TypeError("manual() bars are not iterable; call update()")
        try:
            for item in self._iterable:
                # Start before the body runs, so a crash on the first
                # item is still reported (as 0/total, then end).
                self._ensure_started()
                yield item
                self.update(1)
        finally:
            self.close()

    def __enter__(self) -> FernsichtBar[T]:
        return self

    def __exit__(self, exc_type: object, *exc: object) -> None:
        if exc_type is not None and not self._closed:
            self._ensure_started()
        self.close()

    # -- output ----------------------------------------------------------------

    def _label(self) -> str:
        desc = "" if self._desc is None else str(self._desc)
        return desc if desc.strip() else "fernsicht"

    def _ensure_started(self) -> None:
        if self._started or self._disable:
            return
        self._started = True
        if self._supervised:
            self._emit({"event": "start", "label": self._label()})

    def _report(self) -> None:
        self._reported_n = self._n
        if self._supervised:
            n = int(self._n)
            line: dict[str, Any] = {"n": n}
            if self._total is not None and self._total > 0:
                line["n"] = min(n, self._total)
                line["total"] = self._total
            line["unit"] = self._unit
            self._emit(line)
        else:
            self._draw()

    def _emit(self, obj: dict[str, Any]) -> None:
        # Reporting progress must never break the user's loop: a closed
        # or missing stdout, or a broken pipe after the supervisor died,
        # only loses the progress line.
        try:
            sys.stdout.write(_PREFIX + json.dumps(obj, separators=(",", ":")) + "\n")
            sys.stdout.flush()
        except (OSError, ValueError, TypeError, AttributeError):
            pass

    def _draw(self) -> None:
        isatty = getattr(self._file, "isatty", None)
        if not (isatty and isatty()):
            return
        label = self._label()
        if self._total:
            n = int(self._n)
            elapsed = time.monotonic() - self._start_time
            rate = n / elapsed if elapsed > 0 else 0.0
            pct = min(n, self._total) / self._total * 100
            text = f"{label}: {pct:3.0f}% {n}/{self._total} [{rate:.1f} {self._unit}/s]"
        else:
            text = f"{label}: {int(self._n)} {self._unit}"
        self._file.write("\r" + text)
        self._file.flush()
        self._drew = True


def blick(
    iterable: Iterable[T] | None = None,
    desc: str | None = None,
    total: int | None = None,
    unit: str = "it",
    disable: bool = False,
    file: Any = None,
    **kwargs: Any,
) -> FernsichtBar[T]:
    """Wrap an iterable in a progress bar that fernsicht can see."""
    _pop_legacy(kwargs, "blick")
    return FernsichtBar(iterable, desc=desc, total=total, unit=unit, disable=disable, file=file)


def manual(
    total: int | None = None,
    desc: str | None = None,
    unit: str = "it",
    disable: bool = False,
    file: Any = None,
    **kwargs: Any,
) -> FernsichtBar[Any]:
    """Create a progress bar you advance yourself with ``update(n)``."""
    _pop_legacy(kwargs, "manual")
    return FernsichtBar(None, desc=desc, total=total, unit=unit, disable=disable, file=file)
