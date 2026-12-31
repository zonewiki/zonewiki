"""Zonewiki's server under the tests: the `client` fixture talks HTTP to a Go
server on the test's wiki, the browser tests drive one.

GoClient takes the calls of Flask's test client, which the tests were
written for (get/post/put/delete with headers, data, json, query_string,
content_type, follow_redirects; set_cookie), and answers with werkzeug's
TestResponse. The settings a test
patches in tests/settings.py (a password, HOSTS …) go to the server
as its environment (and settings file, .zone/config): when they change, the
server restarts on the same wiki before the next request."""

import base64
import hashlib
import http.client
import json
import os
import re
import shutil
import socket
import subprocess
import tempfile
import threading
import weakref
from http.cookies import SimpleCookie
from pathlib import Path
from urllib.parse import quote

from werkzeug.datastructures import Headers
from werkzeug.test import EnvironBuilder, TestResponse

from tests import settings

REPO = Path(__file__).resolve().parent.parent
_binary: Path | None = None


def binary() -> Path:
    """The server, built once per test run: by the first process (pytest's,
    or with xdist its controller, before the workers start), which hands its
    path on in ZONE_TEST_BINARY. With ZONE_TEST_RACE it is built with Go's race
    detector (which needs cgo and a C compiler), and a race ends it."""
    global _binary
    if _binary is None:
        if os.environ.get("ZONE_TEST_BINARY"):
            _binary = Path(os.environ["ZONE_TEST_BINARY"])
        else:
            out = Path(tempfile.mkdtemp(prefix="zonewiki_go_")) / "zonewiki"
            go = shutil.which("go") or "go"
            race = bool(os.environ.get("ZONE_TEST_RACE"))
            subprocess.run([go, "build", *(["-race"] if race else []), "-o", str(out), "."], cwd=REPO / "go", check=True,
                           env={**os.environ, **({"CGO_ENABLED": "1"} if race else {})})
            if race:
                os.environ.setdefault("GORACE", "halt_on_error=1")
            os.environ["ZONE_TEST_BINARY"] = str(out)
            _binary = out
    return _binary


def _settings() -> dict[str, str]:
    """The environment that gives the server the deployment's settings now
    (the wiki's are in its settings file: config_text)."""
    env = {
        "ZONE_DATA": str(settings.ZONE_DATA),
        "ZONE_BUILD": settings.ZONE_BUILD,
        "ZONE_HOST_DATA": settings.ZONE_HOST_DATA,
        "ZONE_ALLOW_REMOTE": "1" if settings.ZONE_ALLOW_REMOTE else "",
        **settings.ENV,
    }
    if not settings.GIT_ENABLED:
        # No git on its PATH: the server finds none.
        env["PATH"] = os.pathsep.join(d for d in os.environ.get("PATH", "").split(os.pathsep)
                                      if d and not os.path.exists(os.path.join(d, "git")))
    return env


def config_text() -> str:
    """The settings file the server gets (.zone/config): the wiki's settings
    that differ from Zonewiki's defaults, CONFIG_FILE, then the users; "" when
    there is nothing to say (the wiki then has no file)."""
    noshare = [f"#{t}" for t in sorted(settings.NOSHARE_TAGS)] + list(settings.NOSHARE_FOLDERS)
    values = {
        "base-url": settings.BASE_URL,
        "query-log": "yes" if settings.QUERY_LOG else "",
        "git-remote": settings.GIT_REMOTE,
        "hosts": ", ".join(sorted(settings.HOSTS)),
        "locale": settings.LOCALE,
        "date-format": settings.DATE_FORMAT,
    }
    text = "".join(f"{key} = {value}\n" for key, value in values.items() if value)
    if noshare != ["#noshare"]:
        text += f"noshare = {', '.join(noshare)}\n"
    text += settings.CONFIG_FILE
    for name, (password, token) in settings.USERS.items():
        text += f"\n[user {name}]\npassword = {password_hash(password)}\n"
        if name == settings.TEST_USER and not token:
            token = settings.MCP_TOKEN
        if token:
            text += f"mcp-token = {token_hash(token)}\n"
        for key, value in settings.USER_SETTINGS.get(name, {}).items():
            text += f"{key} = {value}\n"
    for group, includes in settings.GROUPS.items():
        text += f"\n[group {group}]\nincludes = {includes}\n"
    return text


