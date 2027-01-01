"""How Zonewiki's tasks hold at a team's size (docs/spec/testing.md, The bench):
a generated wiki of 100 users, 40 shared lists, 5,000 open tasks and 25,000
closed ones, in git, and what a page view, a list, a write and a search cost
on it, how the repository grows, and what a write waits beside a join of
its packs once it has a history; its pages for some (ten groups' folders
beside 2,000 shared pages, thirty people searching); and a page's history
after a team's years (the last test: 100,000 commits). Not part of the suites (its name is no test module's): run it with

    ./run.sh test tests/bench_tasks.py -n 0 -s

or, with the run against a race-built server after it, ./run.sh bench (CI's
job). It prints a table and fails where a budget is passed (BUDGETS;
ZONE_BENCH_SIZE=small|team, team by default). The numbers are of the server
alone, over HTTP on loopback: no browser draws anything.

A budget guards a design, not a millisecond: a time is about twice what the
tools image measures on a developer's machine (2026-11-16), so a busy
machine passes and a read that waits for a commit again, or a write that
reads the wiki again, does not. ZONE_BENCH_SLACK multiplies the time budgets
(CI: 3; its runners are slower); sizes and counts are the same anywhere.
"""

import json
from pathlib import Path
import os
import random
import statistics
import subprocess
import time
import uuid

import pytest

from tests import layout, settings
from tests.conftest import HOST, make_space_repo, space_folders, write_page

SIZES = {"small": (10, 5, 300, 1000), "team": (100, 40, 5000, 25000)}
USERS, LISTS, OPEN, CLOSED = SIZES[os.environ.get("ZONE_BENCH_SIZE", "team")]

# Median milliseconds (or bytes, files) a measure may take at the team's size.
SLACK = float(os.environ.get("ZONE_BENCH_SLACK", "1"))

BUDGETS = {
    "a page without tasks (ms)": 50,            # measured 19
    "My tasks (ms)": 50,                        # 24
    "My tasks (KB)": 400,
    "one list (ms)": 50,                        # 21
    "All tasks (ms)": 50,                       # 17: the page without its tasks
    "All tasks (KB)": 100,
    "All tasks' tasks, gzipped (ms)": 100,      # 41
    "All tasks' tasks, gzipped (KB)": 700,
    "the due count (ms)": 40,                   # 15
    "a task changed (ms)": 60,                  # 29
    "a task completed (ms)": 70,                # 32
    "My tasks reordered (ms)": 50,              # 16
    "ten tasks tagged at once (ms)": 250,       # 41; ~200 on CI: ZONE_SYNC syncs each file and object
    "a search after a write (ms)": 250,         # 118
    "the repository per 100 writes (MB)": 7,    # 3.4
    "the same, packed (MB)": 1.2,               # 0.6
    "the same, joined (MB)": 0.15,
    "the server's memory (MB)": 210,
    "joining the packs (ms)": 3500,             # 1,727
    # Beside writes (test_reads_beside_writes): the 95th percentile, and the
    # slowest. A read never waits for a write's commit, nor for the packing
    # a commit now and then waits for (which is the slowest write).
    "beside writes: a page without tasks, p95 (ms)": 90,     # 42
    "beside writes: the due count, p95 (ms)": 90,            # 43
    "beside writes: My tasks, p95 (ms)": 90,                 # 38
    "beside writes: a task changed, p95 (ms)": 100,          # 49
    "beside writes: a page without tasks, slowest (ms)": 250,
    "beside writes: the due count, slowest (ms)": 250,
    "beside writes: My tasks, slowest (ms)": 250,
    "beside writes: a task changed, slowest (ms)": 2500,
    # Beside a join of the packs (test_a_write_beside_a_join): a write never
    # waits for it, however long the history makes it.
    "beside a join: a task changed, slowest (ms)": 250,
}

# How many commits the history has that a join is measured on (AGED).
AGED = {"small": 2000, "team": 20000}[os.environ.get("ZONE_BENCH_SIZE", "team")]

WORDS = ("review the draft of the offer for the customer and send it back with notes call about invoice "
         "plan sprint fix login bug write tests deploy release update docs order parts check budget").split()


def text(rng, n):
    return " ".join(rng.choice(WORDS) for _ in range(n)).capitalize()


