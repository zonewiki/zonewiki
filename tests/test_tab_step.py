"""The step to format 3 at a start (docs/spec/deployment.md, The data
format; docs/spec/tasks.md, The step to one set of tabs a source): a wiki
of format 2 whose registries and pages still say labels=, limit=,
view=today and mine=1, and a list called all, started again."""

import json
import re
import subprocess

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, write_page
from tests.goserver import GoServer, LiveServer, _flags, _settings

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")


def tab_step_git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


def tab_step_old_wiki(wiki):
    """The wiki at wiki, stopped, turned back to format 2: the shared
    registry with a list called all, #shop of labels and a limit opening
    on today, All tasks of labels and no all_tabs; TEST_USER's with My
    tasks' labels and no mine_tabs; a page of old embeds. Committed."""
    LiveServer.stop_on(str(wiki))
    (wiki / ".zone-format").write_text("2\n")
    shared = wiki / layout.lists_file()
    shared.write_text(json.dumps({
        "lists": [{"name": "all"}, {"name": "shop", "labels": "Buy,Now", "limit": "3", "view": "today"}],
        "all": {"labels": "Everything,Doing", "view": "today"}}, indent=2) + "\n")
    own = wiki / layout.lists_file(layout.own(settings.TEST_USER))
    own.parent.mkdir(parents=True, exist_ok=True)
    own.write_text(json.dumps({"lists": [], "mine": {"labels": "Mine,Soon", "limit": "2"}}, indent=2) + "\n")
    write_page(wiki, "main/plans", "# Plans\n\n[[tasks: mine=1 labels=Me,Doing limit=4]]\n\n"
                              "[[tasks: list=shop view=today]]\n\n[[tasks: tag=x]]\n\n`[[tasks: mine=1]]`\n")
    tab_step_git(wiki, "add", "-A")
    tab_step_git(wiki, "commit", "-qm", "Before format 3")


def tab_step_start(tmp_path_factory, name="start"):
    """A start of Zonewiki on the wiki, and its stop: its log's text."""
    log = tmp_path_factory.mktemp("go") / f"{name}.log"
    GoServer(_settings(), log, flags=_flags()).stop()
    return log.read_text()


def test_a_start_steps_a_wiki_to_format_three_once(git_wiki_dir, tmp_path_factory, client):
    wiki = git_wiki_dir
    tab_step_old_wiki(wiki)
    head = tab_step_git(wiki, "rev-parse", "HEAD")
    tab_step_start(tmp_path_factory)
    assert (wiki / ".zone-format").read_text() == "3\n"
    shared = json.loads((wiki / layout.lists_file()).read_text())
    lists = {l["name"]: l for l in shared["lists"]}
    assert set(lists) == {"all-list", "shop"}, lists   # all is a kept name now
    assert lists["shop"]["tabs"] == [{"name": "Buy", "open": "1", "limit": "3"},
                                     {"name": "Now", "filter": "by:today", "limit": "3"}]
    assert lists["shop"]["view"] == "Now" and "labels" not in lists["shop"] and "limit" not in lists["shop"]
    assert shared["all_tabs"] == [{"name": "Everything", "open": "1"}, {"name": "Doing", "filter": "by:today"}]
    assert shared["all"] == {"view": "Doing"}
    own = json.loads((wiki / layout.lists_file(layout.own(settings.TEST_USER))).read_text())
    assert own["mine_tabs"] == [{"name": "Mine", "open": "1", "limit": "2"},
                                {"name": "Soon", "filter": "by:today", "limit": "2"}]
    assert own["mine"] == {"view": "Soon"}
    assert (wiki / "plans.md").read_text() == (
        "# Plans\n\n[[tasks: list=mine]]\n\n[[tasks: list=shop view=Now]]\n\n"
        "[[tasks: tag=x view=Doing]]\n\n`[[tasks: mine=1]]`\n")
    assert tab_step_git(wiki, "status", "--porcelain").strip() == ""
    stepped = tab_step_git(wiki, "log", "--format=%an %s", f"{head.strip()}..HEAD").splitlines()
    assert stepped and all(line.startswith("Zonewiki ") for line in stepped), stepped

    # What the server shows of it: #shop's tabs, opening on Now.
    page = client.get("/tasks?list=shop", headers=HOST).get_data(as_text=True)
    assert re.findall(r'<button type="button" role="tab" [^>]*>([^<]*)</button>', page) == ["Buy", "Now"]
    assert 'data-source-view="Now"' in page or 'data-init-view="Now"' in page

    # A second start changes nothing: no commit, the same files.
    head = tab_step_git(wiki, "rev-parse", "HEAD")
    LiveServer.stop_on(str(wiki))
    tab_step_start(tmp_path_factory, "again")
    assert tab_step_git(wiki, "rev-parse", "HEAD") == head
    assert tab_step_git(wiki, "status", "--porcelain").strip() == ""


def test_an_unreadable_registry_stops_the_start(git_wiki_dir, tmp_path_factory):
    """A registry the step can't read stops Zonewiki before anything is
    written (never "nothing there, go ahead"): the format stays 2, the
    pages as they were, and the log names the file."""
    wiki = git_wiki_dir
    tab_step_old_wiki(wiki)
    (wiki / layout.lists_file(layout.own(settings.TEST_USER))).write_text('{"lists": [\n')
    tab_step_git(wiki, "commit", "-qam", "Broken by hand")
    head = tab_step_git(wiki, "rev-parse", "HEAD")
    log = tmp_path_factory.mktemp("go") / "stopped.log"
    with pytest.raises(RuntimeError):
        GoServer(_settings(), log, flags=_flags())
    assert layout.lists_file(layout.own(settings.TEST_USER)) in log.read_text()
    assert tab_step_git(wiki, "rev-parse", "HEAD") == head
    assert (wiki / ".zone-format").read_text() == "2\n"
    assert "mine=1" in (wiki / "plans.md").read_text()
