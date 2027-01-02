"""Exit codes of the import worker. The backend maps each code to a fixed message."""
from __future__ import annotations

EXIT_FAILED = 1
EXIT_NOT_CONFIGURED = 2
EXIT_BROKER_REFUSED = 3
EXIT_TIMED_OUT = 4
EXIT_UNREACHABLE = 5
EXIT_UNREADABLE = 6


class WorkerError(Exception):
    """A failure with a known cause. It carries the exit code only, never broker text."""

    def __init__(self, code: int) -> None:
        super().__init__(code)
        self.code = code
