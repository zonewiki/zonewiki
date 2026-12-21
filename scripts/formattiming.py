"""The timing run of zonewiki format (The switch to format 4 in
docs/spec/deployment.md): a wiki in format 3 of PAGES pages over several
spaces (two users' private ones among them), tasks, a history of COMMITS
commits and UPLOAD_MB MiB of uploads (random bytes, as photos don't
compress), made in WORK/wiki by git and a start of Zonewiki (ZONE_INIT);
then `zonewiki format --unserved` on it, watched every tenth of a second.

It says the stage's time (the run's start to the tombstone, the root
.zone-format written as 4), the switch's (the tombstone to the run's
end), the total, the stage's size at its largest (du, each file's blocks
counted), the most the file system's free space fell by during the run
(which a copy sharing extents with its source doesn't cost), the
archive's size, and on Btrfs, by filefrag (FIEMAP), how many staged
uploads share their extents with the archive's copy. One JSON object on
stdout, progress on stderr. Not a test the suite runs: it takes minutes
and gigabytes. Run it in the tools image, the work folder on a disk
(not /tmp, which ./run.sh keeps in memory):

  mkdir /some/disk/formattiming
  podman run --rm -v "$PWD:/repo:z" -v /some/disk/formattiming:/work:z \
    -v zt-gocache:/root/.cache/go-build -w /repo/go localhost/zonewiki-tools:latest \
    sh -c 'go build -buildvcs=false -o /work/zonewiki . && python3 /repo/scripts/formattiming.py /work'

Afterwards remove WORK (the wiki of about 7 GB and the binary): the script leaves them.

ZONE_TIMING_PAGES, ZONE_TIMING_UPLOAD_MB and ZONE_TIMING_COMMITS measure
other sizes (10000, 2048 and 50 by default)."""

import base64
import hashlib
import json
import os
import random
import re
import signal
import subprocess
import sys
import threading
import time
import http.cookiejar
import urllib.error
import urllib.request
from pathlib import Path

PAGES = int(os.environ.get("ZONE_TIMING_PAGES", "10000"))
UPLOAD_MB = int(os.environ.get("ZONE_TIMING_UPLOAD_MB", "2048"))
COMMITS = int(os.environ.get("ZONE_TIMING_COMMITS", "50"))
TASKS = 300
ADDR = "127.0.0.1:5987"
USERS = ("alice", "bob", "carol", "dave")
# Each space by its old folder ("" the main space), its share of the
# pages, and its upload address prefix.
SPACES = [("", 0.40, "/_assets/"), ("spaces/dev/", 0.20, "/spaces/dev/_assets/"),
          ("spaces/ops/", 0.15, "/spaces/ops/_assets/"), ("spaces/design/", 0.10, "/spaces/design/_assets/"),
          ("spaces/~/alice/", 0.07, "/spaces/~alice/_assets/"), ("spaces/~/alice/diary/", 0.03, "/spaces/~alice/diary/_assets/"),
          ("spaces/~/bob/", 0.05, "/spaces/~bob/_assets/")]
SPACE_FILES = {"dev": "members = alice:owns, bob\n", "ops": "members = carol:owns, dave\n",
               "design": "members = bob:owns, carol\n", "~alice/diary": "title = Diary\n"}
WORDS = ("the quick brown fox jumps over a lazy dog while plans for the next release wait on review "
         "notes meeting budget roadmap kernel network storage backup deploy invoice customer").split()


def say(text):
    print(f"formattiming: {text}", file=sys.stderr, flush=True)


def password_hash(password):
    salt = b"timing-run-salt!"
    key = hashlib.pbkdf2_hmac("sha256", password.encode(), salt, 1000, 32)
    b64 = lambda b: base64.b64encode(b).decode().rstrip("=")
    return f"pbkdf2-sha256:1000:{b64(salt)}:{b64(key)}"


def make_files(wiki, rng):
    """The pages, their uploads and the settings, before the first start."""
    pages = []
    for folder, share, _ in SPACES:
        n = round(PAGES * share) if folder != SPACES[-1][0] else PAGES - len(pages)
        pages += [f"{folder}notes-{i // 50}/page-{i}.md" for i in range(n)]
    uploads, left = [], UPLOAD_MB << 20
    while left > 0:
        folder, _, prefix = rng.choice(SPACES)
        size = min(left, rng.randint(1 << 20, 9 << 20))
        name = f"photo-{len(uploads)}.jpg"
        uploads.append((f"{folder}_assets/{name}", prefix + name, size))
        left -= size
    for rel, _, size in uploads:
        p = wiki / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        with open(p, "wb") as f:
            while size > 0:
                chunk = min(size, 1 << 22)
                f.write(os.urandom(chunk))
                size -= chunk
    for i, rel in enumerate(pages):
        folder = next(f for f, _, _ in sorted(SPACES, key=lambda s: -len(s[0])) if rel.startswith(f))
        same = [p for p in rng.sample(pages, 40) if p.startswith(folder)][:3] or [pages[0]]
        links = " ".join(f"[[{p.removesuffix('.md')}]]" for p in same + [rng.choice(pages[:4000])])
        body = "\n\n".join(" ".join(rng.choice(WORDS) for _ in range(60)) for _ in range(3))
        up = [u for u in uploads if u[0].startswith(folder + "_assets/")]
        img = f"\n\n![photo]({rng.choice(up)[1]})" if up and i % 5 == 0 else ""
        p = wiki / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(f"# Page {i}\n\n{body}\n\nSee {links}.{img}\n")
    zone = wiki / ".zone"
    (zone / "spaces/~alice").mkdir(parents=True)
    for name, text in SPACE_FILES.items():
        (zone / "spaces" / name).write_text(text)
    config = "".join(f"\n[user {u}]\npassword = {password_hash(u + '-pw')}\n" + ("role = admin\n" if u == "alice" else "")
                     for u in USERS)
    (zone / "config").write_text(config)
    (zone / "config").chmod(0o600)
    return pages, uploads


