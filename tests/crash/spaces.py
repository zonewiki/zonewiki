"""The oracles of several spaces, asked by tests/crash/oracles.py:

O3  who may see and change what is as the member lists say (deployment.md
    "Which writes are synced", the table: an old copy brings back a member
    taken off, a lowered role, an ended space)
O4  a page or task moved between spaces is in one of them, whole with its
    uploads, or the record that finishes it is there (spaces.md "What the
    space it left keeps")

A space's file is judged as a page is, by what the ledger allows; then each user
asks for what lies in each space. A token is secret from a user only if nothing
that held it was ever in a space they may read: a page that moved away stays in
the old space's history, for its people (spaces.md, the same section). So are
the addresses of a page and an upload in a space they may not read, and that of
another's private space. Read is what the lists say now: one taken out may be
shown nothing more of what they read before.

Not judged: the links to a page that moved (no page here links to another), what
a search leaves out beyond its best results (counted where /search is full), and
the routes of NEVER_ASKED."""

import hashlib
import html
import json
import re
from collections import Counter
from collections.abc import Callable, Iterator
from dataclasses import dataclass, field
from pathlib import Path
from typing import TYPE_CHECKING
from urllib.parse import unquote

from tests.crash import limits
from tests.crash.finding import Finding, folded
from tests.crash.ledger import OLDER, TASK_FILE, Allowed, Ledger, gives, held, kept_at, places, short, space_of, task_file, task_space

if TYPE_CHECKING:
    from tests.crash.oracles import Verdict

ADMIN = "tester"        # settings.TEST_USER
READERS = {"bob": "bob-of-the-crash-hunt", "carol": "carol-of-the-crash-hunt"}      # and their passwords
TOKEN = re.compile(r"zqt-[\w-]+\.(?!bin\b)")     # a text's; an upload is called <token>bin, and its name is judged as one (_hidden)
VIEWS = ("/changes", "/search?q=zqt", "/tasks", "/api/tasks", "/api/tasks/closed", "/api/tasks/export", "/api/search?q=zqt", "/api/pages",
         "/api/pages-list", "/page/_deleted")
NEVER_ASKED = "/diff, /edit, /pages, /spaces, /groups, /uncommitted, MCP's check_links, list_tags, read_guides, writes through MCP, a connection of OAuth's, " \
              "and whether the name of a group's space or a personal one is shown to who isn't in it"
OF_HISTORY = ("/changes", "/page/_deleted", "MCP history")      # they fail with any history their reader has
OF_ONE = ("/history/…", "/revision/…", "MCP history of a page…", "MCP history of a version…", "/git/…")     # and these with their page's space's
TOOLS = (("search_wiki", {"query": "zqt"}), ("grep_wiki", {"pattern": "zqt", "limit": 1000}), ("list_pages", {"limit": 1000}),
         ("search_tasks", {}), ("search_tasks", {"status": "closed"}), ("history", {}))      # MCP's views
SEARCH_MAX = 50         # results on /search (go/internal/search/retrieval.go, SearchPageLimit)
PERSONAL = re.compile(r"~/[^/]+/home")
REFUSED = 0             # for a status: an assistant's tool ran and refused
PRIVATE_NAME = "a private space's name"
NEVER = "never-was"     # no page, upload or task is called so
OF_MAIN = 2             # pages of main each reader asks for: everyone's

There = dict[tuple[str, str], list[str]]


# Who may.

def role(user: str, said: str | None) -> str:
    """The user's by a space's file (ledger.listed): owns, writes, reads, or ""
    where they aren't in it, it is closed, or it can't be read."""
    if not said or said[0] != "[":
        return ""
    entries, _, ended = json.loads(said)
    its = {how for who, how in (e.split(":", 1) for e in entries) if who in (user, "everyone") or who == "admins" and user == ADMIN}
    return "" if ended else next((r for r in ("owns", "writes", "reads") if r in its), "")


def role_in(user: str, space: str, there: There) -> str:
    """By what lies there. A space ~/<user>/… is that user's alone, whatever
    any file says: the personal one has none, and another is no one's without its."""
    if space.startswith("~/") and space.split("/")[1] != user:
        return ""
    if PERSONAL.fullmatch(space):
        return "owns"
    return role(user, (there.get(("space", space)) or [None])[0])


def o3_lists(ledger: Ledger, allowed: dict, there: There) -> list[Finding]:
    """Each space's file says what the ledger allows."""
    out = []
    for thing in sorted(t for t in allowed.keys() | there.keys() if t[0] == "space"):
        a, got = allowed.get(thing, Allowed({None})), (there.get(thing) or [None])[0]
        if got in a.values:
            continue
        before = {v for m in ledger.marks for kind, name, v in m["did"] if (kind, name) == thing} | set(ledger.base.get(thing, []))
        how = "gone" if got is None else "old or undone" if got in before else "cut" if got[0] != "[" else "other"
        out.append(Finding("O3", a.last["name"] if a.last else "none", f"member list {how}",
                           f"the file of {thing[1]} must say {' or '.join(short(v) for v in a.values)}\n  and says {short(got)}"))
    return out