def task(rng, users, lists, closed=False, private=False):
    # In one of the eleven months that ended last: the closed tasks of a month
    # that hasn't ended are in a file every write rewrites, so with any of those
    # the sizes and times would change with the month the bench runs in. What
    # does change is how many of them a task page counts: this year's.
    now = time.localtime()
    months = now.tm_year * 12 + now.tm_mon - 1 - rng.randint(1, 11)
    day = f"{months // 12}-{months % 12 + 1:02d}-{rng.randint(1, 28):02d}"
    t = {
        "id": str(uuid.UUID(int=rng.getrandbits(128), version=4)), "title": text(rng, rng.randint(3, 8)),
        "description": text(rng, rng.randint(10, 60)) + "\n\n- [ ] " + text(rng, 4) if rng.random() < 0.4 else "",
        "tags": rng.sample(["work", "urgent", "q4", "ops", "idea"], rng.randint(0, 2)),
    }
    if not private:
        t["list"] = rng.choice(lists)
        if rng.random() < 0.7:
            t["assignee"] = rng.choice(users)
    t.update({
        "start_date": day if rng.random() < 0.3 else None, "due_date": day if rng.random() < 0.3 else None,
        "created_at": day + "T09:00:00", "closed_at": day + "T17:00:00" if closed else None,
        "wont_do": False, "keep": False, "last_done": None,
        "sort_order": float(rng.randint(0, 9999)) if rng.random() < 0.5 and not closed else None,
        "recurrence": None, "spawned_from": None,
        "history": [{"at": day + "T09:00", "event": "created", "by": rng.choice(users)}],
        "comments": [{"id": f"{rng.getrandbits(32):08x}", "at": day + "T10:00", "by": rng.choice(users), "text": text(rng, 12)}
                     for _ in range(rng.choice([0, 0, 0, 1, 3]))],
    })
    return t


def commit_wiki(root, message):
    """What was written to the wiki, committed: main/'s in main's repository,
    and each other space's folder that has none made its own."""
    for folder in space_folders(root):
        if not (root / folder / ".git").exists():
            make_space_repo(root, folder)
    git = lambda *args: subprocess.run(["git", "-C", str(root / layout.MAIN), *args], check=True, capture_output=True,
                                       env=settings.GIT_ENV)
    git("add", "-A")
    git("-c", "user.name=bench", "-c", "user.email=bench@example.org", "commit", "-q", "-m", message)


@pytest.fixture()
def team(git_wiki_dir, monkeypatch):
    """The generated wiki, committed, and its users."""
    rng = random.Random(7)
    users = [f"user{i:03d}" for i in range(USERS)]
    lists = [f"list{i:02d}" for i in range(LISTS)]
    monkeypatch.setattr(settings, "USERS", {u: ("pw", "") for u in users})
    root = git_wiki_dir
    dump = lambda path, data: (path.parent.mkdir(parents=True, exist_ok=True),
                               path.write_text(json.dumps(data, indent=2, ensure_ascii=False) + "\n", encoding="utf-8"))
    dump(root / layout.tasks_file(), [task(rng, users, lists) for _ in range(OPEN)])
    dump(root / layout.closed_file(), [task(rng, users, lists, closed=True) for _ in range(CLOSED)])
    (root / layout.lists_file()).write_text(json.dumps(
        {"lists": [{"name": n} for n in lists], "pinned": lists[:3]}), encoding="utf-8")
    for u in users:      # everyone's Inbox
        dump(root / layout.tasks_file(layout.own(u)), [task(rng, users, lists, private=True) for _ in range(10)])
    write_page(root, layout.page(layout.MAIN, "plain"), "# Plain\n\nNo task list here.\n")
    commit_wiki(root, "The bench's wiki")
    return root, users, lists


def timed(fn, n=7):
    """The median of n runs, in ms, after one to warm up; and the last answer."""
    fn()
    times, out = [], None
    for _ in range(n):
        start = time.perf_counter()
        out = fn()
        times.append((time.perf_counter() - start) * 1000)
    return statistics.median(times), out


def repo_mb(repos):
    """The size of the spaces' repositories together."""
    out = subprocess.run(["du", "-sk", *(str(repo / ".git") for repo in repos)], check=True, capture_output=True, text=True).stdout
    return sum(int(line.split()[0]) for line in out.splitlines()) / 1024


def repack(repos, *args):
    for repo in repos:
        subprocess.run(["git", "-C", str(repo), "repack", *args], check=True, capture_output=True)


def report(got):
    """Prints the measures and fails where one is over its budget."""
    over = []
    for name, value in got.items():
        budget = BUDGETS.get(name)
        if budget is not None and name.endswith("(ms)"):
            budget *= SLACK
        flag = ""
        if budget is not None and value > budget and (USERS, OPEN) == SIZES["team"][:1] + SIZES["team"][2:3]:
            flag = f"   over the budget of {budget}"
            over.append(name)
        print(f"  {name:48s} {value:10.1f}{flag}")
    print()
    # Under the race detector (ZONE_TEST_RACE) the server is several times
    # slower: the run is for what it reports, not for the budgets.
    assert not over or os.environ.get("ZONE_TEST_RACE"), f"over budget: {over}"


READERS, WRITERS, SECONDS, PAUSE = 6, 4, 15, 0.25


