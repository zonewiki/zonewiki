"""./run.sh crash. How it ends: 0 nothing found, 1 findings about Zonewiki, 2 an
error of the harness, whatever it was; 143 where SIGTERM stopped it (a hunt
stopped so writes its summary and ends by what it found)."""

import argparse
import os
import re
import signal
import sys
import traceback

FAILED, STOPPED = 2, 128 + signal.SIGTERM


class Stopped(BaseException):
    """SIGTERM: ends a run through its finally clauses, which stop the server."""


def _stop(signum, frame) -> None:
    signal.signal(signal.SIGTERM, signal.SIG_IGN)   # once: the cleaning up isn't cut short
    raise Stopped


def _seconds(said: str) -> float:
    if not (parts := re.fullmatch(r"(\d+(?:\.\d+)?)([smh])", said)):
        raise argparse.ArgumentTypeError(f"{said!r} is no time: 90s, 10m, 8h")
    return float(parts[1]) * {"s": 1, "m": 60, "h": 3600}[parts[2]]


def run(args: list[str]) -> int:
    parser = argparse.ArgumentParser(prog="./run.sh crash", description="Power cuts and kills against the real server (tests/crash).")
    parser.add_argument("do", nargs="?", default="hunt", choices=("hunt", "judge", "plants", "check", "short", "epoch"),
                        help="hunt (the default); judge FOLDER: a finding's folder again; plants [NAME…]: faults put in, each to be found; "
                             "check: the recorder and the model alone; short [NAME…]: the suites' short check, or whether it catches a plant")
    parser.add_argument("names", nargs="*", metavar="FOLDER|NAME")
    parser.add_argument("--seed", type=int)
    parser.add_argument("--for", dest="seconds", type=_seconds, default=600.0, metavar="8h", help="how long a hunt goes on (10m)")
    parser.add_argument("--jobs", type=int, default=3, choices=range(1, 9))
    try:
        said = parser.parse_args(args)
    except SystemExit as e:     # argparse's own: it has said why
        return FAILED if e.code else 0
    if (len(said.names) != 1) if said.do in ("judge", "epoch") else said.names and said.do not in ("plants", "short"):
        print(f"./run.sh crash {said.do} takes " + ("one folder" if said.do == "judge" else "no name"), file=sys.stderr)
        return FAILED
    os.environ["GOMAXPROCS"] = "2"
    # Here: an import that fails isn't a finding either.
    if said.do == "check":
        from tests.crash import check
        return check.run()
    if said.do == "short":
        from tests.crash import hunt, short
        return short.caught(said.names) if said.names else short.run(hunt.work_folder())
    if said.do == "epoch":
        import json

        from tests.crash import epoch
        with open(said.names[0], encoding="utf-8") as spec:
            epoch.run(json.load(spec))
        return 0
    from tests.crash import hunt
    work = hunt.work_folder()
    if said.do == "judge":
        return hunt.judge(work, said.names[0])
    if said.do == "plants":
        return hunt.plant(work, said.names, said.seed, said.jobs)
    return hunt.hunt(work, said.seed, said.seconds, said.jobs)


def main(args: list[str]) -> int:
    # Process 1 of a container ignores a signal it has no handler for.
    signal.signal(signal.SIGTERM, _stop)
    try:
        return run(args)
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
