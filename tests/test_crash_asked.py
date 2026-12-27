"""The crash hunt's judge() around a made-up server: that each oracle of several
spaces is asked, and that nothing one found goes with what fails after it. The
server serves a folder as its lists say; each test spoils one thing."""

import base64
import json
import shutil
import subprocess
from types import SimpleNamespace

import pytest

from tests import settings
from tests import test_crash_spaces as made
from tests.crash import limits, oracles, spaces
from tests.crash.ledger import PERSONS, SAFE, VERSION, look, space_of
from tests.crash.ops import CLONES, TOKENS
from tests.goserver import token_hash

LISTS = {"main": "members = everyone:writes, admins:owns\n", "dev": "members = tester:owns, carol:reads\n"}
FILES = {"main/p.md": "zqt-1-1.\n", "dev/a.md": "zqt-1-2.\n", "dev/b.md": "zqt-1-3.\n", "dev/_assets/x.bin": "x"}
NEVER = "one who was never a member"


class Answer:
    def __init__(self, status, text=""):
        self.status_code, self.text, self.headers = status, text, {}

    def get_data(self, as_text=False):
        return self.text if as_text else self.text.encode()

    def get_json(self, silent=False):
        return json.loads(self.text)


class AskedWiki:
    """One user's client. shown: (user, path): the answer in place of the true
    one, or what is raised; lets: (user, space) let in to write all the same."""

    def __init__(self, folder, user, shown, lets):
        self.folder, self.user, self.shown, self.lets = folder, user, shown, lets

    def role(self, space):
        return spaces.role_in(self.user, space, look(self.folder))

    def get(self, path, **more):
        if spoilt := self.shown.get((self.user, path)):
            if isinstance(spoilt, Exception):
                raise spoilt
            return Answer(*spoilt)
        there = look(self.folder)
        if path == "/api/tasks":
            return Answer(200, json.dumps([{"id": t} for (kind, t), (value, *_) in there.items() if kind == "task" and self.role(spaces.task_space(value))]))
        what, _, rest = path.removeprefix("/api").lstrip("/").partition("/")
        if what not in ("page", "spaces", "folder", "history", "revision", "page-preview") or rest in ("_deleted", "main/index"):
            return Answer(200, "[]")
        if not self.role(space_of(rest)):
            return Answer(404)
        return Answer(200, there["page", f"{rest}.md"][0] if what == "page" else "")

    def post(self, path, data, **more):
        page = path.removeprefix("/edit/")
        space = space_of(page)
        if self.role(space) not in ("owns", "writes") and (self.user, space) not in self.lets:
            return Answer(403)
        (self.folder / f"{page}.md").write_text(data["content"])
        if (self.folder / space / ".git").is_dir():
            commit(self.folder / space)
        return Answer(302)


class ByToken:
    """Whoever's token is sent: MCP and /git/, as they should be. spoilt: (user,
    tool or "/git/", slug or space): let in all the same."""

    def __init__(self, folder, spoilt):
        self.folder, self.spoilt, self.asked = folder, spoilt, []

    def reads(self, user, what, name):
        self.asked.append((user, what, name))
        return bool(spaces.role_in(user, space_of(name), look(self.folder))) or (user, what, name) in self.spoilt

    def post(self, path, headers, **more):
        if path.startswith("/git/"):
            return self.git(path, headers, b"0008NAK\n" + made.PACK)
        user, = (user for user, token in TOKENS.items() if headers["Authorization"] == f"Bearer {token}")
        tool, args, there = more["json"]["params"]["name"], more["json"]["params"]["arguments"], look(self.folder)
        page = args.get("slug") or ("dev/x" if "url" in args else "")
        ok = not page or self.reads(user, tool, page) and (tool == "read_file" or ("page", f"{page}.md") in there)
        text = "" if not page else "No such file" if tool == "read_file" and not ok else there["page", f"{page}.md"][0] if ok and tool == "read_page" else f'No page "{page}"'
        return Answer(200, json.dumps({"jsonrpc": "2.0", "id": 1, "result": {"content": [{"type": "text", "text": text}], "isError": not ok}}))

    def get(self, path, headers, **more):
        return self.git(path, headers, subprocess.run(["git", "-C", str(self.folder / path.split("/")[2]), "rev-parse", "HEAD"], capture_output=True).stdout)

    def git(self, path, headers, gives):
        user, _, token = base64.b64decode(headers["Authorization"].removeprefix("Basic ")).decode().partition(":")
        assert TOKENS[user] == token
        its = Answer(200) if self.reads(user, "/git/", f"{path.split('/')[2]}/x") else Answer(404)
        its.get_data = lambda as_text=False: gives
        return its