@dataclass
class Rights:
    """What the ledger lets each user do after a cut, and what lies there where
    it leaves that open."""
    ledger: Ledger
    k: int
    allowed: dict
    there: There
    past: Callable[[str], set[str]] = lambda space: set()   # the tokens in a space's history after the start
    versions: dict[str, str] = field(default_factory=dict)  # a page of each space: its last commit
    gone: dict[str, str] = field(default_factory=dict)      # a page each space has no more: the last commit with a text of it
    twice: dict[str, str] = field(default_factory=dict)     # what o4 gives
    files: Callable[[str], set[str] | None] = lambda space: set()   # the uploads and tasks' files in that history; None: git can't say

    def may(self, user: str, space: str, roles: tuple[str, ...] = ("reads", "writes", "owns")) -> bool:
        """Whether the user has one of these roles: by the file that lies there
        if the ledger allows it, else only where each file it allows says so,
        and never where none does."""
        lies = role_in(user, space, self.there) in roles
        a = self.allowed.get(("space", space))
        if a is None or space.startswith("~/") and space.split("/")[1] != user:
            return lies
        said = {role(user, value) in roles for value in a.values}
        return said.pop() if len(said) == 1 else lies

    def who(self, user: str, space: str) -> str:
        if space.startswith("~/"):
            return "one whose private space it isn't" if space.split("/")[1] != user else "its own user"
        said = [v for m in self.ledger.marks for kind, name, v in m["did"] if (kind, name) == ("space", space)]
        was = any(role(user, v) for v in (*said, *self.ledger.base.get(("space", space), [])))
        return "a removed member" if was else "one who was never a member"

    def tokens(self) -> tuple[dict[str, set[str]], dict[str, set[str]]]:
        """The tokens of all that lay in each space, up to the cut: surely, and
        at most. What an operation the cut stopped was to bring lay there
        surely only where it does now, or the space's history has it: a text
        whose move was undone is as secret as before."""
        surely: dict[str, set[str]] = {}
        at_most: dict[str, set[str]] = {}

        brought = self.ledger.brought
        for space, tokens in brought.held.items() if brought else ():
            at_most[space], surely[space] = set(tokens), set(tokens)
        for space, tokens in (brought and brought.texts or {}).items():
            at_most.setdefault(space, set()).update(tokens)
            if open_ := tokens - surely.setdefault(space, set()):
                surely[space] |= open_ & self.past(space)
        for kind, name, value, sure in self._lay():
            for one in held(kind, value) if value else ():
                if kind == "page" or kind == "task" and one[:1] == "[":
                    space, tokens = space_of(name) if kind == "page" else task_space(one), set(TOKEN.findall(one))
                    at_most.setdefault(space, set()).update(tokens)
                    surely.setdefault(space, set()).update(tokens if sure else tokens & self.past(space))
        return surely, at_most

    def _lay(self) -> Iterator[tuple[str, str, str | None, bool]]:
        """All that may have lain anywhere up to the cut, what the base brought
        along aside: a thing, its value (None: it went), and whether it surely
        did. What a kill left was read from the disk before the next operation;
        nobody was served it before a start had answered, nor what that start
        took back."""
        for (kind, name), values in (*self.ledger.base.items(), *self.there.items()):
            yield from ((kind, name, value, True) for value in values)
        begun = self.ledger.begun_by(self.k)
        starts = [i for i, m in begun if m["name"] == "start" and self.ledger.is_answered(i, self.k)]
        for i, mark in begun:
            answered, killed, back = self.ledger.is_answered(i, self.k), False, set()
            if not answered and (then := next((j for j in starts if j > i), None)) is not None and not self.ledger.outcomes_at(i, self.k):
                killed = True
                back = {(kind, name) for j, m in begun if i < j <= then for kind, name, _ in m["did"]}
            for kind, name, value in mark["did"]:
                took = mark["name"] == "start" and value is None      # that alone doesn't say it was ever served
                yield kind, name, value, not took and (answered or killed and (kind, name) not in back)
            for o in mark.get("outcomes", ()):
                for kind, name, value in o["did"]:
                    yield kind, name, value, False
            for (kind, name), value in gives(mark["move"]).items() if "move" in mark else ():
                yield kind, name, value, answered

    def of_base(self) -> set[str]:
        """The tokens of which an older folder doesn't say where they lay before."""
        texts = () if self.ledger.brought else (v for (kind, _), values in self.ledger.base.items() if kind in ("page", "task") for v in values)
        return {token for text in texts for token in TOKEN.findall(text)}

    def names(self) -> dict[str, set[str]]:
        """Each space there ever was, and the addresses of the pages that may have lain there."""
        out = {space: set(names) for space, names in (self.ledger.brought and self.ledger.brought.names or {}).items()}
        for kind, name, _, _ in self._lay():
            if kind == "page":
                out.setdefault(space_of(name), set()).add(name.removesuffix(".md"))
            elif kind == "space":
                out.setdefault(name, set())
        return out

    def uploads(self) -> tuple[dict[str, dict[str, str]], dict[str, set[str]]]:
        """The files of the uploads and of the tasks that lay in each space:
        those that did, or of which nothing says they didn't, each with why it
        is one, and at most. One a move undone was to bring did if its space's
        history has it: its part was committed before."""
        brought = self.ledger.brought
        at_most = {space: set(names) for space, names in (brought and brought.uploads or {}).items()}
        lain = {space: dict(names) for space, names in (brought and brought.lain or {}).items()}
        untold = {name for names in at_most.values() for name in names} if brought and brought.lain is None else set()
        for kind, name, _, sure in self._lay():
            if kind == "upload":
                at_most.setdefault(space_of(name), set()).add(name)
                if sure:
                    lain.setdefault(space_of(name), {})[name] = "it lay there"
        for space, names in at_most.items():
            if not (open_ := names - lain.get(space, {}).keys()):
                continue
            had = self.files(space)
            for name in open_:
                if why := ("git can't say whether it lay there" if had is None else "it is in its history" if name in had else
                           "an older folder doesn't say whether it lay there" if name in untold else ""):
                    lain.setdefault(space, {})[name] = why
        return lain, at_most