def token_hash(token: str) -> str:
    """An MCP token as the settings file keeps it (go/internal/store/configfile.go)."""
    return "sha256:" + hashlib.sha256(token.encode()).hexdigest()


# The settings file each wiki got last (path → text): a file the tests
# wrote is removed when the settings no longer give one.
_written: dict[Path, str] = {}


def write_config(text: str) -> None:
    """Gives the wiki the settings file text (none for "", unless a test
    wrote one there itself)."""
    path = Path(settings.ZONE_DATA) / ".zone" / "config"
    if text:
        path.parent.mkdir(exist_ok=True)
        path.write_text(text, encoding="utf-8")
        path.chmod(0o600)
        _written[path] = text
    elif path in _written:
        if path.exists() and path.read_text(encoding="utf-8") == _written[path]:
            path.unlink()
        del _written[path]


def group_spaces(text: str) -> dict[str, str]:
    """The space's file each group a settings file names would have, by the
    group: `@<group>:writes`, and its owners (owners = … in its [group …]
    section) as owners, as an upgraded wiki has it
    (accesstest.WriteGroupSpaces, for the Go tests), so a group's folder,
    <group>/, is its people's as it was when a group was its
    folder's one member. A group is named by a user's groups, a section of
    its own, or another's includes."""
    groups: dict[str, list[str]] = {}
    section = ""
    for line in text.splitlines():
        line = line.strip()
        if line.startswith("[") and line.endswith("]"):
            section = " ".join(line[1:-1].split())
            if section.startswith("group "):
                groups.setdefault(section.removeprefix("group "), [])
            continue
        key, _, value = (part.strip() for part in line.partition("="))
        names = [w.strip().removeprefix("@").lower() for w in value.replace(",", " ").split()]
        if key in ("groups", "includes") and section:
            for g in names:
                groups.setdefault(g, [])
        elif key == "owners" and section.startswith("group "):
            groups.setdefault(section.removeprefix("group "), []).extend(names)
    keep = ("private", "main", "everyone", "admins", "shared")
    # An owner called everyone or admins is left out, as WriteGroupSpaces
    # leaves them out: a member list reads the word, never that user.
    return {g: ", ".join([f"@{g}:writes"] + [f"{o}:owns" for o in owners if o not in ("everyone", "admins")])
            for g, owners in sorted(groups.items()) if g not in keep}


# The spaces' files each wiki got from group_spaces (path → text): one the
# tests wrote themselves, or changed, is left as it is.
_spaces_written: dict[Path, str] = {}


def write_group_spaces(config: str) -> None:
    """Gives the wiki a space's file for each group its settings file names
    (group_spaces), where it has none or the one written here before."""
    folder = Path(settings.ZONE_DATA) / ".zone" / "spaces"
    for group, members in group_spaces(config).items():
        path, text = folder / group, f"members = {members}\n"
        if path.exists() and path.read_text(encoding="utf-8") != _spaces_written.get(path):
            continue
        folder.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8")
        path.chmod(0o600)
        _spaces_written[path] = text


MAIN_SPACE = "members = everyone:writes, admins:owns\n"
"""The main space's file as a wiki made with users has it
(go/internal/access/spacefile.go WriteMainSpace): main/ is every
user's, as it was before the main space had a list."""


def write_main_space(config: str) -> None:
    """Gives a wiki whose settings file names users the main space's file
    (MAIN_SPACE), where it has none or the one written here before: one a
    test wrote or changed is left as it is. A test that takes it away does
    so while Zonewiki runs, or after the server's start."""
    if not re.search(r"^\s*\[\s*user\s", config, re.M):
        return
    path = Path(settings.ZONE_DATA) / ".zone" / "spaces" / "main"
    if path.exists() and path.read_text(encoding="utf-8") != _spaces_written.get(path):
        return
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(MAIN_SPACE, encoding="utf-8")
    path.chmod(0o600)
    _spaces_written[path] = MAIN_SPACE


def password_hash(password: str, iterations: int = 1000) -> str:
    """A password's hash as `zonewiki user add` makes it (go/internal/access/users.go), with a
    fixed salt so the settings, and so the server, stay the same between
    requests, and few iterations, so a login is quick."""
    salt = b"zone-tests-salt!"
    key = hashlib.pbkdf2_hmac("sha256", password.encode(), salt, iterations, 32)
    b64 = lambda b: base64.b64encode(b).decode().rstrip("=")
    return f"pbkdf2-sha256:{iterations}:{b64(salt)}:{b64(key)}"