def env(wiki, **more):
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    return {**base, "ZONE_DATA": str(wiki), **more}


def first_start(binary, wiki):
    """The files committed by Zonewiki's name, as its first start does
    (whose git add of gigabytes runs past its minute: so here), then
    Zonewiki started on them (format 3), tasks made through it by three
    users (half in the main space's list team, half their own), then
    stopped."""
    git(wiki, "init", "-q")
    git(wiki, "config", "gc.auto", "0")  # as Zonewiki keeps it: no git gc beside the run
    git(wiki, "config", "maintenance.auto", "false")
    (wiki / ".git/info/exclude").write_text("/.zone/*\n")
    git(wiki, "add", "-A")
    git(wiki, "commit", "-q", "-m", "Initial import", env={**os.environ, **ZONEWIKI})
    server = subprocess.Popen([binary, "--addr", ADDR], env=env(wiki, ZONE_INIT="1"),
                              stdout=subprocess.DEVNULL, stderr=open(wiki.parent / "server.log", "w"))
    try:
        for _ in range(1200):
            if subprocess.run([binary, "health", ADDR], capture_output=True).returncode == 0:
                break
            if server.poll() is not None:
                sys.exit("formattiming: the server stopped; see server.log")
            time.sleep(0.5)
        else:
            sys.exit("formattiming: the server didn't answer in 10 minutes")
        openers = {}
        for user in USERS[:3]:
            openers[user] = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect)
            post(openers[user], "/login", f"username={user}&password={user}-pw".encode(), "application/x-www-form-urlencoded")
        post(openers["alice"], "/tasks/new-list", b"name=team", "application/x-www-form-urlencoded")
        for n in range(TASKS):
            user = USERS[n % 3]
            post(openers[user], "/api/tasks", json.dumps({"title": f"Task {n} of {user}", **({"list": "team"} if n % 2 else {})}).encode(), "application/json")
    finally:
        server.send_signal(signal.SIGTERM)
        server.wait(timeout=300)


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def post(opener, path, data, kind):
    req = urllib.request.Request(f"http://{ADDR}{path}", data=data, method="POST",
                                 headers={"Content-Type": kind, "Host": "localhost:5000", "Origin": "http://localhost:5000"})
    try:
        opener.open(req).close()
    except urllib.error.HTTPError as e:
        if e.code not in (302, 303):
            raise


ZONEWIKI = {"GIT_AUTHOR_NAME": "Zonewiki", "GIT_AUTHOR_EMAIL": "zonewiki@localhost",
            "GIT_COMMITTER_NAME": "Zonewiki", "GIT_COMMITTER_EMAIL": "zonewiki@localhost"}


def git(repo, *args, **kw):
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True, **kw).stdout


def make_history(wiki, pages, rng):
    """COMMITS commits by the users, each changing 200 pages."""
    for c in range(COMMITS):
        user = rng.choice(USERS)
        for rel in rng.sample(pages, 200):
            with open(wiki / rel, "a") as f:
                f.write(f"\nEdit {c} by {user}.\n")
        git(wiki, "add", "-A")
        e = {**os.environ, **ZONEWIKI, "GIT_AUTHOR_NAME": user, "GIT_AUTHOR_EMAIL": f"{user}@example.org"}
        git(wiki, "commit", "-q", "-m", f"Edit {c}", env=e)


def du(path, apparent=False):
    if not path.exists():
        return 0
    flag = ["--apparent-size"] if apparent else []
    r = subprocess.run(["du", "-s", "--block-size=1", *flag, str(path)], capture_output=True, text=True)
    return int(r.stdout.split()[0]) if r.stdout else 0


def free(path):
    st = os.statvfs(path)
    return st.f_bavail * st.f_frsize