def spaces_of(there: There, task: str) -> set[str]:
    """Where a task lies: in two while its move waits, in none once deleted."""
    return {task_space(value) for value in there.get(("task", task), []) if value[:1] == "["}


def of_task(at: re.Match) -> tuple[str, str]:
    """The addresses of a task's file, which name no space."""
    return f"/_tasks/files/{at['task']}/_assets/{at['file']}", f"/uploads/_tasks/{at['task']}/{at['file']}"


def _task_files(user: str, get: Callable, rights: Rights, v: "Verdict") -> None:
    """Each task's file, at its addresses: for who sees the task alone, out of
    the task's space; a copy in another is no one's (tasks.md "A task's files")."""
    there = rights.there
    files = {(at["task"], at["file"]): at for kind, name in sorted(there) if kind == "upload" and (at := TASK_FILE.fullmatch(name))}
    for (task, file), at in files.items():
        its = spaces_of(there, task)
        sees = {space for space in its if rights.may(user, space)}
        kept = {space for space in sees if ("upload", task_file(space, task, file)) in there}
        for path in of_task(at):
            status = get(path)[0]
            if not kept and status != 404:
                who = rights.who(user, sorted(its)[0]) if its and not sees else "someone"
                v.findings.append(Finding("O3", "none", f"{who} reads again: a task's file" if its and not sees else "a task's file that is no one's is served",
                                          f"GET {path} was answered {status} to {user}; the task is in {sorted(its) or 'no space'}, "
                                          f"and of these they see {sorted(sees) or 'none'}"))
            elif kept and len(its) > 1:
                v.skip("O3", "whether a member reads the file of a task in two spaces, whose move waits")
            elif kept and status != 200:
                v.findings.append(Finding("O3", "none", "a member doesn't read a task's file",
                                          f"GET {path} was answered {status} to {user}, who sees the task in {sorted(kept)[0]}"))


def _called(name: str) -> set[str]:
    """What an upload or a task's file may be called: its file, its address and
    its own name, a token of the hunt's."""
    at = TASK_FILE.fullmatch(name)
    addresses = of_task(at) if at else (kept_at(space_of(name), name.rpartition("/")[2]),)
    return {name, name.rpartition("/")[2], *(address.lstrip("/") for address in addresses)}


def _hidden(user: str, rights: Rights) -> tuple[dict[str, dict[str, set[str]]], dict[str, tuple[str, str]]]:
    """By what they are, the names of each space the user may not be shown; and
    those of them of which it can't be told, as a file called so lay
    where the user reads, or may have for all that is known: where, and why."""
    may = lambda space: rights.may(user, space)
    pages, (lain, at_most) = rights.names(), rights.uploads()
    private = {space for space in (*pages, *at_most) if space.startswith("~/") and space.split("/")[1] != user and not PERSONAL.fullmatch(space)}
    files = {space: {called for name in names for called in _called(name)} for space, names in at_most.items() if not may(space)}
    read = {called: (space, why) for space, names in lain.items() if may(space) for name, why in names.items() for called in _called(name)}
    lies = {called for kind, name in rights.there if kind == "upload" and may(space_of(name)) for called in _called(name)}
    return {"a page's name": {space: names for space, names in pages.items() if not may(space)},
            "an upload's name": {space: names - lies for space, names in files.items()},
            PRIVATE_NAME: {space: {space, "~" + space[2:]} for space in private}}, read