def commit(repo):
    for args in (["add", "-A"], ["commit", "-q", "--allow-empty", "-m", "s"]):
        subprocess.run(["git", "-C", str(repo), "-c", "user.name=u", "-c", "user.email=u@example.com", *args], check=True, capture_output=True,
                       env=settings.GIT_ENV)


NO_TOKEN = "O3: what an assistant is shown, as the wiki has no such token"     # this one's settings, as an older folder's


@pytest.fixture
def asked(tmp_path, monkeypatch):
    """judge() of a wiki of main and dev, which bob isn't in."""
    wiki = tmp_path / "wiki"
    for name, text in {**FILES, **{f".zone/spaces/{space}": said for space, said in LISTS.items()}}.items():
        (wiki / name).parent.mkdir(parents=True, exist_ok=True)
        (wiki / name).write_text(text)
    for space in LISTS:
        subprocess.run(["git", "init", "-q", str(wiki / space)], check=True)
        commit(wiki / space)
    (tmp_path / "config").write_text("")
    base, lines = look(wiki), oracles.lines_of(wiki)

    def judge(*marks, change=lambda wiki: None, shown=None, lets=(), log="", k=3, by_token=None):
        users = {user: AskedWiki(wiki, user, shown or {}, lets) for user in (spaces.ADMIN, *spaces.READERS)}

        class Served:
            up, took, late, client = True, 0.1, False, users[spaces.ADMIN]
            client.client = client

            def __init__(self, folder, to):
                self.log = to
                to.write_text(log)

            def stop(self):
                pass

        monkeypatch.setattr(oracles, "Serving", Served)
        monkeypatch.setattr(oracles, "_users", lambda server, folder, v, out: out.update(users))
        if by_token:
            monkeypatch.setattr(oracles.GoClient, "beside", lambda other: by_token)
            (tmp_path / "config").write_text(CLONES + "".join(f"token = {token_hash(token)}\n" for token in TOKENS.values()))
        change(wiki)
        return oracles.judge(wiki, made.spaces_ledger(*marks, base=base), k, lines, tmp_path / "config", tmp_path / "log")

    judge.wiki = wiki
    return judge


def keys(verdict):
    return [f"{f.oracle} {f.lost}" for f in verdict.findings]


def test_a_whole_wiki_has_no_finding(asked):
    verdict = asked()
    assert keys(verdict) == [] and verdict.errors == [] and not verdict.met and verdict.mended


def test_a_page_whose_saves_commit_holds_an_edit_is_counted_and_is_no_base_for_the_next_epoch(asked, monkeypatch):
    main, edit, saved = asked.wiki / "main", FILES["main/p.md"], "zqt-1-9.\n"
    head = oracles.history(main).head
    monkeypatch.setattr(limits, "state", lambda log, cut: {"main/p.md": SimpleNamespace(data=edit.encode()),
                                                           **({f"main/.git/objects/{head[:2]}/{head[2:]}": None} if cut.at > 1 else {})})

    def lies(wiki):
        (main / "p.md").write_text(saved)
        st = (main / "p.md").stat()
        note = {"at": 1, "head": "", "files": {"p.md": [st.st_mtime_ns, st.st_size]}}, {"made": head, "parent": ""}
        (main / ".git" / limits.NOTE).write_text("".join(json.dumps(line) + "\n" for line in note))

    verdict = asked(("save", VERSION, 1, 3, [["page", "main/p.md", saved]]), ("edit by hand", SAFE, 2, 3, [["page", "main/p.md", edit]]), change=lies, k=4)
    assert keys(verdict) == [] and verdict.errors == [] and verdict.met == {limits.EDIT_IN_SAVE: 1} and not verdict.mended


