"""ask_all (tests/asked.py), on folders without a server: what it names
when probes fail, and when it asks the rest of a new wiki."""

from contextlib import contextmanager
from types import SimpleNamespace

import pytest

from tests import asked


class Folder(asked.AskedWiki):
    """A wiki of two files: hers, which no probe may change, and own."""

    def __init__(self, path):
        (path / "main").mkdir(parents=True)
        for name in ("hers", "own"):
            (path / "main" / name).write_text("as built")
        super().__init__(SimpleNamespace(cookies={}), path)

    def kept(self):
        return {"hers": (self.wiki / "main/hers").read_text()}

    def check_targets(self):
        assert (self.wiki / "main/hers").exists() and not (self.wiki / "main/lost").exists(), "hers is lost"


@pytest.fixture()
def ask(tmp_path, monkeypatch):
    """Asks probes, each a function of the wiki, of Folders; the first
    wikis of them can be made. Gives the names of the wikis asked, and what
    ask_all failed with ("": it passed)."""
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


def test_a_probe_may_change_it_where_the_test_says_so(ask):
    assert ask(writes("hers"), reads, may_change=True) == (["wiki1", "wiki2"], "")


def test_a_wiki_done_with_is_looked_at_for_what_was_aimed_at(ask):
    wikis, said = ask(reads, writes("lost"))
    assert "probe 1, the last asked of its wiki: AssertionError: hers is lost" in said


def test_no_probes_are_no_pass(ask):
    assert "no probe to ask" in ask()[1]