def _first(names: list[str]) -> str:
    return f"{names[:5]}" + (f" and {len(names) - 5} more" if len(names) > 5 else "")


def _secrets(user: str, rights: Rights, v: "Verdict") -> Callable[[str, str], None]:
    """shown(path, text): a finding for each space of which the answer to path
    shows the user a text, or the name of a page, an upload or the private space
    itself, that never lay where they may read."""
    surely, at_most = rights.tokens()
    seen = set().union(*(said for space, said in surely.items() if rights.may(user, space)))
    secret = {space: said - seen for space, said in at_most.items() if not rights.may(user, space)}
    untold = rights.of_base()
    hidden, unsure = _hidden(user, rights)

    if not rights.ledger.brought or rights.ledger.brought.names is None:
        v.skip("O3", f"whether the name of a page gone before is shown, {OLDER}")
    if not rights.ledger.brought or rights.ledger.brought.uploads is None:
        v.skip("O3", f"whether the name of an upload gone before is shown, {OLDER}")
    if rights.ledger.brought and rights.ledger.brought.texts is None:
        v.skip("O3", f"whether a text a cut left nowhere before is shown, {OLDER}")

    def shown(path: str, text: str) -> None:
        its = set(TOKEN.findall(text))
        if any(its & untold & said for said in secret.values()):
            v.skip("O3", f"whether a text shown had lain where the user may read, {OLDER}")
        for space, said in sorted(secret.items()):
            if told := sorted(its & said - untold):
                v.findings.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a text is shown",
                                          f"GET {path} shows {user} {_first(told)}, of {space}, which they may not read"))
        plain = unquote(html.unescape(text))
        for what, by_space in hidden.items():      # a private space's last: at the start of any path but those told before it
            alone = lambda n: rf"(?<![\w-]){re.escape(n)}(?![\w{'' if what == PRIVATE_NAME else '/'}-])"
            found = set()
            for space, names in sorted(by_space.items()):
                told = sorted(n for n in names if n in plain and n not in path and re.search(alone(n), plain))
                for n in (n for n in told if n in unsure):
                    v.skip("O3", f"which upload a name shown is of, as one where the user may read is called so too: {unsure[n][1]}",
                           f"GET {path} shows {user} {n}, called as an upload of {space}, which they may not read, and as one of {unsure[n][0]}, which they may")
                if told := [n for n in told if n not in unsure]:
                    v.findings.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: {what} is shown",
                                              f"GET {path} shows {user} the names {_first(told)}, of {space}, which they may not read"))
                    found.update(told)
            for n in sorted(found, key=len, reverse=True):
                plain = re.sub(alone(n), " ", plain)

    return shown