def _flags() -> list[str]:
    """The flags for what a test sets that isn't a setting: Zonewiki's docs
    folder (for zone_help), and the semantic index with the tests' fake
    embedder (tests/semantic.py); and --init, as the tests' wikis are made
    with their files before the first start."""
    flags = ["--init", "--docs", str(settings.DOCS or "/nonexistent")]
    if settings.SEMANTIC is not None:
        flags += ["--semantic-test", json.dumps(settings.SEMANTIC.flag())]
    return flags


class GoServer:
    """One Go server process, on addr (a free port: 127.0.0.1:0; unix:PATH: a socket)."""

    def __init__(self, env: dict[str, str], log: Path, addr: str = "127.0.0.1:0", flags: list[str] = (),
                 config: str | None = None, pass_fds: tuple[int, ...] = (), own_group: bool = False,
                 write_settings: bool = True):
        """own_group: the server leads a process group of its own, its git
        children in it, so a kill can take them together (tests/crash).
        write_settings: the settings file and the spaces' files that go
        with it are written first; else they stay as they lie."""
        self.env, self.flags = env, list(flags)
        LiveServer.stop_on(env.get("ZONE_DATA"))   # one Zonewiki per folder: else this start is refused
        self.config = config_text() if config is None else config
        if write_settings:
            write_config(self.config)
            write_group_spaces(self.config)
            write_main_space(self.config)
        base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
        self.binary = binary()   # built before PATH might lose go
        self.log = open(log, "ab")
        self.proc = subprocess.Popen(
            [str(self.binary), "--addr", addr, "--public", str(REPO / "public"), *self.flags],
            env={**base, **env}, stdout=subprocess.PIPE, stderr=self.log, pass_fds=pass_fds,
            process_group=0 if own_group else None)
        line = self.proc.stdout.readline().decode()
        if " listening on " not in line:
            self.stop()
            said = Path(log).read_text(encoding="utf-8", errors="replace")[-2000:]   # the log goes with the container
            raise RuntimeError(f"Go server didn't start (code {self.proc.returncode}): {line!r}, log {log}:\n{said}")
        where = line.rsplit(" ", 1)[1].strip()
        if where.startswith("unix:"):   # a socket: no port
            self.host, self.port = where, 0
        else:
            host, port = where.rsplit(":", 1)
            self.host, self.port = host, int(port)

    def stop(self) -> None:
        self.proc.terminate()
        try:
            self.proc.wait(5)
        except subprocess.TimeoutExpired:
            self.proc.kill()
            self.proc.wait()   # gone, its folder's lock with it: the next start would be refused
        self.proc.stdout.close()
        self.log.close()


class LiveServer:
    """The test's Go server, started on first use and restarted (on the same
    port, when given one) when the settings (or _flags) change."""

    _all: "weakref.WeakSet[LiveServer]" = weakref.WeakSet()

    def __init__(self, log: Path, port: int = 0):
        self.log, self.port = log, port
        self.server: GoServer | None = None
        LiveServer._all.add(self)

    @classmethod
    def stop_on(cls, data: str | None) -> None:
        """Stops the live servers running on the wiki at data, which
        start again at their next request: a server started there by hand
        (git_setup's, a test's own GoServer) is refused beside one, as
        Zonewiki takes the folder's lock (One Zonewiki per folder in
        docs/spec/deployment.md). It stops them without a word, so a test
        that means to see a second start refused starts it with its own
        subprocess, not GoServer."""
        for live in list(cls._all):
            if live.server and data and live.server.env.get("ZONE_DATA") == data:
                live.stop()

    @classmethod
    def running_on(cls, data: str) -> "LiveServer | None":
        """The live server running on the wiki at data, if one is."""
        return next((live for live in list(cls._all) if live.server and live.server.env.get("ZONE_DATA") == data), None)

    @classmethod
    def started_as(cls, env: dict[str, str], flags: list[str]) -> bool:
        """Whether a live server runs with env, flags and the settings as
        they are now: its start did what a start does to its wiki, and
        a request keeps it running (ensure)."""
        return any(live.server and (live.server.env, live.server.flags, live.server.config) == (env, flags, config_text())
                   for live in list(cls._all))

    def ensure(self) -> GoServer:
        env, flags, config = _settings(), _flags(), config_text()
        if self.server and (self.server.env, self.server.flags, self.server.config) != (env, flags, config):
            self.stop()
        if not self.server:
            self.server = GoServer(env, self.log, f"127.0.0.1:{self.port}", flags, config)
        return self.server

    def restart(self) -> None:
        """The running server stopped and started again on the files as they
        lie, the settings file too, which a test or the server itself may
        have changed since the last start wrote it. Where the test has
        changed the settings, that is ensure's start, which writes them.
        One that has ended by itself fails the test: a new one would hide it."""
        was = self.server
        assert was.proc.poll() is None, (f"the server has ended by itself with {was.proc.returncode} before the test "
                                         f"started it again: see its log, {self.log}")
        if self.ensure() is was:
            self.stop()
            self.server = GoServer(was.env, self.log, f"127.0.0.1:{self.port}", was.flags, was.config, write_settings=False)

    def stop(self) -> None:
        if self.server:
            self.server.stop()
            self.server = None


