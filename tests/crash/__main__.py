"""./run.sh crash. How it ends: 0 nothing found, 1 findings about Zonewiki (none
are looked for yet), 2 an error of the harness, whatever it was; 143 where
SIGTERM stopped it."""

import signal
import sys
import traceback

FAILED, STOPPED = 2, 128 + signal.SIGTERM


class Stopped(BaseException):
    """SIGTERM: ends a run through its finally clauses, which stop the server."""


def _stop(signum, frame) -> None:
    signal.signal(signal.SIGTERM, signal.SIG_IGN)   # once: the cleaning up isn't cut short
    raise Stopped


def main(args: list[str]) -> int:
    # Process 1 of a container ignores a signal it has no handler for.
    signal.signal(signal.SIGTERM, _stop)
    try:
        from tests.crash import check   # here: an import that fails isn't a finding either
        return check.run(args)
    except Stopped:
        print("stopped (SIGTERM)", file=sys.stderr)
        return STOPPED
    except Exception as e:
        if type(e).__name__ != "HarnessError":
            traceback.print_exc()
        print(f"HARNESS ERROR (not a finding about Zonewiki): {e or type(e).__name__}", file=sys.stderr)
        return FAILED


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
