"""zonewiki space adopt --dry-run through the binary (design-8): on a
wiki in format 4 of its own (a temporary folder, no server), a folder
holding a git repository Zonewiki didn't make is checked, staged and
reported, and left as it was. Nothing the folder's repository names
(its hooks, its config's commands) ever runs, and --json says the
report's counts in one object."""

import json
import os
import subprocess

from tests import settings
from tests.goserver import binary


def adopt_git(folder, *args):
    subprocess.run(["git", "-c", "user.name=T", "-c", "user.email=t@x", *args], cwd=folder, capture_output=True,
                   text=True, check=True, env=settings.GIT_ENV)


def adopt_wiki(tmp_path, files):
    """A stopped wiki in format 4 at tmp_path/wiki whose folder dev is a
    repository git made, on main, with files (rel: text) in one commit:
    the wiki's folder and dev's."""
    wiki = tmp_path / "wiki"
    for rel, text in {".zone-format": "4\n", ".zone/spaces/main": "", **{f"dev/{r}": t for r, t in files.items()}}.items():
        (wiki / rel).parent.mkdir(parents=True, exist_ok=True)
        (wiki / rel).write_text(text)
    dev = wiki / "dev"
    adopt_git(dev, "init", "-q", "-b", "main")
    adopt_git(dev, "add", "-A")
    adopt_git(dev, "commit", "-q", "-m", "one")
    return wiki, dev


def adopt_cmd(wiki, *args):
    """zonewiki space adopt with args on the wiki at wiki: its exit,
    stdout and stderr."""
    base = {k: v for k, v in os.environ.items() if not k.startswith("ZONE_")}
    r = subprocess.run([str(binary()), "space", "adopt", *args], env={**base, "ZONE_DATA": str(wiki)},
                       capture_output=True, text=True, timeout=120)
    return r.returncode, r.stdout, r.stderr


def adopt_marker_script(marks, name):
    """A shell script that writes the file name in marks where it runs."""
    return f"#!/bin/sh\ntouch '{marks / name}'\ncat >/dev/null 2>&1 || true\n"


def test_dry_run_runs_no_folder_config(tmp_path):
    """The folder's hooks (in .git/hooks, which A1 doesn't read) never run
    in a dry run that passes; a config naming a hooks folder, an
    fsmonitor, a filter and an include, each writing a marker, is refused
    (exit 3) and runs nothing either."""
    marks = tmp_path / "marks"
    marks.mkdir()
    wiki, dev = adopt_wiki(tmp_path, {"page.md": "# A page\n"})
    hooks = dev / ".git" / "hooks"
    for hook in ("pre-commit", "post-commit", "post-checkout", "reference-transaction", "pre-auto-gc", "post-index-change"):
        (hooks / hook).write_text(adopt_marker_script(marks, hook))
        (hooks / hook).chmod(0o755)
    code, out, err = adopt_cmd(wiki, "dev", "--dry-run")
    assert code == 0, (out, err)
    assert not list(marks.iterdir())

    script = tmp_path / "mark.sh"
    script.write_text(adopt_marker_script(marks, "config"))
    script.chmod(0o755)
    include = tmp_path / "included"
    include.write_text(f"[core]\n\tfsmonitor = {script}\n")
    with open(dev / ".git" / "config", "a") as config:
        config.write(f"[core]\n\tfsmonitor = {script}\n\thooksPath = {hooks}\n[filter \"x\"]\n\tclean = {script}\n\tsmudge = {script}\n"
                     f"[include]\n\tpath = {include}\n")
    (dev / ".gitattributes").write_text("*.md filter=x\n")
    code, out, err = adopt_cmd(wiki, "dev", "--dry-run")
    assert code == 3, (out, err)
    assert "refused: config:" in err
    assert not list(marks.iterdir())
    assert not (wiki / ".zone" / "adopt.json").exists()


def test_dry_run_json(tmp_path):
    """--dry-run --json writes one object on stdout: the result, the key
    and branch, and the report's counts (commits, people: authors and
    committers, files, pages, files gone, unshown paths named, "/"-led
    links and their pages); the folder is left as it was."""
    wiki, dev = adopt_wiki(tmp_path, {"page.md": "[[/notes/a]] and [b](/x)\n", "old.md": "o\n", ".github/w.yml": "on: push\n"})
    adopt_git(dev, "rm", "-q", "old.md")
    adopt_git(dev, "-c", "user.name=Anna", "-c", "user.email=anna@x", "commit", "-q", "-m", "two")
    before = {p: (p.stat().st_mtime_ns, p.read_bytes() if p.is_file() else None) for p in dev.rglob("*")}
    code, out, err = adopt_cmd(wiki, "dev", "--dry-run", "--json")
    assert code == 0, (out, err)
    assert out.count("\n") == 1
    s = json.loads(out)
    assert {k: s[k] for k in ("result", "key", "branch", "commits", "people", "files", "pages", "gone", "unshown",
                              "unshown_paths", "links_absolute", "link_pages", "link_pages_named")} == {
        "result": "dry-run", "key": "dev", "branch": "main", "commits": 2, "people": 2, "files": 2, "pages": 1, "gone": 1,
        "unshown": 1, "unshown_paths": [".github/w.yml"], "links_absolute": 2, "link_pages": 1, "link_pages_named": ["page"]}
    assert before == {p: (p.stat().st_mtime_ns, p.read_bytes() if p.is_file() else None) for p in dev.rglob("*")}
    assert not (wiki / ".zone" / "adopt").exists()