def test_reads_beside_writes(team, client):
    """What a reader waits while others write: READERS people who open pages,
    My tasks and whose pages ask for the counts without a pause, and WRITERS
    who each change a task every PAUSE seconds (a hundred people's writes of
    a day in a few minutes), for SECONDS. One client at a time
    (the test above) doesn't see a reader held up by a write's commit."""
    import threading
    from tests.goserver import GoClient
    root, users, lists = team

    def signed_in(user):
        c = GoClient.beside(client)
        assert c.post("/login", data={"username": user, "password": "pw"}, headers=HOST).status_code == 302
        return c

    clients = [signed_in(u) for u in users[:READERS + WRITERS]]
    for c in clients:                                     # warm: the files parsed, the counts kept
        assert c.get("/tasks?list=mine", headers=HOST).status_code == 200
    times, failed, stop = {}, [], time.monotonic() + SECONDS
    lock = threading.Lock()

    def timed_get(c, name, call):
        start = time.perf_counter()
        resp = call()
        ms = (time.perf_counter() - start) * 1000
        with lock:
            times.setdefault(name, []).append(ms)
            if resp.status_code >= 400:
                failed.append((name, resp.status_code))

    def reader(c, n):
        urls = [("a page without tasks", "/page/main/plain"), ("the due count", "/api/tasks/due-count?places=1"),
                ("My tasks", "/api/tasks?list=mine")]
        i = n
        while time.monotonic() < stop:
            name, url = urls[i % len(urls)]
            timed_get(c, name, lambda: c.get(url, headers=HOST))
            i += 1

    def writer(c, n):
        mine = [t for t in c.get("/api/tasks?list=mine", headers=HOST).get_json() if not t.get("private")]
        i = 0
        while time.monotonic() < stop:
            t = mine[i % len(mine)]
            timed_get(c, "a task changed", lambda: c.put(f"/api/tasks/{t['id']}", json={"title": f"Changed {n} {i}"}, headers=HOST))
            i += 1
            time.sleep(PAUSE)

    threads = [threading.Thread(target=reader, args=(c, n)) for n, c in enumerate(clients[:READERS])]
    threads += [threading.Thread(target=writer, args=(c, n)) for n, c in enumerate(clients[READERS:])]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    assert not failed, failed[:5]
    p95 = lambda values: sorted(values)[int(len(values) * 0.95)]
    got = {f"beside writes: {name}, p95 (ms)": p95(values) for name, values in times.items()}
    for name, values in times.items():
        got[f"beside writes: {name}, slowest (ms)"] = max(values)
    print(f"\n\nReads beside writes: {READERS} readers, {WRITERS} writers, {SECONDS} s; "
          + ", ".join(f"{len(v)} × {name}" for name, v in times.items()) + "\n")
    report(got)


def age(repo, users, lists, commits):
    """Gives a space's repository a history of `commits` changes to 40 files
    of tasks (which its last commit removes: the space is as it was), in one
    pack, and 55 small packs after it: more than Zonewiki leaves beside each
    other (packsMost in package gitrepo), so its next pack is followed by a
    join, which reads all of that history."""
    rng = random.Random(11)
    git = lambda *args, **kw: subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, **kw)
    ref = git("symbolic-ref", "HEAD", text=True).stdout.strip().encode()
    files = [[task(rng, users, lists) for _ in range(30)] for _ in range(40)]
    when = 1_780_000_000

    def commit(out, first, change):
        nonlocal when
        when += 1
        out.write(b"commit %s\ncommitter bench <bench@example.org> %d +0000\ndata 6\nChange\n" % (ref, when))
        if first:
            out.write(b"from %s^0\n" % ref)
        out.write(change + b"\n")

    def blob(path, text):
        data = text.encode()
        return b"M 644 inline %s\ndata %d\n%s" % (path.encode(), len(data), data)

    imp = subprocess.Popen(["git", "-C", str(repo), "fast-import", "--quiet"], stdin=subprocess.PIPE)
    for c in range(commits):
        i = rng.randrange(len(files))
        rng.choice(files[i])["title"] = text(rng, 6)
        commit(imp.stdin, c == 0, blob(f"_bench/list{i:02d}.json", json.dumps(files[i], indent=2) + "\n"))
    commit(imp.stdin, False, b"D _bench")
    imp.stdin.close()
    assert imp.wait() == 0
    git("repack", "-a", "-d", "-q")
    for n in range(55):
        change = blob("_bench/tick", f"{n}\n") if n < 54 else b"D _bench"
        imp = subprocess.Popen(["git", "-C", str(repo), "-c", "fastimport.unpackLimit=0", "fast-import", "--quiet"],
                               stdin=subprocess.PIPE)
        commit(imp.stdin, True, change)
        imp.stdin.close()
        assert imp.wait() == 0
    assert git("status", "--porcelain", text=True).stdout == "", "the space's files are as they were"