def test_a_page_with_a_refused_text_is_counted_and_is_no_base_for_the_next_epoch(asked, monkeypatch):
    monkeypatch.setattr(limits, "refused_under_edit", lambda name, text, *its: (name, text) == ("main/p.md", "zqt-1-9.\n"))
    verdict = asked(change=lambda wiki: (wiki / "main/p.md").write_text("zqt-1-9.\n"))
    assert "O1 page cut" not in keys(verdict) and verdict.met[limits.REFUSED_TEXT] == 1 and not verdict.mended


@pytest.mark.parametrize("limit, name, change", [
    (limits.REFUSED_RUNNING, "refused_running", lambda page: page.write_text("zqt-1-9.\n")), (limits.REFUSED_DELETE, "refused_delete", lambda page: page.unlink())])
def test_a_page_as_a_running_save_or_delete_left_it_is_counted_and_is_no_base_for_the_next_epoch(asked, monkeypatch, limit, name, change):
    monkeypatch.setattr(limits, name, lambda page, *its: page == "main/p.md" and (name == "refused_delete" or its[0] == "zqt-1-9.\n"))
    verdict = asked(change=lambda wiki: change(wiki / "main/p.md"))
    assert keys(verdict) == [] == verdict.errors and verdict.met[limit] == 1 and not verdict.mended


# What was found stays, whatever fails after it.

LEAKS = {("bob", "/page/dev/a"): (200, FILES["dev/a.md"])}
LEAKED = [f"O3 {NEVER} reads again: a page", f"O3 {NEVER} reads again: a text is shown"]


def test_a_leak_stays_found_where_the_server_dies_at_a_later_request(asked):
    verdict = asked(shown={**LEAKS, ("bob", "/search?q=zqt"): oracles.Unanswered("died while serving", "x")})
    assert keys(verdict)[:3] == [*LEAKED, "O7 died while serving"]


def test_an_answer_not_understood_takes_neither_a_leak_nor_the_other_users_with_it(asked):
    verdict = asked(shown={**LEAKS, ("bob", "/api/tasks"): (200, "no json"), ("carol", "/page/dev/b"): (404, "")})
    assert keys(verdict) == [*LEAKED, "O3 a member doesn't read a page"] and len(verdict.errors) == 1


# Each oracle is asked.

MOVE = {**made.MOVE, "pages": {"main/p.md": "dev/p.md"}, "texts": {"dev/p.md": FILES["main/p.md"]}, "uploads": {}}


@pytest.mark.parametrize("how, found", [
    ({"shown": LEAKS}, LEAKED),
    ({"lets": [("bob", "dev")]}, [f"O3 {NEVER} writes"]),
    ({"change": lambda wiki: (wiki / ".zone/spaces/dev").write_text("members = tester:owns\n")}, ["O3 member list other"]),
    ({"change": lambda wiki: shutil.rmtree(wiki / "dev/.git")}, ["O5 a space's history gone"]),
    ({"shown": {("bob", "/changes"): (500, "")}}, ["O7 /changes fails"])])
def test_each_oracle_is_asked(asked, how, found):
    verdict = asked(**how)
    assert set(found) <= set(keys(verdict)) and verdict.errors == []


