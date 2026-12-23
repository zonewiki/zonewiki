"""Many probes asked of one wiki, for a test that asks a whole table of them
(ask_all): each finds the wiki as the first one did, and each that failed
is named. What the wiki is, who asks and what no probe may change, the
test's module says in an AskedWiki of its own."""

from contextlib import contextmanager

import pytest

from tests.conftest import HOST, fresh_wiki
from tests.goserver import GoClient


def wiki_files(wiki):
    """Every file of the wiki and each repository's last commit, but what
    Zonewiki counts (usage/) and works out from the pages (index/), which
    any request may write."""
    files = {p.relative_to(wiki).as_posix(): p for p in wiki.rglob("*") if p.is_file()}
    return {rel: p.read_bytes() for rel, p in files.items() if not rel.startswith((".zone/usage/", ".zone/index/"))
            and (".git" not in rel.split("/") or "/.git/refs/heads/" in rel)}


def check_asked(resp):
    """The answer is one to who asks, and to what they ask."""
    assert resp.status_code != 429, "refused by a limit, not as who asks"
    assert resp.status_code != 302 or "/login" not in resp.headers["Location"], "not signed in"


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
        now = self.kept()
        changed = sorted(k for k in now.keys() | self.kept_first.keys() if now.get(k) != self.kept_first.get(k))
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
    counted beside those that failed."""
    failed, probes, wikis = [], list(probes), 0
    assert probes, "no probe to ask"

    def noted(name, e):
        failed.append(f"{name}: {type(e).__name__}: {' '.join([str(e), *getattr(e, '__notes__', ())])[:2000]}")

    def holds(name, check, *args):
        """The error check fails with, noted, or None."""
        try:
            check(*args)
        except Exception as e:
            noted(name, e)
            return e

    def ask_until_changed(at):
        as_built = True
        while probes and as_built:
            name, probe = probes.pop(0)
            error = holds(name, probe_one, at, *probe)
            as_built = at.as_built()
            if not (error or as_built or may_change):
                holds(name, at.check_unchanged, "though its answer is right")
            as_built = as_built and (error is None or isinstance(error, AssertionError))    # else the server may be gone
        if as_built or at.kept() == at.kept_first:      # else its last probe changed that: it failed, or may
            holds(f"{name}, the last asked of its wiki", at.check_targets)

    while probes:
        wikis += 1
        try:
            with _served(new_wiki, tmp_path / f"wiki{wikis}") as at:
                ask_until_changed(at)
        except Exception as e:
            noted(f"wiki {wikis}, with {len(probes)} probes not asked", e)
            break
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)
