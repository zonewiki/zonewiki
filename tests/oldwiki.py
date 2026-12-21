"""A wiki as an earlier Zonewiki left it, for the tests of what this one
does with such a folder (The start's refusals and The switch to format 4
in docs/spec/deployment.md): one repository at the wiki's top, its format
in .zone-format, a space's pages in spaces/<name>/, a user's in
spaces/~/<user>/. No server of this release makes one or serves it, so it
is written here, by hand; tests of it spell its paths out (tests/layout.py
is format 4's)."""

import subprocess
from pathlib import Path

from tests import settings


def old_wiki_git(wiki, *args) -> str:
    """git in the old wiki's one repository, at its top (or in the folder given)."""
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout.strip()


def old_wiki(monkeypatch, path: Path, files: dict[str, str], fmt: str | None = "3") -> Path:
    """A stopped wiki at path, which holds nothing before, that the tests'
    settings point at from here on: files by their paths and .zone-format
    saying fmt (None: from before that file) committed, .zone/ (kept out of
    the history, as Zonewiki's exclude rules do) with the session key every
    wiki that ran has. Its settings file is the test's to write
    (goserver.write_config)."""
    path.mkdir(parents=True, exist_ok=True)
    assert not list(path.iterdir()), f"{path} holds something: an old wiki is made in a folder of its own"
    monkeypatch.setattr(settings, "ZONE_DATA", path)
    monkeypatch.setattr(settings, "GIT_REMOTE", "")
    monkeypatch.setattr(settings, "GIT_ENABLED", True)
    for rel, text in ({**files, ".zone-format": f"{fmt}\n"} if fmt else files).items():
        (path / rel).parent.mkdir(parents=True, exist_ok=True)
        (path / rel).write_text(text, encoding="utf-8")
    (path / ".zone").mkdir()
    (path / ".zone/secret_key").write_text("0" * 64)
    (path / ".zone/secret_key").chmod(0o600)
    old_wiki_git(path, "init", "-q")
    old_wiki_git(path, "config", "user.email", "zonewiki@localhost")
    old_wiki_git(path, "config", "user.name", "Zonewiki")
    (path / ".git/info").mkdir(exist_ok=True)
    with open(path / ".git/info/exclude", "a", encoding="utf-8") as f:
        f.write("/.zone/*\n.*.tmp-[0-9]*\n")
    old_wiki_git(path, "add", "-A")
    old_wiki_git(path, "commit", "-q", "-m", "An earlier wiki")
    return path


def old_wiki_files(root: Path) -> dict[str, bytes]:
    """Every file under root by its path, its bytes, outside git's folders
    and without the locks a run takes (.zone/*.lock)."""
    return {p.relative_to(root).as_posix(): p.read_bytes() for p in root.rglob("*")
            if p.is_file() and ".git" not in p.relative_to(root).parts and not p.name.endswith(".lock")}