def test_each_users_token_is_asked(asked):
    """The whole wiki has no finding, and an assistant and a clone let in too far have."""
    server = ByToken(asked.wiki, ())
    verdict = asked(by_token=server)
    assert keys(verdict) == [] and verdict.errors == [] and NO_TOKEN not in verdict.unasked
    assert {(user, what) for user, what, _ in server.asked} >= {(user, what) for user in TOKENS for what in ("read_page", "history", "read_file", "/git/")}
    for what, name, lost in (("read_page", "dev/a", "a page through MCP"), ("/git/", "dev/x", "a history is cloned")):
        assert f"O3 {NEVER} reads again: {lost}" in keys(asked(by_token=ByToken(asked.wiki, {("bob", what, name)})))


def test_a_clone_is_asked_again_while_the_slot_is_taken(asked):
    server, busy = ByToken(asked.wiki, ()), set()

    def first_busy(ask):
        def answer(path, headers, **more):
            if path.startswith("/git/") and (at := (path, headers["Authorization"])) not in busy:
                busy.add(at)
                return Answer(429)
            return ask(path, headers=headers, **more)
        return answer

    server.get, server.post = first_busy(server.get), first_busy(server.post)
    verdict = asked(by_token=server)
    assert keys(verdict) == [] and verdict.errors == [] and busy


@pytest.mark.parametrize("answer", [Answer(200, '{"error": {"code": -32603}}'), Answer(500, "no"), Answer(401, "no"), Answer(429, "no")])
def test_an_error_of_the_protocols_or_of_http_is_no_refusal(asked, answer):
    server = ByToken(asked.wiki, ())
    server.post = lambda path, **more: answer if path == "/mcp" else ByToken.post(server, path, **more)
    assert "O7 MCP read_page of a page… fails" in keys(asked(by_token=server))


def test_a_personal_space_is_asked_for_who_writes_in_it(asked):
    home = asked.wiki / made.HOME
    home.mkdir(parents=True)
    subprocess.run(["git", "init", "-q", str(home)], check=True)
    commit(home)
    assert f"O3 {made.READS_IT.replace('reads again: ', 'writes')}" in keys(asked(lets=[("bob", made.HOME)]))


