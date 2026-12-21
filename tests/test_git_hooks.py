"""What a wiki's repository names for git to run never runs from Zonewiki:
a hook a host put into .git/hooks (a post-commit push), or a core.fsmonitor
command (package gitrepo's environment: core.hooksPath=/dev/null,
core.fsmonitor=false)."""

from tests.conftest import HOST
from tests.test_git import commit_messages, git, save


def test_saved_page_runs_no_hook(client, wiki_dir, tmp_path):
    """A page saved: its commit is made, and neither the repository's
    post-commit and pre-commit hooks nor its fsmonitor command left a mark;
    a plain git's commit and status in the same folder leave them."""
    marks = tmp_path / "marks"
    marks.mkdir()
    hooks = wiki_dir / "main" / ".git" / "hooks"
    hooks.mkdir(exist_ok=True)
    for name in ("pre-commit", "post-commit", "reference-transaction"):
        (hooks / name).write_text(f"#!/bin/sh\ntouch '{marks / name}'\n")
        (hooks / name).chmod(0o755)
    git(wiki_dir, "config", "core.fsmonitor", f"touch '{marks / 'fsmonitor'}'; false")
    before = len(commit_messages(wiki_dir))
    assert save(client, "main/garden", "# Garden\n\nBeds.\n").status_code in (302, 303)
    assert len(commit_messages(wiki_dir)) == before + 1
    assert sorted(p.name for p in marks.iterdir()) == []
    git(wiki_dir, "commit", "-q", "--allow-empty", "-m", "Plain")  # the tests' git: hooks on
    git(wiki_dir, "status")
    assert sorted(p.name for p in marks.iterdir()) == ["fsmonitor", "post-commit", "pre-commit", "reference-transaction"]