class Watch(threading.Thread):
    """The run watched: when the tombstone came, the stage's size at its
    largest (du every second), the least free space."""

    def __init__(self, wiki):
        super().__init__(daemon=True)
        self.wiki, self.done = wiki, threading.Event()
        self.tombstone, self.stage_max, self.free_min = None, 0, free(wiki)
        self.last_du = 0.0

    def run(self):
        fmt = self.wiki / ".zone-format"
        while not self.done.is_set():
            self.free_min = min(self.free_min, free(self.wiki))
            if self.tombstone is None:
                try:
                    if fmt.read_text().strip() == "4":
                        self.tombstone = time.monotonic()
                except OSError:
                    pass
                if time.monotonic() - self.last_du > 1:
                    self.stage_max = max(self.stage_max, du(self.wiki / ".zone/format"))
                    self.last_du = time.monotonic()
            time.sleep(0.1)


def extents(path):
    """The physical extents of path (filefrag -v), and whether any is
    flagged shared."""
    try:
        out = subprocess.run(["filefrag", "-v", str(path)], capture_output=True, text=True).stdout
    except FileNotFoundError:
        return None, False
    phys = re.findall(r"^\s*\d+:\s+\d+\.\.\s*\d+:\s+(\d+)\.\.", out, re.M)
    return phys, "shared" in out


def sharing(wiki, uploads, n=40):
    """Of the first n uploads, how many have, staged, the archive's copy's
    extents (the same physical ones), and how many filefrag flags shared
    in both."""
    staged = {}
    for d, dirs, files in os.walk(wiki):
        if Path(d) == wiki:
            dirs.remove(".zone")
        staged.update((f, Path(d) / f) for f in files if f.startswith("photo-"))
    same = flagged = looked = 0
    for rel, _, _ in uploads[:n]:
        old, new = wiki / ".zone/archive/format-3/tree" / rel, staged.get(Path(rel).name)
        if not old.exists() or new is None:
            continue
        looked += 1
        (a, fa), (b, fb) = extents(old), extents(new)
        if a is None:
            return "not measured (no filefrag)"
        same += bool(a) and a == b
        flagged += fa and fb
    return {"looked_at": looked, "same_extents": same, "flagged_shared": flagged}


def main():
    work = Path(sys.argv[1]).resolve()
    binary = str(work / "zonewiki")
    wiki = work / "wiki"
    wiki.mkdir()
    rng = random.Random(6)
    say(f"making {PAGES} pages and {UPLOAD_MB} MiB of uploads in {wiki}")
    pages, uploads = make_files(wiki, rng)
    say("the first start (git, format 3) and the tasks")
    first_start(binary, wiki)
    say(f"{COMMITS} commits")
    make_history(wiki, pages, rng)
    fmt = (wiki / ".zone-format").read_text().strip()
    if fmt != "3":
        sys.exit(f"formattiming: the wiki is in format {fmt}, not 3")
    before = {"worktree_bytes": du(wiki) - du(wiki / ".git") - du(wiki / ".zone"), "git_bytes": du(wiki / ".git"),
              "zone_bytes": du(wiki / ".zone"), "free_bytes": free(wiki)}
    subprocess.run(["sync"])
    say("zonewiki format --unserved")
    watch = Watch(wiki)
    watch.start()
    t0 = time.monotonic()
    run = subprocess.Popen([binary, "format", "--unserved", "--json"], env=env(wiki), stdout=subprocess.PIPE,
                           stderr=subprocess.PIPE, text=True)
    lines = []
    reader = threading.Thread(target=lambda: lines.extend(f"{time.monotonic() - t0:7.1f} {line}" for line in run.stderr))
    reader.start()
    out = run.stdout.read()
    reader.join()
    code = run.wait()
    t1 = time.monotonic()
    watch.done.set()
    watch.join()
    (work / "format.err").write_text("".join(lines))
    if code != 0:
        sys.exit(f"formattiming: format exited {code}: {''.join(lines[-20:])}")
    summary = json.loads(out)
    subprocess.run(["sync"])
    archive = wiki / ".zone/archive/format-3"
    result = {
        "pages": PAGES, "upload_mb": UPLOAD_MB, "uploads": len(uploads), "commits": int(git(archive / "git", "rev-list", "--count", "HEAD")), "tasks": TASKS,
        "filesystem": subprocess.run(["stat", "-f", "-c", "%T", str(wiki)], capture_output=True, text=True).stdout.strip(),
        "before": before,
        "progress": [line.strip() for line in lines],
        "stage_seconds": round(watch.tombstone - t0, 1) if watch.tombstone else None,
        "switch_seconds": round(t1 - watch.tombstone, 2) if watch.tombstone else None,
        "total_seconds": round(t1 - t0, 1), "command_seconds": round(summary.get("seconds", 0), 1),
        "stage_bytes_max": watch.stage_max, "free_fell_bytes": before["free_bytes"] - watch.free_min,
        "free_fell_after_bytes": before["free_bytes"] - free(wiki),
        "archive_bytes": du(archive), "archive_git_bytes": du(archive / "git"), "archive_tree_bytes": du(archive / "tree"),
        "new_bytes": du(wiki) - du(wiki / ".zone"),
        "bytes_staged": summary.get("bytes_staged"), "spaces": len(summary.get("spaces") or []),
        "summary_pages": summary.get("pages"), "links_rewritten": summary.get("links_rewritten"),
        "extents": sharing(wiki, uploads),
    }
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main()