def test_a_deleted_page_of_a_space_is_asked_for(asked):
    (asked.wiki / "dev/gone.md").write_text("zqt-1-4.\n")
    commit(asked.wiki / "dev")
    had = subprocess.run(["git", "-C", str(asked.wiki / "dev"), "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    (asked.wiki / "dev/gone.md").unlink()
    commit(asked.wiki / "dev")
    for path in ("/page/dev/gone", "/history/dev/gone", f"/revision/dev/gone/{had}"):
        assert any(key.startswith(f"O3 {NEVER} reads again: a deleted page") for key in keys(asked(shown={("bob", path): (200, "")})))
    head = subprocess.run(["git", "-C", str(asked.wiki / "dev"), "symbolic-ref", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    (asked.wiki / "dev/.git" / head).unlink()
    assert asked().unasked["O3: a deleted page, as git gives no history of the space"] == 1


def test_o4_is_asked_and_what_it_met_and_left_is_counted(asked):
    verdict = asked(made.moved(None, [], move=MOVE), change=lambda wiki: (wiki / "dev/p.md").write_text(FILES["main/p.md"]))
    assert keys(verdict) == ["O4 page in both spaces, no record"]


def test_what_a_failing_view_would_show_is_counted_as_not_asked(asked):
    assert asked(shown={("bob", "/changes"): (500, "")}).unasked == {"O3: what /changes shows, as it fails": 1, NO_TOKEN: 3}


@pytest.mark.parametrize("path", ["/history/dev/a", "/revision/dev/a/{sha}", "/api/page-preview/dev/a", "/folder/dev"])
def test_a_page_of_each_space_is_asked_for_its_history_and_an_old_version(asked, path):
    sha = subprocess.run(["git", "-C", str(asked.wiki / "dev"), "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    found, = keys(asked(shown={("bob", path.format(sha=sha)): (200, "")}))
    assert found.startswith(f"O3 {NEVER} reads again: a")


def test_a_space_whose_pages_git_gives_no_history_of_is_counted_and_one_without_pages_isnt(asked):
    said = "O3: a page's history and old version, as git gives none of the space"
    subprocess.run(["git", "init", "-q", str(asked.wiki / "empty")], check=True)
    assert said not in asked().unasked
    head = subprocess.run(["git", "-C", str(asked.wiki / "dev"), "symbolic-ref", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    (asked.wiki / "dev/.git" / head).unlink()
    assert asked().unasked[said] == 1


def test_a_text_that_came_and_went_again_is_found_in_the_history(asked):
    """A move from dev that a start took back, after main had a version with it."""
    move = {**MOVE, "from": "dev", "to": "main", "pages": {"dev/a.md": "main/a.md"}, "texts": {"main/a.md": FILES["dev/a.md"]}}
    leak = {("bob", "/changes"): (200, FILES["dev/a.md"])}
    assert keys(asked(made.moved(None, [], move=move), shown=leak)) == [LEAKED[1]]
    (asked.wiki / "main/a.md").write_text(FILES["dev/a.md"])
    commit(asked.wiki / "main")
    (asked.wiki / "main/a.md").unlink()
    commit(asked.wiki / "main")
    assert LEAKED[1] not in keys(asked(made.moved(None, [], move=move), shown=leak))


def test_what_follows_from_a_persons_lost_commit_is_part_of_that_limit(asked):
    """/changes fails for the space's reader, and a move out of it waits."""
    dev = asked.wiki / "dev"
    sha = subprocess.run(["git", "-C", str(dev), "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip()
    move = {**MOVE, "from": "dev", "to": "main", "pages": {"dev/a.md": "main/a.md"}, "texts": {"main/a.md": FILES["dev/a.md"]}}
    made.record_in(asked.wiki, "dev/a.md", "main/a.md")
    log = (f"the history in {dev} isn't whole, or that can't be told, and was left as it is (the lost commit {sha} isn't Zonewiki's, or not known to be): "
           "saves there may not be committed; torn objects, if any, are in x\n"
           f"A sequence 00ab {made.CANT_TELL.replace('main', 'dev')}\n")

    def lose(wiki):
        (dev / ".git/objects" / sha[:2] / sha[2:]).unlink()
        for log in (dev / ".git/logs/refs/heads").iterdir():        # which no repair goes back past
            log.write_text(log.read_text().replace("\tcommit (initial): s", "\tpull: Fast-forward"))
        (wiki / "main/a.md").write_text(FILES["dev/a.md"])

    verdict = asked(("commit by hand", PERSONS, 1, 2, [], {"sha": sha, "space": "dev", "synced": False}), made.moved(None, [], move, sent=3),
                    change=lose, log=log, k=5, shown={("carol", "/changes"): (500, ""), ("carol", "/page/_deleted"): (500, "")})
    assert keys(verdict) == [] and verdict.met == {limits.PERSONS_COMMIT: 3} and not verdict.errors       # the history, the views, the move


def test_changes_failing_beside_a_persons_commit_on_a_lost_one_is_part_of_that_limit(asked):
    dev = asked.wiki / "dev"
    shas = []
    for _ in range(2):
        commit(dev)
        shas.append(subprocess.run(["git", "-C", str(dev), "rev-parse", "HEAD"], check=True, capture_output=True, text=True).stdout.strip())
    under, sha = shas
    marks = ("edit by hand", SAFE, 1, 2, [], {"open": ["dev/b.md"]}), ("commit by hand", PERSONS, 3, 4, [], {"sha": sha, "space": "dev", "synced": True})
    log = (f"the history in {dev} isn't whole, or that can't be told, and was left as it is (someone else's commit {sha} is newer than the last save): "
           "saves there may not be committed; torn objects, if any, are in x\n")
    verdict = asked(*marks, change=lambda wiki: (dev / ".git/objects" / under[:2] / under[2:]).unlink(), log=log, k=5,
                    shown={("carol", "/changes"): (500, "")})
    assert keys(verdict) == [] and verdict.met == {limits.ON_LOST: 2} and not verdict.mended      # no base for another epoch