def test_a_write_beside_a_join(team, client):
    """What a write waits while Zonewiki joins the packs of a repository with a
    history (AGED commits; Packing the repository in
    docs/spec/deployment.md): the join reads all of it, for seconds here and
    for minutes after a team's year, and until 2026-11-16 every save of the
    wiki waited for it. One user changes a task again and again; the fiftieth
    commit starts Zonewiki's pack, the join follows, and each write beside it is
    timed."""
    root, users, lists = team
    main = root / layout.MAIN            # the shared tasks' repository
    age(main, users, lists, AGED)
    packs = lambda: set((main / ".git/objects/pack").glob("*.pack"))
    aged = packs()
    before = len(aged)
    assert client.post("/login", data={"username": users[0], "password": "pw"}, headers=HOST).status_code == 302
    shared = [t for t in client.get("/api/tasks?list=mine", headers=HOST).get_json() if not t.get("private")]
    beside, began, ended, writes = [], None, None, 0
    stop = time.monotonic() + 600
    while time.monotonic() < stop:
        writes += 1
        start = time.perf_counter()
        resp = client.put(f"/api/tasks/{shared[writes % len(shared)]['id']}", json={"title": f"Changed {writes}"}, headers=HOST)
        ms = (time.perf_counter() - start) * 1000
        assert resp.status_code == 200
        n = len(packs())
        if began is None and n > before:
            began = time.monotonic()         # Zonewiki's pack is there: the join is next
        elif began is not None:
            beside.append(ms)
            if n < before:                   # the packs it stands for are gone
                ended = time.monotonic()
                break
    assert ended is not None, f"no join after {writes} writes ({len(packs())} packs, {before} before)"
    # They go one after the other: an fsck that lists one and doesn't find it a moment later fails.
    while aged & packs() and time.monotonic() < stop:
        time.sleep(0.05)
    assert not aged & packs(), "the join left packs it stands for"
    fsck = subprocess.run(["git", "-C", str(main), "fsck", "--full", "--strict"], capture_output=True, text=True)
    assert fsck.returncode == 0, fsck.stderr
    print(f"\n\nA write beside a join: a history of {AGED} commits, joined in {ended - began:.1f} s, "
          f"{len(beside)} writes meanwhile (median {statistics.median(beside):.0f} ms)\n")
    report({"beside a join: a task changed, slowest (ms)": max(beside)})
    assert len(beside) >= 10, f"only {len(beside)} writes went through beside the join: they waited for it, or it was too short to say"


def test_the_tasks_at_a_teams_size(team, client):
    root, users, lists = team
    me = users[0]
    assert client.post("/login", data={"username": me, "password": "pw"}, headers=HOST).status_code == 302
    get = lambda url: (lambda: client.get(url, headers=HOST))
    got = {}

    ms, resp = timed(get("/page/main/plain"))
    assert resp.status_code == 200
    got["a page without tasks (ms)"] = ms
    ms, resp = timed(get("/tasks?list=mine"))
    got["My tasks (ms)"], got["My tasks (KB)"] = ms, len(resp.get_data()) / 1024
    ms, resp = timed(get(f"/tasks?list={lists[0]}"))
    got["one list (ms)"], got["one list (KB)"] = ms, len(resp.get_data()) / 1024
    ms, resp = timed(get("/tasks"), n=3)
    got["All tasks (ms)"], got["All tasks (KB)"] = ms, len(resp.get_data()) / 1024
    got["the due count (ms)"], _ = timed(get("/api/tasks/due-count?places=1"))
    # What a list of every task asks for when it starts: its tasks, gzipped.
    ms, resp = timed(lambda: client.get("/api/tasks", headers={**HOST, "Accept-Encoding": "gzip"}), n=3)
    assert resp.headers.get("Content-Encoding") == "gzip"
    got["All tasks' tasks, gzipped (ms)"], got["All tasks' tasks, gzipped (KB)"] = ms, len(resp.get_data()) / 1024

    mine = client.get("/api/tasks?list=mine", headers=HOST).get_json()
    shared = [t for t in mine if not t.get("private")]
    assert len(shared) > 10, "the bench's user has tasks assigned"
    # The wiki as joined (Repo.Join) is what the growth is measured from: the
    # repositories the writes below reach, main's and the user's own space's.
    repos = [root / layout.MAIN, root / layout.own(me)]
    join = ["-a", "-d", "-l", "-q", "-f", "--window=50"]
    repack(repos, *join)
    before = repo_mb(repos)
    writes = 0

    ids = iter([t["id"] for t in shared])
    def change():
        nonlocal writes
        writes += 1
        return client.put(f"/api/tasks/{shared[0]['id']}", json={"title": f"Changed {writes}"}, headers=HOST)
    got["a task changed (ms)"], resp = timed(change, n=15)
    assert resp.status_code == 200

    def complete():
        nonlocal writes
        writes += 1
        return client.put(f"/api/tasks/{next(ids)}", json={"completed": True}, headers=HOST)
    next(ids)                                   # not the one being changed
    got["a task completed (ms)"], resp = timed(complete, n=7)
    assert resp.status_code == 200

    order = [t["id"] for t in mine[:40]]
    def reorder():
        nonlocal writes
        writes += 1
        moved = order[writes % len(order)]
        return client.post("/api/tasks/reorder", json={"mine": True, "moves": [{"id": moved, "after": None, "before": None}]}, headers=HOST)
    got["My tasks reordered (ms)"], resp = timed(reorder, n=7)
    assert resp.status_code == 204

    def search():
        change()
        return client.get("/search?q=invoice+budget", headers=HOST)
    got["a search after a write (ms)"], resp = timed(search, n=3)
    assert resp.status_code == 200
    got["the repository per 100 writes (MB)"] = (repo_mb(repos) - before) / writes * 100
    # Packed, as Zonewiki packs every 50 commits (Repo.Pack): the versions of a file as differences.
    repack(repos, "-d", "-l", "-q")
    got["the same, packed (MB)"] = (repo_mb(repos) - before) / writes * 100
    # Joined, as Zonewiki joins its packs after a few of them: the differences computed anew.
    start = time.perf_counter()
    repack(repos, *join)
    got["joining the packs (ms)"] = (time.perf_counter() - start) * 1000
    got["the same, joined (MB)"] = (repo_mb(repos) - before) / writes * 100

    # A batch: ten open tasks tagged at once, which reads no closed file
    # (after the repository's growth is measured: that is of single writes).
    ten = [t["id"] for t in shared[20:30]]
    assert len(ten) == 10, "the bench's user has thirty shared tasks"
    batches = 0
    def tag():
        nonlocal batches
        batches += 1
        return client.post("/api/tasks/batch-tag", json={"ids": ten, "add": [f"batch{batches}"]}, headers=HOST)
    got["ten tasks tagged at once (ms)"], resp = timed(tag, n=7)
    assert resp.status_code == 200 and len(resp.get_json()) == 10

    # What the Zonewiki process holds after all of that (its resident memory):
    # the tasks it keeps parsed and the search index's, not every closed
    # task of the wiki's years.
    status = Path(f"/proc/{client.live.ensure().proc.pid}/status").read_text()
    got["the server's memory (MB)"] = int(status.split("VmRSS:")[1].split()[0]) / 1024

    print(f"\n\nTasks at a team's size: {USERS} users, {LISTS} lists, {OPEN} open and {CLOSED} closed tasks; "
          f"{sum(p.stat().st_size for p in (root / layout.tasks()).rglob('tasks.json')) / 1e6:.1f} MB open, "
          f"{sum(p.stat().st_size for p in (root / layout.tasks()).rglob('closed*.json')) / 1e6:.1f} MB closed, "
          f"in {len(list((root / layout.tasks()).rglob('*.json')))} files\n")
    report(got)


