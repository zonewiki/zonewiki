"""The browser tests measure one way.

A browser test that asks where an element is does it with box_of(…) from
tests/e2e/conftest.py, which first waits until the page stands still (its
requests answered and drawn, fonts in, transitions done) and never hands
back None. Playwright's own locator.bounding_box() measures at once: a list
drawn again by a late answer replaced the card between finding and
measuring it, and the test failed now and then on a busy machine ('NoneType'
object is not subscriptable). Nothing in a test says so when it is written,
so this reads the sources.
"""

import re
import subprocess
import sys
from pathlib import Path

import pytest

E2E = Path(__file__).resolve().parent / "e2e"


def test_browser_tests_measure_with_box_of():
    raw = [f"{path.name}:{n}: {line.strip()}"
           for path in sorted(E2E.glob("*.py"))
           for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1)
           if re.search(r"\.bounding_box\s*\(", line)]
    # The one in box_of itself.
    assert len(raw) == 1 and raw[0].startswith("conftest.py:"), (
        "measure with box_of(locator) from conftest.py, not locator.bounding_box() "
        "(box_of(locator, moving=True) to measure while something moves):\n" + "\n".join(raw))


# The fields' ids, whole (not task-edit-comments, task-edit-comment-list).
FIELD_IDS = re.compile(r"(?<![\w-])(editor-textarea|task-edit-desc|task-edit-comment)(?![\w-])")
# Where a test may name one all the same: a label that points at a field
# (for=…) is the label, and these lines want the id itself.
FIELD_IDS_ALLOWED = {
    # The dialog's tab stops, read as the focused elements' ids.
    ("test_tasks.py", 'fields = ["task-edit-title", "task-edit-desc", '),
    # The visual editor's own tests: the textarea behind it (hidden, kept
    # in step, shown by a fallback) is what they check.
    ("test_visual_editor.py", 'locator("#editor-textarea")'),
}


def test_browser_tests_reach_the_markdown_fields_through_the_driver():
    """The page editor, a task's notes and its comment field are textareas
    now; a visual editor surface is to take their place, and the same
    tests are to run against both. So a test asks editor_driver for the
    field (page_editor, task_notes, task_comment) and doesn't name the
    textarea's id in any form: a selector (#…, [id=…]), a script
    (getElementById), a bare string."""
    files = sorted(E2E.glob("*.py"))
    # Nothing found to read is no pass.
    assert E2E / "editor_driver.py" in files and len(files) > 2, files
    raw = [f"{path.name}:{n}: {line.strip()}"
           for path in files if path.name != "editor_driver.py"
           for n, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1)
           if FIELD_IDS.search(re.sub(r"for=[\w-]+", "", line))
           and not any(path.name == f and part in line for f, part in FIELD_IDS_ALLOWED)]
    assert not raw, (
        "reach the markdown fields through tests/e2e/editor_driver.py (page_editor(page), "
        "task_notes(modal), task_comment(modal); .locator for the element itself):\n" + "\n".join(raw))


def test_a_workers_port_is_its_own_and_never_one_for_port_0(monkeypatch):
    """Each worker's browser tests start and stop their servers on one port
    (session_port): free between two tests, so one the kernel hands out
    for port 0 could be taken meanwhile, by a server of another test or
    worker or by Chromium, and every test the worker had left failed (two
    workers' 512 tests, once). It lies below Linux's ephemeral range, in a
    block of the worker's own."""
    import socket

    from tests.goserver import session_port
    low = int(Path("/proc/sys/net/ipv4/ip_local_port_range").read_text().split()[0])
    ports = {}
    for worker in ("gw0", "gw1", "gw7"):
        monkeypatch.setenv("PYTEST_XDIST_WORKER", worker)
        ports[worker] = session_port()
    assert all(p < low for p in ports.values()), (ports, low)
    assert ports["gw0"] // 100 != ports["gw1"] // 100 != ports["gw7"] // 100
    # One taken: the next of the block.
    monkeypatch.setenv("PYTEST_XDIST_WORKER", "gw7")
    with socket.socket() as s:
        s.bind(("127.0.0.1", ports["gw7"]))
        s.listen()
        assert session_port() == ports["gw7"] + 1


SIGNED_IN = '''
from tests import settings
from tests.goserver import config_text


def test_the_browser_tests_are_signed_in_as_tester(wiki, page):
    assert settings.TEST_USER in settings.USERS and f"[user {settings.TEST_USER}]" in config_text()
    page.goto("/")
    assert "/login" not in page.url
    assert any(c["name"] == "session" and c["value"] for c in page.context.cookies())
'''


def test_the_browser_tests_run_signed_in_as_tester(tmp_path):
    """The browser tests sign in as TEST_USER, as the API tests do
    (tests/e2e/conftest.py _sign_in_tester): a wiki without users reaches
    only /setup now."""
    pytest.importorskip("playwright.sync_api")
    (tmp_path / "test_signed_in.py").write_text(SIGNED_IN)
    repo = Path(__file__).resolve().parent.parent
    run = subprocess.run([sys.executable, "-m", "pytest", "-q", "-p", "no:cacheprovider", "-p", "no:xdist",
                          "-p", "tests.conftest", "-p", "tests.e2e.conftest", "--rootdir", str(tmp_path),
                          str(tmp_path / "test_signed_in.py")], cwd=repo, capture_output=True, text=True, timeout=120)
    assert run.returncode == 0, run.stdout[-3000:] + run.stderr[-2000:]