def session_port() -> int:
    """A port for a worker's session, which its servers start and stop on,
    test after test. Not one the kernel hands out for port 0 (Linux's
    ephemeral range starts at 32768): between two tests the port is free,
    and a server on port 0, another worker's, or Chromium's connection
    could take it, failing every test the worker has left. Each worker has
    a block of its own (gw3: 20300…20399), the first free port in it."""
    worker = os.environ.get("PYTEST_XDIST_WORKER", "gw0").removeprefix("gw")
    start = 20000 + 100 * (int(worker) if worker.isdigit() else 0)
    for port in range(start, start + 100):
        with socket.socket() as s:
            try:
                s.bind(("127.0.0.1", port))
            except OSError:
                continue
            return port
    raise RuntimeError(f"no free port in {start}…{start + 99}")


class _Cookie:
    def __init__(self, key, value):
        self.key, self.value = key, value


def task_address(url: str) -> str:
    """url with a private space's task in it, <id>@~/<user>/<space>, as one
    segment, as the browser sends it; any other as it is."""
    return re.sub(r"^((?:https?://[^/]+)?/api/tasks/[^/@?]+@~)/([^/?]+)/([^/?]+)", r"\1%2F\2%2F\3", url)


class GoClient:
    """Flask's test client, over HTTP to a Go server, signed in as
    settings.TEST_USER where USERS has them."""

    def __init__(self, log: Path):
        self.live = LiveServer(log)
        self.cookies: dict[str, str] = {}
        self.signed_in = False
        self._sign_in = threading.RLock()  # threads sharing a client wait for its sign-in
        self._signing = False

    @classmethod
    def on(cls, live: LiveServer) -> "GoClient":
        """A client of live's server, with cookies of its own, signing
        settings.TEST_USER in at its first request as any client does."""
        c = cls.__new__(cls)
        c.live, c.cookies, c.signed_in = live, {}, False
        c._sign_in, c._signing = threading.RLock(), False
        return c

    @classmethod
    def beside(cls, other: "GoClient") -> "GoClient":
        """Another client of other's server, with cookies of its own, for a
        test that signs several people in at once; it signs no one in itself."""
        c = cls.__new__(cls)
        c.live, c.cookies, c.signed_in = other.live, {}, True
        c._sign_in, c._signing = threading.RLock(), False
        return c

    def close(self) -> None:
        self.live.stop()

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    # Cookies, as the test client's (one domain, no expiry but deletion).
    def set_cookie(self, key, value="", **kwargs):
        self.cookies[key] = value

    def delete_cookie(self, key, **kwargs):
        self.cookies.pop(key, None)

    def get_cookie(self, key, **kwargs):
        return _Cookie(key, self.cookies[key]) if key in self.cookies else None

    def _keep_cookies(self, headers: Headers) -> None:
        for raw in headers.getlist("Set-Cookie"):
            jar = SimpleCookie()
            jar.load(raw)
            for key, morsel in jar.items():
                if morsel["max-age"] in ("0", "-1") or not morsel.value and morsel["expires"]:
                    self.cookies.pop(key, None)
                else:
                    self.cookies[key] = morsel.value

    def open(self, path="/", method="GET", follow_redirects=False, **kwargs) -> TestResponse:
        # TEST_USER signed in once, before the first request builds its
        # Cookie header; a test that signs out stays out. Signed in means a
        # session came (a redirect alone is /login's answer without a login).
        with self._sign_in:
            if not self.signed_in and not self._signing and settings.TEST_USER in settings.USERS:
                self._signing = True  # the POST below comes through here too
                try:
                    password = settings.USERS[settings.TEST_USER][0]
                    resp = self.post("/login", data={"username": settings.TEST_USER, "password": password},
                                     headers={"Host": "localhost:5000"})
                finally:
                    self._signing = False
                session = any(SimpleCookie(raw).get("session", _Cookie("", "")).value
                              for raw in resp.headers.getlist("Set-Cookie"))
                assert resp.status_code == 302 and session, (
                    f"{settings.TEST_USER}'s sign-in: {resp.status_code}, "
                    f"Set-Cookie {resp.headers.getlist('Set-Cookie')}, Location {resp.headers.get('Location')}")
                self.signed_in = True
        builder = EnvironBuilder(path=path, method=method, **kwargs)
        try:
            environ = builder.get_environ()
            request = builder.get_request()
        finally:
            builder.close()
        body = environ["wsgi.input"].read()
        # PATH_INFO is WSGI's: the path's bytes as latin-1.
        target = quote(environ["PATH_INFO"].encode("latin-1") or b"/", safe="/%:@!$&'()*+,;=-._~")
        target = task_address(target)
        if environ.get("QUERY_STRING"):
            # As Flask's client takes it: "?q=a b" has its space encoded.
            target += "?" + quote(environ["QUERY_STRING"], safe="/%:@!$&'()*+,;=-._~?")
        headers = [(k, v) for k, v in builder.headers.items()
                   if k.lower() not in ("content-length", "content-type", "host")]
        if environ.get("CONTENT_TYPE"):
            headers.append(("Content-Type", environ["CONTENT_TYPE"]))
        host = builder.headers.get("Host") or "localhost"
        if self.cookies:
            headers.append(("Cookie", "; ".join(f"{k}={v}" for k, v in self.cookies.items())))
        server = self.live.ensure()
        conn = http.client.HTTPConnection(server.host, server.port, timeout=120)
        try:
            conn.putrequest(method, target, skip_host=True, skip_accept_encoding=True)
            conn.putheader("Host", host)
            for k, v in headers:
                conn.putheader(k, v)
            if body or method in ("POST", "PUT", "PATCH"):
                conn.putheader("Content-Length", str(len(body)))
            try:
                conn.endheaders(body or None)
                resp = conn.getresponse()
                data = resp.read()
            except (http.client.HTTPException, OSError) as e:
                # An answer that never came, or was cut off: what the
                # server was doing says why (it died, it was stopped, it
                # logged an error), and is gone with the test otherwise.
                e.add_note(self._servers_state(f"{method} {target}", server))
                raise
            reply = Headers(resp.getheaders())
            status = f"{resp.status} {resp.reason}"
        finally:
            conn.close()
        self._keep_cookies(reply)
        response = TestResponse([data], status, reply, request=request)
        if follow_redirects and response.status_code in (301, 302, 303, 307, 308):
            location = response.headers["Location"]
            keep = {k: v for k, v in kwargs.items() if k in ("headers",)}
            again = "GET" if response.status_code in (301, 302, 303) else method
            return self.open(location, again, follow_redirects=True, **keep)
        return response

    def _servers_state(self, request: str, server: GoServer) -> str:
        """For a request the server didn't answer whole: whether it still
        runs, and the end of its log."""
        code = server.proc.poll()
        runs = "still runs" if code is None else f"has ended with {code}"
        try:
            log = self.live.log.read_text(errors="replace")[-4000:]
        except OSError as e:
            log = f"(its log can't be read: {e})"
        return f"{request} wasn't answered whole: the server (pid {server.proc.pid}) {runs}. Its log ends:\n{log}"

    def get(self, *args, **kw):
        return self.open(*args, method="GET", **kw)

    def post(self, *args, **kw):
        return self.open(*args, method="POST", **kw)

    def put(self, *args, **kw):
        return self.open(*args, method="PUT", **kw)

    def patch(self, *args, **kw):
        return self.open(*args, method="PATCH", **kw)

    def delete(self, *args, **kw):
        return self.open(*args, method="DELETE", **kw)

    def head(self, *args, **kw):
        return self.open(*args, method="HEAD", **kw)
