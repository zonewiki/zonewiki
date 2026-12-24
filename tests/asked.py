"""Many probes asked of one wiki, for a test that asks a whole table of them
(ask_all): each finds the wiki as the first one did, and each that failed
is named. What the wiki is, who asks and what no probe may change, the
test's module says in an AskedWiki of its own."""

import os
from contextlib import contextmanager
from urllib.parse import urlsplit

import pytest

from tests.conftest import HOST, fresh_wiki
from tests.goserver import GoClient


# What no probe is held to: what Zonewiki counts and works out from the
# pages, which any request may write, and the mark that the task files are
# checked (with its temp file), which the server's timer writes seconds
# after a task commit, whatever is asked.
NOT_A_PROBES = (".zone/usage/", ".zone/index/", ".zone/tasks-checked", ".zone/.tasks-checked.tmp-")

# How a probe fails: pytest.skip and pytest.fail raise no Exception, and
# would end the test with what failed before them unsaid.
FAILURES = (Exception, pytest.skip.Exception, pytest.fail.Exception)


def wiki_files(wiki):
    """Every file of the wiki but NOT_A_PROBES, and of each repository that
    it is there (its HEAD) and its last commit."""
    files = {p.relative_to(wiki).as_posix(): p for p in wiki.rglob("*") if p.is_file()}
    return {rel: p.read_bytes() for rel, p in files.items() if not rel.startswith(NOT_A_PROBES)
            and (".git" not in rel.split("/") or "/.git/refs/heads/" in rel or rel.endswith("/.git/HEAD"))}


def check_asked(resp):
    """The answer is one to who asks, and to what they ask: no limit's, not
    sent to sign in, nor the login page a client that follows came to."""
    assert resp.status_code != 429, "refused by a limit, not as who asks"
    sent_to = resp.headers["Location"] if 300 <= resp.status_code < 400 and "Location" in resp.headers else ""
    assert "/login" not in (urlsplit(sent_to).path, resp.request.path), "not signed in"


class AskedWiki:
    """A wiki that probes are asked of one after the other, client signed in
    as who asks, and what it held before the first of them."""

    def __init__(self, client, wiki):
        self.client, self.wiki, self.cookies = client, wiki, dict(client.cookies)
        self.kept_first, self.files = self.kept(), wiki_files(wiki)

    def kept(self):
        """What a probe leaves as it was, by name."""
        raise NotImplementedError

    def as_built(self):
        """Every file of it is as it was before the first probe."""
        return wiki_files(self.wiki) == self.files

    def check_targets(self):
        """What the probes are aimed at is still there: asked of a wiki that
        is done with, so it may sign in as another."""
        raise NotImplementedError

    def check_unchanged(self, said):
        """The last probe, answered with said, changed nothing it may not."""
        now, first, none = self.kept(), self.kept_first, object()    # none: not None, a repository's without a commit
        changed = sorted(k for k in now.keys() | first.keys() if now.get(k, none) != first.get(k, none))
        assert not changed, f"changed {changed}: {said}"

    def as_signed_in(self):
        """The client with the cookies of the sign-in alone: no space or
        view opened by a probe before."""
        self.client.cookies = dict(self.cookies)
        return self.client

    def open(self, method, path, kwargs):
        """The answer to a route's probe, asked as_signed_in."""
        resp = self.as_signed_in().open(path, method=method, headers=HOST, **{k: v() if callable(v) else v for k, v in kwargs.items()})
        check_asked(resp)
        return resp


@contextmanager
def _served(new_wiki, path):
    """new_wiki's AskedWiki, made at path, on a server of its own."""
    with pytest.MonkeyPatch.context() as patch, GoClient(path.with_suffix(".log")) as client:
        fresh_wiki(patch, path)
        client.live.ensure()
        yield new_wiki(client, path, patch)


def ask_all(probes, new_wiki, tmp_path, probe_one, may_change=False):
    """Asks every probe (its name, and probe_one's arguments after the
    wiki), one after the other, and fails naming each that failed. Each
    finds the wiki as the first did: after one that changed a file of it,
    also one it may (a list of the asker's own by the name the next probe
    aims at), the rest are asked of a new wiki (new_wiki(client, path,
    monkeypatch), an AskedWiki). One that changed what it may not has
    failed, also where probe_one only reads the answer, unless may_change.
    A wiki done with still has what its probes were aimed at
    (check_targets). Where a new wiki can't be made, those not asked are
    counted beside those that failed. With ZONE_PROBE set, only the probes
    whose name has its text in it are asked."""
    only = os.environ.get("ZONE_PROBE", "")
    failed, probes, wikis = [], [probe for probe in probes if only in probe[0]], 0
    assert probes, "no probe to ask" + (f" with {only!r} in its name (ZONE_PROBE)" if only else "")

    def noted(name, e):
        failed.append(f"{name}: {type(e).__name__}: {' '.join([str(e), *getattr(e, '__notes__', ())])[:2000]}")

    def holds(name, check, *args):
        """What check gives, and the error it fails with, noted, or None."""
        try:
            return check(*args), None
        except FAILURES as e:
            noted(name, e)
            return None, e

    def check_done_with(at, as_built):
        if as_built or at.kept() == at.kept_first:      # else its last probe changed that: it failed, or may
            at.check_targets()

    def ask_until_changed(at):
        as_built = True
        while probes and as_built:
            name, probe = probes.pop(0)
            _, error = holds(name, probe_one, at, *probe)
            as_built, _ = holds(name, at.as_built)      # None, as changed, where a file went while it was read
            if not (error or as_built or may_change):
                holds(name, at.check_unchanged, "though its answer is right")
            as_built = as_built and (error is None or isinstance(error, AssertionError))    # else the server may be gone
        holds(f"{name}, the last asked of its wiki", check_done_with, at, as_built)

    while probes:
        wikis += 1
        try:
            with _served(new_wiki, tmp_path / f"wiki{wikis}") as at:
                ask_until_changed(at)
        except FAILURES as e:
            noted(f"wiki {wikis}, with {len(probes)} probes not asked", e)
            break
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)