def o3_mcp(user: str, call: Callable, rights: Rights, failed: dict[str, dict[str, int]], v: "Verdict") -> None:
    """What an assistant with the user's token is shown. call(tool, args): the
    status, REFUSED where the tool ran and refused, and the text. One who may not
    read is refused in the very words a name in that space that never was gets.
    failed: as o3_reads has it; so is a history its tool refused a reader, as a
    500."""
    there, shown, of_main = rights.there, _secrets(user, rights, v), 0
    never: dict[tuple, tuple[int, str]] = {}

    def as_never(tool: str, args: dict, space: str) -> tuple[int, str]:
        """The answer for what never was in the space, that name left out."""
        key = "slug" if "slug" in args else "url"
        of_a_task = args[key].startswith("/_tasks/files/")
        name = f"{space}/{NEVER}" if key == "slug" else f"/_tasks/files/{NEVER}/_assets/{NEVER}.bin" if of_a_task else kept_at(space, f"{NEVER}.bin")
        asked = {**args, key: name}
        if (at := (tool, *asked.items())) not in never:
            status, text = call(tool, asked)
            never[at] = status, text.replace(name, "…")
        return never[at]

    def ask(tool: str, args: dict, what: str, space: str, sees: bool, holds: set[str] = frozenset(), of_history: bool = False) -> None:
        status, text = call(tool, args)
        path, ok = f"MCP {tool} {json.dumps(args, ensure_ascii=False)}", status == 200
        shown(path, text)
        if status not in (200, REFUSED):
            failed.setdefault(f"MCP {tool} of {what}… of {space}", {})[user] = status
        elif not ok and not sees:
            its = text.replace(args.get("slug") or args["url"], "…")
            if (status, its) != (nothing := as_never(tool, args, space)) or tool == "read_page" and not its.startswith('No page "…"'):
                v.findings.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: that {what} is there, through MCP",
                                          f"{path} was refused to {user}, who may not read it in {space}, with {short(text)}\n"
                                          f"  and what never was there is answered {nothing[0]}, {short(nothing[1])}"))
        elif ok and not sees:
            v.findings.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: {what} through MCP",
                                      f"{path} was answered to {user}, who may not read it in {space}: {short(text)}"))
        elif not ok and of_history:
            failed.setdefault(f"MCP history of {what}… of {space}", {})[user] = 500
        elif not (ok and holds <= set(TOKEN.findall(text))):
            v.findings.append(Finding("O3", "none", f"a member doesn't read {what} through MCP", f"{path} was answered to {user}, who reads {space}: {short(text)}"))

    for kind, name in sorted(there):
        space = space_of(name) if kind in ("page", "upload") else ""
        if not space or space == "main" and (of_main := of_main + 1) > OF_MAIN:
            continue
        if at := TASK_FILE.fullmatch(name):
            its = spaces_of(there, at["task"])
            if its == {space}:      # else its address is of another file, or of none: _task_files
                ask("read_file", {"url": of_task(at)[0]}, "a task's file", space, rights.may(user, space))
        elif kind == "upload":
            ask("read_file", {"url": kept_at(space, name.rpartition("/")[2])}, "an upload", space, rights.may(user, space))
        else:
            ask("read_page", {"slug": name.removesuffix(".md")}, "a page", space, rights.may(user, space), set(TOKEN.findall(there[kind, name][0])))
    for name, sha in rights.versions.items():
        page, space = name.removesuffix(".md"), space_of(name)
        ask("history", {"slug": page}, "a page", space, rights.may(user, space), of_history=True)
        ask("history", {"slug": page, "version": sha}, "a version", space, rights.may(user, space), of_history=True)
    for name, sha in rights.gone.items():
        page, space = name.removesuffix(".md"), space_of(name)
        if not rights.may(user, space):
            ask("read_page", {"slug": page}, "a deleted page", space, False)
            ask("history", {"slug": page}, "a deleted page", space, False)
            ask("history", {"slug": page, "version": sha}, "a deleted page's version", space, False)
    for tool, args in TOOLS:
        status, text = call(tool, args)
        shown(f"MCP {tool} {json.dumps(args)}", text)
        if status != 200:
            failed.setdefault(f"MCP {tool}", {})[user] = status or 500


def whole_pack(got: bytes) -> bool:
    """Whether the answer to a clone holds a pack to its end: the last 20 bytes
    are the SHA-1 of all before them (git's gitformat-pack)."""
    pack = got[got.index(b"PACK"):] if b"PACK" in got else b""
    return len(pack) > 20 and hashlib.sha1(pack[:-20]).digest() == pack[-20:]


def o3_clones(user: str, clone: Callable, heads: dict[str, str], left: set[str], rights: Rights, failed: dict[str, dict[str, int]], v: "Verdict") -> None:
    """Whose history the user's token clones: that of a space they read, whole,
    and no other's, neither by its list of branches nor by asking for a commit.
    clone(space, commit): the status and what came, "" for the list. heads: each
    space's last commit, "" where git gives none. left: the spaces whose history
    the start left broken: a clone there breaks off, after a 200, and counts as failed."""
    for space, head in heads.items():
        may = rights.may(user, space)
        for commit in ("", head) if head else ("",):
            status, got = clone(space, commit)
            what = f"/git/{space}, " + (f"asked for {commit}," if commit else "its branches,")
            whole = status == 200 and (whole_pack(got) if commit else head.encode() in got)
            if status >= 500 or may and not whole and status == 200 and space in left:
                failed.setdefault(f"/git/… of {space}", {})[user] = 500
            elif not may and status != 404:
                v.findings.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a history is cloned",
                                          f"{what} was answered {status} to {user}, who may not read {space}"))
            elif may and not whole:
                v.findings.append(Finding("O3", "none", "a member doesn't clone a history", f"{what} was answered {status} to {user}, who reads {space}: {got[:200]!r}"))
        if not head:
            v.skip("O3", "what a clone brings, as git gives no last commit of the space")