# ── Pages and groups ─────────────────────────────────────────────────────────

# Groups, shared pages, and pages in each group's folder.
GROUPS, SHARED_PAGES, GROUP_PAGES = {"small": (3, 200, 20), "team": (10, 2000, 200)}[os.environ.get("ZONE_BENCH_SIZE", "team")]
# People who search, in turn and at once: none has an index of their own, each searches the one layer
# of each place they see (IndexCache in go/internal/search/searchindex.go).
SEARCHERS = 30


@pytest.fixture()
def paged(team, monkeypatch):
    """The team's wiki with pages: SHARED_PAGES for everyone, GROUP_PAGES in
    the folder of each of GROUPS groups (300 words each, of a vocabulary of
    5,000), every user in one group and every fifth in a second, one group
    made of three others, and a guide."""
    root, users, lists = team
    rng = random.Random(13)
    groups = [f"team{i}" for i in range(GROUPS)]
    in_groups = {u: sorted({groups[i % GROUPS]} | ({groups[(i + 3) % GROUPS]} if i % 5 == 0 else set()))
                 for i, u in enumerate(users)}
    monkeypatch.setattr(settings, "USER_SETTINGS", {u: {"groups": ", ".join(g)} for u, g in in_groups.items()})
    monkeypatch.setattr(settings, "GROUPS", {"division": ", ".join(groups[:3])})
    vocabulary = WORDS + ["".join(rng.choice("abcdefghijklmnoprstuvw") for _ in range(rng.randint(4, 9))) for _ in range(5000)]
    page = lambda title, extra="": f"# {title}\n\n" + "\n\n".join(
        " ".join(rng.choice(vocabulary) for _ in range(60)).capitalize() + "." for _ in range(5)) + f"\n\n{extra}\n"
    for i in range(SHARED_PAGES):
        write_page(root, layout.page(layout.MAIN, f"area{i % 20:02d}/page{i:04d}"), page(f"Page {i}", "[[plain]]"))
    for g in groups:
        (root / layout.space(g)).mkdir()
        for i in range(GROUP_PAGES):
            (root / layout.space(g, f"note{i:03d}.md")).write_text(page(f"{g} note {i}", f"Only for {g}: word{g}."), encoding="utf-8")
    write_page(root, layout.page(layout.MAIN, "AGENTS"), "# Guide\n")
    commit_wiki(root, "The bench's pages")
    return root, users, groups, in_groups


BUDGETS.update({
    "a group's page (ms)": 50,                                  # measured 22
    "the page list (ms)": 50,                                   # 24
    "the page list (KB)": 500,
    "a search, the same person again (ms)": 150,                # 38 (71 when each task's list was looked at)
    # Nothing is kept per searcher: who sees a place searches its one layer
    # (IndexCache in go/internal/search/searchindex.go), so thirty in turn take what one does
    # again, and at once they wait for no index to be made. (With an index
    # per viewer, eight of them kept: 118 ms in turn, 559 at once.)
    f"a search, {SEARCHERS} people in turn (ms)": 150,          # 41
    f"{SEARCHERS} people searching at once, p95 (ms)": 250,     # 42
    "a page beside them, p95 (ms)": 80,                         # 37
    "a page beside them, slowest (ms)": 250,                    # 39
    "the server's memory with pages (MB)": 500,                 # 306
})


