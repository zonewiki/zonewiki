"""The process inside the trace (tests/crash/record.py starts it under strace):
it runs the server and does what a person does to the wiki by hand, so that
all of it is in the log. Orders come as lines of JSON on stdin, each answered
with one on stdout; the end of stdin stops the server and ends it."""

import base64
import json
import os
import signal
import socket
import subprocess
import sys
import time
from pathlib import Path

from tests import settings
from tests.crash.image import age_locks
from tests.goserver import GoServer


class Hands:
    def __init__(self, wiki: Path, log: Path):
        self.wiki, self.log = wiki, log
        self.server: GoServer | None = None

    def start(self, env: dict[str, str], flags: list[str], config: str) -> dict:
        """Starts the server; the caller gets its address. With ZONE_IDLE_EXIT it
        gets a socket held here, as systemd holds one: on its own it stays."""
        holder = socket.create_server(("127.0.0.1", 0)) if "ZONE_IDLE_EXIT" in env else None
        more = {"addr": f"fd:{holder.fileno()}", "pass_fds": (holder.fileno(),)} if holder else {}
        try:
            self.server = GoServer(env, self.log, flags=flags, config=config, own_group=True, **more)
        finally:
            if holder:
                holder.close()      # the server's copy stays open: gone with it
        return {"host": self.server.host, "port": self.server.port, "pid": self.server.proc.pid}

    def wait(self, limit: float) -> int | str:
        """Until the server has ended by itself: its exit code; "late" where it
        hasn't in time, and is stopped."""
        try:
            code = self.server.proc.wait(limit)
        except subprocess.TimeoutExpired:
            code = "late"
        self.stop()
        return code

    def settle(self, group: int, limit: float) -> None:
        """Until no git of a killed server runs any more; then the locks they
        left are made old, as a start minutes later finds them."""
        until = time.monotonic() + limit
        while any(self._runs(int(p.name), group) for p in Path("/proc").iterdir() if p.name.isdigit()):
            if time.monotonic() > until:
                raise TimeoutError(f"a git of the killed server still runs after {limit:.0f} s")
            time.sleep(0.01)
        age_locks(self.wiki)

    def stop(self) -> int | str:
        """The server's exit code, "late" where it had to be killed. It takes
        no SIGTERM for itself: ended by that is ended well."""
        if not self.server:
            return 0
        self.server.stop()
        code, self.server = self.server.proc.returncode, None
        return "late" if code == -signal.SIGKILL else 0 if code == -signal.SIGTERM else code

    def kill(self, group: bool) -> None:
        """SIGKILL to the server, or to its git children with it."""
        proc = self.server.proc
        if group:
            os.killpg(proc.pid, signal.SIGKILL)
        else:
            proc.kill()
        proc.wait()
        self.stop()

    def _runs(self, pid: int, group: int) -> bool:
        """Whether pid is of the killed server's group, or a git on this wiki in
        one of its own."""
        try:
            name, _, rest = Path(f"/proc/{pid}/stat").read_text().rpartition(")")
            state, _, its = rest.split()[:3]
            return state not in "ZX" and (int(its) == group or "(git" in name and (
                str(self.wiki) in Path(f"/proc/{pid}/cmdline").read_text(errors="replace") or
                os.readlink(f"/proc/{pid}/cwd").startswith(str(self.wiki))))
        except OSError:     # gone meanwhile
            return False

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

    def commit(self, path: str, message: str, synced: bool, own: bool) -> str:
        """git commit of one file, in the repository it is in: its id. synced:
        all of its .git is on disk after it. git leaves that to the system by
        default, and with core.fsync=all it syncs an object before it has its
        name, and no folder, so a file system may still lose it. own: under the
        user.name the repository's settings give, not the person's."""
        top = (self.wiki / path).parent
        while not (top / ".git").exists():
            if top == self.wiki:
                raise FileNotFoundError(f"{path} is in no repository")
            top = top.parent
        git = ["git", "-C", str(top), "-c", "safe.directory=*"]
        if not own:
            git += ["-c", "user.name=hand", "-c", "user.email=hand@example.com"]
        if synced:
            git += ["-c", "core.fsync=all"]
        name = str((self.wiki / path).relative_to(top))
        for args in (["add", "-A", "--", name], ["commit", "-q", "-m", message, "--", name], ["rev-parse", "HEAD"]):
            r = subprocess.run([*git, *args], capture_output=True, text=True, env=settings.GIT_ENV)
            if r.returncode:
                raise RuntimeError(f"git {args[0]}: {r.stderr.strip() or r.stdout.strip()}")
        if synced:
            for folder, _, files in os.walk(top / ".git", topdown=False):
                for path in (*(os.path.join(folder, f) for f in files), folder):
                    try:
                        fd = os.open(path, os.O_RDONLY)
                    except FileNotFoundError:   # packed meanwhile by the server's git
                        continue
                    try:
                        os.fsync(fd)
                    finally:
                        os.close(fd)
        return r.stdout.strip()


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