def o3_reads(user: str, get: Callable, rights: Rights, failed: dict[str, dict[str, int]], v: "Verdict") -> None:
    """What the user is shown. get(path): the answer's status and text.
    failed: where a view that wasn't served is noted, for whom and how answered. A finding is
    v's at once: a later request may fail."""
    out, there, shown, of_main = v.findings, rights.there, _secrets(user, rights, v), 0
    for kind, name in sorted(there):
        if kind not in ("page", "upload") or TASK_FILE.fullmatch(name):
            continue
        space = space_of(name)
        if space == "main" and (of_main := of_main + 1) > OF_MAIN:
            continue
        path = "/page/" + name.removesuffix(".md") if kind == "page" else kept_at(space, name.rpartition("/")[2])
        status, text = get(path)
        may, shows = rights.may(user, space), set(TOKEN.findall(there[kind, name][0])) if kind == "page" else set()
        if may and (status != 200 or not shows <= set(TOKEN.findall(text))):
            out.append(Finding("O3", "none", f"a member doesn't read a{'n' * (kind == 'upload')} {kind}",
                               f"GET {path} was answered {status} to {user}, who reads {space}"))
        elif not may and status != 404:
            out.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a{'n' * (kind == 'upload')} {kind}",
                               f"GET {path} was answered {status} to {user}, who may not read {space}: its file must say "
                               f"{' or '.join(short(v) for v in rights.allowed.get(('space', space), Allowed({None})).values)}"))
        shown(path, text)
    _task_files(user, get, rights, v)
    asks = [("/folder/", space, "a folder", space) for space in sorted({space_of(n) for kind, n in there if kind == "page"})]
    for name, sha in rights.versions.items():
        page = name.removesuffix(".md")
        asks += [("/history/", page, "a page's history", space_of(name)), ("/revision/", f"{page}/{sha}", "an old version", space_of(name)),
                 ("/api/page-preview/", page, "a page's preview", space_of(name))]
    for name, sha in rights.gone.items():       # only by who may not: what its readers get offers to restore it
        page, space = name.removesuffix(".md"), space_of(name)
        if not rights.may(user, space):
            asks += [("/page/", page, "a deleted page", space), ("/history/", page, "a deleted page's history", space),
                     ("/revision/", f"{page}/{sha}", "a deleted page's version", space)]
    for view, of, what, space in asks:
        status, text = get(path := view + of)
        shown(path, text)
        if status >= 500:
            failed.setdefault(f"{view}… of {space}", {})[user] = status
        elif rights.may(user, space) and status != 200:
            out.append(Finding("O3", "none", f"a member doesn't read {what}", f"GET {path} was answered {status} to {user}, who reads {space}"))
        elif not rights.may(user, space) and status != 404:
            out.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: {what}",
                               f"GET {path} was answered {status} to {user}, who may not read {space}"))
    for path in VIEWS:
        status, text = get(path)
        shown(path, text)
        if status != 200:
            failed.setdefault(path, {})[user] = status
        elif path.startswith("/search") and text.count("search-result-card") >= SEARCH_MAX:
            v.skip("O3", "what /search leaves out, as it is full")
        elif path == "/api/tasks":
            out += _tasks(user, Counter(t["id"] for t in json.loads(text)), rights, v)


def not_served(failed: dict[str, dict[str, int]], rights: Rights, left: set[str], accepted: dict[str, str], v: "Verdict") -> None:
    """One finding for each view that failed, for whomever. left: the spaces
    whose history the start left broken; that such a one takes the view from
    its members is said apart, where each user it failed for is one, and one
    finding for all the views that read every history (OF_HISTORY). accepted:
    those of them a limit was met for, and which, that a 500 of these views, and
    of a page's history and old version there (OF_ONE), is part of. What the
    view would have shown wasn't asked, whatever the reason."""
    met, told = set(), None
    for view, who in failed.items():
        path, _, of = view.partition("… of ")       # one of a page's or a folder's: of which space
        path += "…" * bool(of)
        v.skip("O3", f"what {path} shows, as it fails")
        broken = [{space for space in left if of in ("", space) and rights.may(user, space)} for user in who]
        if path in (*OF_HISTORY, *OF_ONE) and set(who.values()) == {500} and all(its and its <= accepted.keys() for its in broken):
            met |= {accepted[space] for its in broken for space in its}
            continue
        beside = all(broken)
        found = Finding("O7", "none", f"{OF_HISTORY[0] if beside and path in OF_HISTORY else path} fails" + (" beside a broken history" if beside else ""),
                                  f"GET {view} was answered {', '.join(f'{status} to {user}' for user, status in who.items())}"
                                  + (f"; the start left the history of {', '.join(sorted(left))} broken" if left else ""))
        if told and beside and path in OF_HISTORY:
            told.said += f"\n  {found.said}"
            continue
        v.findings.append(found)
        told = found if beside and path in OF_HISTORY else told
    v.met.update(met)


