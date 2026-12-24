"""The process inside the trace (tests/crash/record.py starts it under strace):
it runs the server and does what a person does to the wiki by hand, so that
all of it is in the log. Orders come as lines of JSON on stdin, each answered
with one on stdout; the end of stdin stops the server and ends it."""

import base64
import json
import os
import signal
import subprocess
import sys
from pathlib import Path

from tests import settings
from tests.goserver import GoServer


class Hands:
    def __init__(self, wiki: Path, log: Path):
        self.wiki, self.log = wiki, log
        self.server: GoServer | None = None

    def start(self, env: dict[str, str], flags: list[str], config: str) -> dict:
        """Starts the server; the caller gets its address."""
        self.server = GoServer(env, self.log, flags=flags, config=config, own_group=True)
        return {"host": self.server.host, "port": self.server.port, "pid": self.server.proc.pid}

    def stop(self) -> None:
        if self.server:
            self.server.stop()
            self.server = None

    def kill(self, group: bool) -> None:
        """SIGKILL to the server, or to its git children with it."""
        proc = self.server.proc
        if group:
            os.killpg(proc.pid, signal.SIGKILL)
        else:
            proc.kill()
        proc.wait()
        self.stop()

    def write(self, path: str, data: str, safely: bool) -> None:
        """A file edited in place, or written aside, synced and renamed."""
        to = self.wiki / path
        to.parent.mkdir(parents=True, exist_ok=True)
        if not safely:
            to.write_bytes(base64.b64decode(data))
            return
        aside = to.with_name(f".{to.name}.hand")
        with open(aside, "wb") as f:
            f.write(base64.b64decode(data))
            f.flush()
            os.fsync(f.fileno())
        aside.rename(to)

    def delete(self, path: str) -> None:
        (self.wiki / path).unlink()

    def commit(self, path: str, message: str, synced: bool) -> None:
        """git commit of one file, in the repository it is in. synced: git
        syncs what it writes, which by default it leaves to the system."""
        top = (self.wiki / path).parent
        while not (top / ".git").exists():
            if top == self.wiki:
                raise FileNotFoundError(f"{path} is in no repository")
            top = top.parent
        git = ["git", "-C", str(top), "-c", "safe.directory=*", "-c", "user.name=hand", "-c", "user.email=hand@example.com"]
        if synced:
            git += ["-c", "core.fsync=all"]
        name = str((self.wiki / path).relative_to(top))
        for args in (["add", "-A", "--", name], ["commit", "-q", "-m", message, "--", name]):
            r = subprocess.run([*git, *args], capture_output=True, text=True, env=settings.GIT_ENV)
            if r.returncode:
                raise RuntimeError(f"git {args[0]}: {r.stderr.strip() or r.stdout.strip()}")


def main() -> None:
    wiki, log = Path(sys.argv[1]), Path(sys.argv[2])
    os.umask(0o022)     # whatever it was, the log says it from here on
    settings.ZONE_DATA = wiki   # where GoServer writes the settings file
    hands = Hands(wiki, log)
    try:
        for line in sys.stdin:
            order = json.loads(line)
            try:
                answer = {"ok": getattr(hands, order.pop("do"))(**order)}
            except Exception as e:      # said to the caller, which fails with it
                answer = {"error": f"{type(e).__name__}: {e}"}
            print(json.dumps(answer), flush=True)
    finally:
        hands.stop()


if __name__ == "__main__":
    main()
