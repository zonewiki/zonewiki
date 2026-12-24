"""ask_all (tests/asked.py), on folders without a server: what it names
when probes fail, and when it asks the rest of a new wiki."""

import re
from contextlib import contextmanager, nullcontext
from types import SimpleNamespace

import pytest

from tests import asked


class Folder(asked.AskedWiki):
    """A wiki of two files, hers, which no probe may change, and own, and
    of a repository without a commit, empty."""

    def __init__(self, path):
        (path / "main").mkdir(parents=True)
        for name in ("hers", "own"):
            (path / "main" / name).write_text("as built")
        new_repository("empty")(path / "main")
        super().__init__(SimpleNamespace(cookies={}), path)

    def kept(self):
        repos = (self.wiki / "main").glob("*/.git/HEAD")
        return {"hers": (self.wiki / "main/hers").read_text(), **{f"HEAD of {head.parts[-3]}": None for head in repos}}

    def check_targets(self):
        assert (self.wiki / "main/hers").exists() and not (self.wiki / "main/lost").exists(), "hers is lost"


@pytest.fixture()
def ask(tmp_path, monkeypatch):
    """Asks probes, each a function of the wiki, of Folders; the first
    wikis of them can be made. Gives the names of the wikis asked, and what
    ask_all failed with ("": it passed)."""
    monkeypatch.delenv("ZONE_PROBE", raising=False)     # this run's own

    @contextmanager
    def served(new_wiki, path):
        yield new_wiki(path)
    monkeypatch.setattr(asked, "_served", served)

    def run(*probes, wikis=9, **how):
        asked_of = []

        def new_wiki(path):
            assert path.name <= f"wiki{wikis}", "no more wikis"
            return Folder(path)

        def one(at, probe):
            asked_of.append(at.wiki.name)
            probe(at.wiki / "main")
        try:
            asked.ask_all([(f"probe {i}", (p,)) for i, p in enumerate(probes)], new_wiki, tmp_path, one, **how)
        except AssertionError as e:
            return asked_of, str(e)
        return asked_of, ""
    return run


def reads(main):
    assert (main / "own").read_text() == "as built"


def writes(name):
    return lambda main: (main / name).write_text("changed")


def new_repository(name):
    """Makes one without a commit, as git init does."""
    def make(main):
        (main / name / ".git").mkdir(parents=True)
        (main / name / ".git/HEAD").write_text("ref: refs/heads/main\n")
    return make


def fails(main):
    raise AssertionError("it answered")


def test_each_probe_finds_the_wiki_as_built(ask):
    assert ask(reads, reads, writes("own"), reads) == (["wiki1"] * 3 + ["wiki2"], "")


def test_the_rest_are_asked_after_one_that_failed(ask):
    wikis, said = ask(reads, fails, reads)
    assert wikis == ["wiki1"] * 3 and said.startswith("1 failed:\nprobe 1: AssertionError: it answered")


def test_failures_are_named_where_a_later_wiki_cant_be_made(ask):
    wikis, said = ask(fails, writes("own"), reads, reads, wikis=1)
    assert wikis == ["wiki1"] * 2
    assert "probe 0: AssertionError: it answered" in said and "wiki 2, with 2 probes not asked: AssertionError: no more wikis" in said


def test_a_probe_that_changed_what_it_may_not_is_named(ask):
    """Though its own check, a read's, looks at the answer alone."""
    wikis, said = ask(writes("hers"), reads)
    assert wikis == ["wiki1", "wiki2"] and said.startswith("1 failed:\nprobe 0: AssertionError: changed ['hers']")


@pytest.mark.parametrize(("probe", "repo"), [
    (new_repository("new"), "new"), (lambda main: (main / "empty/.git/HEAD").unlink(), "empty")], ids=["new", "gone"])
def test_a_repository_without_a_commit_is_named(ask, probe, repo):
    """One made, and one gone: neither has a commit to compare."""
    wikis, said = ask(probe, reads)
    assert wikis == ["wiki1", "wiki2"] and said.startswith(f"1 failed:\nprobe 0: AssertionError: changed ['HEAD of {repo}']")


@pytest.mark.parametrize("ends", [pytest.skip, pytest.fail])
def test_a_probe_that_skips_or_fails_the_test_is_named(ask, ends):
    """It ends neither the test nor what was noted before it."""
    wikis, said = ask(fails, lambda main: ends("inside a probe"), reads)
    assert wikis == ["wiki1", "wiki1", "wiki2"] and said.startswith("2 failed:\nprobe 0: AssertionError: it answered")
    assert re.search(r"^probe 1: (Skipped|Failed): inside a probe$", said, re.M), said


def test_a_probe_after_which_a_file_goes_while_read_is_named(ask, monkeypatch):
    """A file listed and then gone says who was asked last; the wiki counts
    as changed."""
    real, calls = asked.wiki_files, []

    def read(wiki):
        calls.append(wiki)
        if len(calls) == 2:     # after the first probe
            raise FileNotFoundError("gone while read")
        return real(wiki)
    monkeypatch.setattr(asked, "wiki_files", read)
    wikis, said = ask(reads, reads)
    assert wikis == ["wiki1", "wiki2"] and said == "1 failed:\nprobe 0: FileNotFoundError: gone while read"


@pytest.mark.parametrize("name", ["tasks-checked", ".tasks-checked.tmp-17"])
def test_what_the_servers_timer_writes_is_no_change(ask, name):
    def timer(main):
        (main.parent / ".zone").mkdir()
        (main.parent / ".zone" / name).write_text("2 users=true head=abc\n")
    assert ask(timer, reads) == (["wiki1"] * 2, "")


def test_a_probe_is_asked_alone_by_its_name(ask, monkeypatch):
    monkeypatch.setenv("ZONE_PROBE", "probe 1")
    assert ask(fails, reads, fails) == (["wiki1"], "")
    monkeypatch.setenv("ZONE_PROBE", "probe 7")
    assert "no probe to ask" in ask(reads)[1]


@pytest.mark.parametrize(("status", "path", "location", "ok"), [
    (200, "/tasks", None, True), (302, "/tasks", "/page/login", True), (429, "/tasks", None, False),
    (302, "/tasks", "/login?next=%2Ftasks", False), (303, "/tasks", "/login", False),
    (200, "/login", None, False)], ids=["answered", "sent on", "limited", "sent to sign in", "sent to sign in by 303", "followed there"])
def test_an_answer_to_no_one_signed_in_is_refused(status, path, location, ok):
    resp = SimpleNamespace(status_code=status, headers={"Location": location} if location else {}, request=SimpleNamespace(path=path))
    with nullcontext() if ok else pytest.raises(AssertionError):
        asked.check_asked(resp)


def test_a_probe_may_change_it_where_the_test_says_so(ask):
    assert ask(writes("hers"), reads, may_change=True) == (["wiki1", "wiki2"], "")


def test_a_wiki_done_with_is_looked_at_for_what_was_aimed_at(ask):
    wikis, said = ask(reads, writes("lost"))
    assert "probe 1, the last asked of its wiki: AssertionError: hers is lost" in said


def test_no_probes_are_no_pass(ask):
    assert "no probe to ask" in ask()[1]