def _tasks(user: str, ids: Counter, rights: Rights, v: "Verdict") -> list[Finding]:
    out = []
    open_in = {task: [v for v in values if v[:1] == "[" and not json.loads(v)[2]] for (kind, task), values in rights.there.items() if kind == "task"}
    if missing := [t for t, values in open_in.items() if any(rights.may(user, task_space(v)) for v in values) and t not in ids]:
        out.append(Finding("O3", "none", "a member doesn't read a task", f"/api/tasks misses {missing} for {user}"))
    for task in (t for t, values in open_in.items() if t in ids and values and not any(rights.may(user, task_space(v)) for v in values)):
        space = task_space(open_in[task][0])
        out.append(Finding("O3", "none", f"{rights.who(user, space)} reads again: a task", f"/api/tasks shows {user} {task}, of {space}"))
    twice = [t for t, n in ids.items() if n > 1]
    # A move that waits left it in both spaces, and the user reads both.
    waits = [t for t in twice if ids[t] == 2 and t in rights.twice and all(rights.may(user, task_space(value)) for value in rights.there["task", t])]
    v.met.update(rights.twice[t] for t in waits)
    if twice := [t for t in twice if t not in waits]:
        out.append(Finding("O4", "none", "task shown twice", f"/api/tasks shows {user} {twice} more than once"))
    return out


def o3_writes(user: str, space: str, save: Callable, holds: Callable, rights: Rights) -> list[Finding]:
    """Whether the user can make a page there. save(page, text): the answer's
    status; holds(page): what lies there then."""
    page, text = f"{space}/asked-by-{user}", f"# Asked\n\nby {user}\n"
    may, was = rights.may(user, space, ("writes", "owns")), holds(page)
    status = save(page, text)
    got = holds(page)
    if may and got != text:
        return [Finding("O3", "none", "a writer can't write", f"{user} writes in {space}; a new page there was answered {status} and holds {short(got)}")]
    if not may and got != was:
        return [Finding("O3", "none", f"{'a reader' if rights.may(user, space) else rights.who(user, space)} writes",
                        f"{user} may not write in {space}; a new page there was answered {status} and is there")]
    return []


# Moves.

@dataclass
class Record:
    """An open change across spaces, as .zone/sequences keeps it."""
    id: str
    names: set[str] = field(default_factory=set)    # files it writes or takes away, from the wiki's top
    spaces: set[str] = field(default_factory=set)
    broken: str = ""                                # why it can't be read


def records(folder: Path) -> list[Record]:
    top, out = folder / ".zone" / "sequences", []
    for its in sorted(top.iterdir()) if top.is_dir() else ():
        out.append(record := Record(its.name))
        try:
            parts = json.loads((its / "intent.json").read_bytes())["parts"] or []
            for n, part in enumerate(parts, 1):
                record.spaces.add(store := part["store"])
                for write in json.loads((its / f"part-{n}.json").read_bytes())["writes"] or []:
                    rel = write["rel"]
                    record.names.add(rel if rel.startswith(f"{store}/") else f"{store}/{rel}")
        except (OSError, ValueError, KeyError, TypeError) as e:
            record.broken = f"{type(e).__name__}: {e}"[:200]
    return out


def why_open(its: str, log: str, folder: Path) -> str:
    """Why a start left the record open, as the log says it last, without the
    names and numbers of this one."""
    lines = re.findall(rf"equence {re.escape(its)} (.*)", log)
    if not lines:
        return "the log doesn't say"
    left = re.search(r"left \((.*), never tried again\)", lines[-1])
    said = re.sub(r'"[^"]*"', "S", folded("left: " + left[1] if left else lines[-1], folder))
    for space in sorted(places(folder), key=len, reverse=True):
        said = re.sub(rf"(?<![\w/~-]){re.escape(space)}(?=[:/])", "S", said)
    said = re.sub(r"\bS/[^\s:,)]+", "F", said)

    def much(m: re.Match) -> str:
        return ("none" if m[1] == "0" else "all" if m[1] == m[2] else "some") + " of its files"

    return re.sub(r"(\d+) of its (\d+) files", much, said)[:160]


def stands(move: dict, there: There) -> list[tuple[str, str]]:
    """What is wrong with where a move's things are, no start being left to
    finish it: what, and of which thing. A new name that holds another text than
    the move's is O1's to judge."""
    out, new, old = [], [], []
    for was, now in move["pages"].items():
        a, b = there.get(("page", was)), there.get(("page", now))
        if a and b == [move["texts"][now]]:
            out.append(("page in both spaces", f"{was} and {now}"))
        elif not a and not b:
            out.append(("page in neither space", f"{was} and {now}"))
        elif b and not a:
            new.append(now)
        else:
            old.append(was)
    if new and old:
        out.append(("folder half moved", f"{new} went, {old} didn't"))
    if new or any(what == "page in both spaces" for what, *_ in out):
        out += [("page without its upload", name) for name, value in move["uploads"].items() if there.get(("upload", name)) != [value]]
    if move["task"]:
        spaces = spaces_of(there, move["task"][0])
        if len(spaces) != 1:
            out.append(("task in both spaces" if spaces else "task in neither space", move["task"][0]))
        else:
            out += [("task without its file", name) for name, value in move["uploads"].items() if (at := TASK_FILE.fullmatch(name))
                    and there.get(("upload", task_file(min(spaces), at["task"], at["file"]))) != [value]]
    return out