def test_pages_and_groups_at_a_teams_size(paged, client):
    """Pages for some at a team's size: what a member's page, the page list
    and a search cost with GROUPS group folders beside the shared pages, and
    what a search costs when more people search than the server keeps
    indexes for (SEARCHERS, in turn and at once): each of them has an index
    of their own, the shared pages' plus their groups' and their private
    ones (Who searches what in docs/spec/search.md)."""
    import threading
    from tests.goserver import GoClient
    root, users, groups, in_groups = paged

    def signed_in(user):
        c = GoClient.beside(client)
        assert c.post("/login", data={"username": user, "password": "pw"}, headers=HOST).status_code == 302
        return c

    people = [signed_in(u) for u in users[:min(SEARCHERS, len(users))]]
    me, mine = people[1], in_groups[users[1]][0]
    other = next(g for g in groups if g not in in_groups[users[1]] and g not in groups[:3])
    got = {}
    search = lambda c, q: c.get(f"/api/search?q={q}", headers=HOST)

    start = time.perf_counter()
    assert search(me, "invoice+budget").status_code == 200
    got["the first search: the index made (ms)"] = (time.perf_counter() - start) * 1000
    # A group's word is found by who is in the group, and by nobody else.
    assert any(r.get("slug", "").startswith(f"{layout.space(mine)}/") for r in search(me, f"word{mine}").get_json())
    assert not [r for r in search(me, f"word{other}").get_json() if r.get("slug", "").startswith(f"{layout.space(other)}/")]
    assert me.get(f"/page/{layout.space(other, 'note000')}", headers=HOST).status_code == 404

    get = lambda url: (lambda: me.get(url, headers=HOST))
    ms, resp = timed(get(f"/page/{layout.space(mine, 'note000')}"))
    assert resp.status_code == 200
    got["a group's page (ms)"] = ms
    ms, resp = timed(get("/api/pages-list"))
    assert resp.status_code == 200
    got["the page list (ms)"], got["the page list (KB)"] = ms, len(resp.get_data()) / 1024
    got["a search, the same person again (ms)"], _ = timed(lambda: search(me, "invoice+budget"), n=15)

    # In turn: each search is by another person than the one before, so past
    # the indexes the server keeps every one is put together again.
    for c in people:
        search(c, "invoice+budget")
    times = []
    for _ in range(3):
        for c in people:
            start = time.perf_counter()
            assert search(c, "invoice+budget").status_code == 200
            times.append((time.perf_counter() - start) * 1000)
    got[f"a search, {len(people)} people in turn (ms)"] = statistics.median(times)
    got[f"a search, {len(people)} people in turn, slowest (ms)"] = max(times)

    # At once: everyone searches twice a second (as someone who types), for
    # ten seconds, while one of them opens pages.
    times, views, failed, stop = [], [], [], time.monotonic() + 10
    lock = threading.Lock()

    def searcher(c, n):
        time.sleep(n * 0.5 / len(people))
        i = n
        while time.monotonic() < stop:
            start = time.perf_counter()
            resp = search(c, ["invoice+budget", "release+notes", "sprint+plan"][i % 3])
            with lock:
                times.append((time.perf_counter() - start) * 1000)
                if resp.status_code != 200:
                    failed.append(resp.status_code)
            i += 1
            time.sleep(0.5)

    def viewer():
        i = 0
        while time.monotonic() < stop:
            start = time.perf_counter()
            resp = me.get(f"/page/main/area{i % 20:02d}/page{i % 20:04d}", headers=HOST)
            with lock:
                views.append((time.perf_counter() - start) * 1000)
                if resp.status_code != 200:
                    failed.append(resp.status_code)
            i += 1
            time.sleep(0.1)

    threads = [threading.Thread(target=searcher, args=(c, n)) for n, c in enumerate(people)] + [threading.Thread(target=viewer)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    assert not failed, failed[:5]
    p95 = lambda values: sorted(values)[int(len(values) * 0.95)]
    got[f"{len(people)} people searching at once, p95 (ms)"] = p95(times)
    got[f"{len(people)} people searching at once, slowest (ms)"] = max(times)
    got["a page beside them, p95 (ms)"] = p95(views)
    got["a page beside them, slowest (ms)"] = max(views)
    status = Path(f"/proc/{client.live.ensure().proc.pid}/status").read_text()
    got["the server's memory with pages (MB)"] = int(status.split("VmRSS:")[1].split()[0]) / 1024

    print(f"\n\nPages and groups at a team's size: {len(users)} users, {GROUPS} groups, {SHARED_PAGES} shared pages and "
          f"{GROUP_PAGES} in each group's folder; {len(people)} people search ({len(times)} searches at once in 10 s, "
          f"{len(views)} page views beside them)\n")
    report(got)


# ── A large group ────────────────────────────────────────────────────────────

# The pages in the one group's folder, beside SHARED_PAGES shared ones.
LARGE_GROUP = {"small": 200, "team": 2000}[os.environ.get("ZONE_BENCH_SIZE", "team")]

BUDGETS.update({
    # A group's index is kept, in files of its own (A group's index files in
    # docs/spec/search.md): an edit in its folder costs the next member's
    # search that page, and a start reads none of its pages. (Made anew for
    # each change and each start, as before: 452 ms after an edit, 1,020 a
    # member's first search after a start, 413 an outsider's.)
    "a large group: a member's search after an edit there (ms)": 150,                    # measured 45
    "a large group: an outsider's first search after a start (ms)": 500,                 # 228
    "a large group: then a member's first (ms)": 150,                                    # 46
    "a large group: a member's first after a start, nobody before (ms)": 600,            # 221
})


def test_a_large_group(team, monkeypatch, client):
    """A group with LARGE_GROUP pages beside SHARED_PAGES shared ones: what
    a member's search costs after an edit in the group's folder, and what the
    first searches cost after a start, a member's and that of someone who is
    not in the group."""
    from tests.goserver import GoClient
    root, users, lists = team
    rng = random.Random(13)
    monkeypatch.setattr(settings, "USER_SETTINGS", {u: {"groups": "big"} for u in users[1:]})
    vocabulary = WORDS + ["".join(rng.choice("abcdefghijklmnoprstuvw") for _ in range(rng.randint(4, 9))) for _ in range(5000)]
    page = lambda title, extra="": f"# {title}\n\n" + "\n\n".join(
        "## Part\n\n" + " ".join(rng.choice(vocabulary) for _ in range(60)).capitalize() + "." for _ in range(5)) + f"\n\n{extra}\n"
    for i in range(SHARED_PAGES):
        write_page(root, layout.page(layout.MAIN, f"area{i % 20:02d}/page{i:04d}"), page(f"Page {i}"))
    for i in range(LARGE_GROUP):
        path = root / layout.space("big", f"f{i % 50:02d}", f"note{i:05d}.md")
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(page(f"big note {i}", "Only for big: wordbig."), encoding="utf-8")
    commit_wiki(root, "The bench's pages")

    def signed_in(user):
        c = GoClient.beside(client)
        assert c.post("/login", data={"username": user, "password": "pw"}, headers=HOST).status_code == 302
        return c

    def ms(c, q="invoice+budget"):
        start = time.perf_counter()
        resp = c.get(f"/api/search?q={q}", headers=HOST)
        assert resp.status_code == 200, resp.status_code
        return (time.perf_counter() - start) * 1000, resp

    def edited(n):
        """A page of the group written anew, its mtime another than before."""
        time.sleep(1.1)
        (root / layout.space("big", "f00", f"note{n * 50:05d}.md")).write_text(page("Edited", f"zzedited{n}"), encoding="utf-8")

    got = {}
    out, member = signed_in(users[0]), signed_in(users[1])
    got["a large group: the first search, the indexes made (ms)"] = ms(out)[0] + ms(member)[0]
    times = []
    for n in range(3):
        edited(n)
        took, resp = ms(member, f"zzedited{n}")
        times.append(took)
        assert any(r.get("slug", "").startswith(f"{layout.space('big')}/") for r in resp.get_json()), "the edit isn't found"
        assert not ms(out, f"zzedited{n}")[1].get_json(), "found by who is not in the group"
    got["a large group: a member's search after an edit there (ms)"] = statistics.median(times)

    client.live.stop()
    out, member = signed_in(users[0]), signed_in(users[1])
    got["a large group: an outsider's first search after a start (ms)"] = ms(out)[0]
    got["a large group: then a member's first (ms)"] = ms(member)[0]
    client.live.stop()
    member = signed_in(users[1])
    took, resp = ms(member, "wordbig")
    got["a large group: a member's first after a start, nobody before (ms)"] = took
    assert any(r.get("slug", "").startswith(f"{layout.space('big')}/") for r in resp.get_json())
    idx = list((root / ".zone/index/spaces").rglob("*.idx"))
    assert idx, "no index file under .zone/index/spaces: has the folder moved?"
    got["a large group: its index files (MB)"] = sum(f.stat().st_size for f in idx) / 1e6

    print(f"\n\nA large group: {LARGE_GROUP} pages in a group's folder beside {SHARED_PAGES} shared ones\n")
    report(got)


# How many commits a team's years leave (test_a_long_history): about a
# hundred a working day for four years.
HISTORY = {"small": 10000, "team": 100000}[os.environ.get("ZONE_BENCH_SIZE", "team")]

BUDGETS.update({
    # A log of one path asks the commit-graph's filters (WriteGraph in
    # package gitrepo); without them, or with --follow, it reads every
    # commit: 1 to 2 s at 200,000 (GitLog in go/internal/pages/pagelog.go).
    "a page's history, long history (ms)": 200,                 # measured 82
    "a renamed page's history (ms)": 200,                       # 99
    "a page that isn't there (ms)": 100,                        # 42
    # Every commit is read once for the deleted pages (0.6 s), and after
    # that only what is new (readDeletions in go/internal/pages).
    "the deleted pages, again (ms)": 50,                        # 19
    "the commit-graph written at the start (s)": 10,            # 1.2
})


@pytest.fixture()
def long_history(git_wiki_dir):
    """The wiki with a history of HISTORY commits in main's repository, before its server starts
    (an existing wiki that has no commit-graph yet): pages in folders
    edited, made, deleted and renamed, and task-like files changed more
    often than pages.
    "projects/plan" is made first and edited throughout, "notes/draft"
    renamed twice on the way to "archive/final"."""
    main = git_wiki_dir / layout.MAIN
    rng = random.Random(17)
    folders = ["", "projects", "meetings", "howto", "customers", "projects/alpha"]
    pages = {f"{rng.choice(folders) or 'top'}/page{i}.md": text(rng, 40) for i in range(300)}
    pages["projects/plan.md"] = "# Plan\n\n" + text(rng, 40)
    pages["notes/draft.md"] = "# Draft\n\n" + text(rng, 40)
    lists = [[text(rng, 6) for _ in range(30)] for _ in range(40)]
    fixed = {"projects/plan.md", "notes/draft.md"}
    git = lambda *args, **kw: subprocess.run(["git", "-C", str(main), *args], check=True, capture_output=True, **kw)
    ref = git("symbolic-ref", "HEAD", text=True).stdout.strip().encode()
    when = 1_700_000_000
    named = lambda path: layout.page(layout.MAIN, path.removesuffix(".md"))      # as Zonewiki's messages name a page
    blob = lambda path, s: b"M 644 inline %s\ndata %d\n%s\n" % (path.encode(), len(s.encode()), s.encode())
    imp = subprocess.Popen(["git", "-C", str(main), "fast-import", "--quiet"], stdin=subprocess.PIPE)

    def commit(msg, *changes, first=False):
        nonlocal when
        when += 600
        imp.stdin.write(b"commit %s\nauthor bench <bench@example.org> %d +0000\ncommitter Zonewiki <zonewiki@localhost> %d +0000\n"
                        b"data %d\n%s\n" % (ref, when, when, len(msg), msg.encode()))
        if first:
            imp.stdin.write(b"from %s^0\n" % ref)
        imp.stdin.write(b"".join(changes) + b"\n")

    commit("Import", *(blob(p, s) for p, s in pages.items()), first=True)
    renames = {HISTORY // 3: ("notes/draft.md", "notes/second.md"), 2 * HISTORY // 3: ("notes/second.md", "archive/final.md")}
    made = 0
    for c in range(HISTORY - 1):
        if c in renames:
            old, new = renames[c]
            pages[new] = pages.pop(old)
            fixed = (fixed - {old}) | {new}
            commit(f"Rename {named(old)} to {named(new)}", b"D %s\n" % old.encode(), blob(new, pages[new]))
            continue
        r = rng.random()
        if r < 0.55:
            i = rng.randrange(len(lists))
            lists[i][rng.randrange(30)] = text(rng, 6)
            commit("Update task", blob(f"_bench/list{i:02d}.json", json.dumps(lists[i], indent=1)))
        elif r < 0.93 or c % 300 == 0:
            p = "projects/plan.md" if c % 300 == 0 else rng.choice(list(pages))
            pages[p] += "\n\n" + text(rng, 12)
            commit(f"Save {named(p)}", blob(p, pages[p]))
        elif r < 0.97:
            made += 1
            p = f"{rng.choice(folders) or 'top'}/new{made}.md"
            pages[p] = text(rng, 40)
            commit(f"Create {named(p)}", blob(p, pages[p]))
        else:
            p = rng.choice(list(pages))
            if p in fixed:
                continue
            del pages[p]
            commit(f"Delete {named(p)}", b"D %s\n" % p.encode())
    imp.stdin.close()
    assert imp.wait() == 0
    git("checkout", "-q", "-f", "HEAD")
    git("repack", "-a", "-d", "-q")
    return main


def test_a_long_history(long_history, client):
    """What a page's history costs after a team's years (HISTORY commits;
    Packing the repository in docs/spec/deployment.md): a page edited
    throughout, one renamed twice, a link to a page that never was (Zonewiki
    asks whether it was deleted), the deleted pages; and how long Zonewiki's
    start takes to write the commit-graph these ask, in the background."""
    graph = long_history / ".git/objects/info/commit-graphs/commit-graph-chain"
    start = time.monotonic()
    while not graph.exists() and time.monotonic() - start < 600:
        time.sleep(0.05)
    assert graph.exists(), "no commit-graph after the start"
    got = {"the commit-graph written at the start (s)": time.monotonic() - start}
    for name, path, must in [
        ("a page's history, long history (ms)", "/history/main/projects/plan", b"projects/plan"),
        ("a renamed page's history (ms)", "/history/main/archive/final", b"Renamed from"),
        ("a page that isn't there (ms)", "/page/main/never/was-here", None),
    ]:
        ms, resp = timed(lambda: client.get(path, headers=HOST))
        assert resp.status_code in (200, 302), (path, resp.status_code)
        assert must is None or must in resp.data, (path, must)
        got[name] = ms
    first = time.perf_counter()
    deleted = client.get("/page/_deleted", headers=HOST)
    print(f"\n\nThe deleted pages, first look: {(time.perf_counter() - first) * 1000:.0f} ms")
    assert deleted.status_code == 200 and b"Restore" in deleted.data
    got["the deleted pages, again (ms)"], _ = timed(lambda: client.get("/page/_deleted", headers=HOST))
    print(f"\nA long history: {HISTORY} commits\n")
    report(got)