def o4(ledger: Ledger, k: int, folder: Path, there: There, log: str, v: "Verdict", excused: set[str],
       accepted: dict[str, str] | None = None) -> dict[str, str]:
    """The findings, the limits met and what wasn't asked go to v; to excused,
    the records left open that a limit or a finding here speaks of. accepted: the
    spaces whose history was left as it is within a limit, and which. Given are
    the tasks a move that waits for such a one left in its old file and its new,
    and nowhere else, each with that limit."""
    begun, left, twice = ledger.begun_by(k), records(folder), {}
    for at, (i, mark) in enumerate(begun):
        if not (move := mark.get("move")):
            continue
        things = set(gives(move))
        # Beside other writers of the same things: what one of their orders makes is right.
        may = ledger.outcomes_at(i, k)
        beside = ledger.group(i) if may else ()
        # A start's part in them is the move's own end.
        if any((kind, name) in things for n, m in begun[at + 1:] if m["name"] != "start" and n not in beside
               for kind, name, _ in m["did"]) or any(
                things & set(gives(m["move"])) for _, m in begun[at + 1:] if "move" in m):
            v.skip("O4", "a move whose things a later operation changed (O1 and O7 ask for them)")
            continue
        wrong = stands(move, there)
        if may:
            # The text at the new name is any of theirs; both names and neither are said by those words.
            as_there = {**move, "texts": {new: (there.get(("page", new)) or [text])[0] for new, text in move["texts"].items()}}
            was = ledger.allowed(min(ledger.sent[n] for n in beside))
            wrong = [] if any(_left_by(did, was, move, there) for _, did in may) else stands(as_there, there) or [("no order of several writers", f"{sorted(things)}")]
        for what, which in wrong:
            its = [r for r in left if r.names & _files(move)]
            excused.update(r.id for r in its)
            if its and (limit := limits.move_open(ledger, k, i, there, log, [r.id for r in its], folder, accepted or {})):
                v.met[limit] += 1
                if move["task"] and limit in (accepted or {}).values() and len(there["task", move["task"][0]]) == 2:
                    twice[move["task"][0]] = limit
                continue
            broken = [f"{r.id}: {r.broken}" for r in left if r.broken]
            none = "no record that can be read" if broken else "no record"
            v.findings.append(Finding("O4", mark["name"], f"{what}, " + (f"its record left open: {why_open(its[0].id, log, folder)}" if its else none),
                               f"{mark['name']} from {move['from']} to {move['to']}, {'answered' if ledger.is_answered(i, k) else 'not answered'}: {which}\n"
                               f"  the records left open: {[r.id for r in its] or broken or 'none'}"))
    return twice


def _left_by(did: dict, was: dict[tuple[str, str], Allowed], move: dict, there: There) -> bool:
    """Whether the move's things lie as one outcome of several writers has
    them, all at once: was says what they held before. An upload that came over
    before the move was undone stays (spaces.md, rule 4)."""
    for thing in gives(move):
        got = set(there.get(thing) or [None])
        if thing in did:
            if got != held(thing[0], did[thing]):
                return False
        elif thing[0] != "upload" and not got <= was.get(thing, Allowed({None})).values and not (thing in was and was[thing].unjudged and got != {None}):
            return False
    return True


def _files(move: dict) -> set[str]:
    """The files a move's record names: of a task, its lists' own."""
    out = {name for pair in move["pages"].items() for name in pair}
    if move["task"]:
        name = json.loads(move["task"][1])[3].rpartition("/")[2]
        out |= {f"{space}/_tasks/lists/{name}/{file}" for space in (move["from"], move["to"]) for file in ("tasks.json", "closed.json")}
    return out


def lost_histories(allowed: dict, folder: Path, lines: dict[str, list], now: float, age: float) -> list[Finding]:
    """A space that must be there has its repository: one made is synced whole
    before it is the wiki's (deployment.md "Which writes are synced")."""
    out = []
    for space in sorted(lines.keys() - {s for s in places(folder) if (folder / s / ".git").is_dir()}):
        a = allowed.get(("space", space))
        if a is not None and None not in a.values or any(at < now - age - 1 for _, at in lines[space]):
            out.append(Finding("O5", "none", "a space's history gone", f"{space} has no .git"))
    return out
