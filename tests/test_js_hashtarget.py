"""Tests for js/util.js hashTarget: which element a #hash names.

A page's raw HTML has its ids and its links to a "#" prefixed with
user-content- (go/internal/render defuseHTML), so a link <a href="#note">
to a heading arrives as #user-content-note; hashTarget finds the heading's
raw id from it, but only in the text Zonewiki rendered, never one of
Zonewiki's own elements (#modal, a dialog, the task app). util.js is
loaded in Node with a stand-in document; the tests skip without Node.
"""

import functools
import json
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

PUBLIC = Path(__file__).resolve().parent.parent / "public"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")


@functools.cache
def _util_mjs() -> Path:
    # util.js, pagewrite.js and tasks-core.js as .mjs files: an older Node only loads a
    # file as an ES module by that extension.
    root = Path(tempfile.mkdtemp(prefix="hashtarget_"))
    (root / "js").mkdir()
    (root / "tasks-core.mjs").write_text((PUBLIC / "tasks-core.js").read_text(encoding="utf-8"), encoding="utf-8")
    util = (PUBLIC / "js" / "util.js").read_text(encoding="utf-8")
    (root / "js" / "util.mjs").write_text(util.replace("'../tasks-core.js'", "'../tasks-core.mjs'")
                                           .replace("'./pagewrite.js'", "'./pagewrite.mjs'"), encoding="utf-8")
    (root / "js" / "pagewrite.mjs").write_text((PUBLIC / "js" / "pagewrite.js").read_text(encoding="utf-8"), encoding="utf-8")
    return root / "js" / "util.mjs"


def hash_target(elements: list[dict], hash_: str) -> str | None:
    """The id of the element hashTarget(hash_) gives in a document of
    `elements` ({"id", "rendered": inside [data-rendered], "app": inside
    .tasks-app or a dialog}), or None."""
    script = (
        "const els = " + json.dumps(elements) + ";"
        "const el = e => e && { id: e.id, closest: s => (s === '[data-rendered]' ? e.rendered : s === '.tasks-app, dialog' ? e.app : false) ? {} : null };"
        "globalThis.window = { addEventListener() {} };"
        "globalThis.document = { getElementById: id => el(els.find(e => e.id === id)) || null,"
        " getElementsByName: () => [], addEventListener() {} };"
        f"const {{ hashTarget }} = await import({json.dumps(_util_mjs().as_uri())});"
        f"process.stdout.write(JSON.stringify(hashTarget({json.dumps(hash_)})?.id ?? null));"
    )
    out = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


HEADING = {"id": "note", "rendered": True, "app": False}
MODAL = {"id": "modal", "rendered": False, "app": True}


def test_a_prefixed_link_finds_the_rendered_heading():
    assert hash_target([HEADING], "#user-content-note") == "note"


def test_the_prefixed_element_comes_first():
    assert hash_target([HEADING, {"id": "user-content-note", "rendered": True, "app": False}], "#user-content-note") == "user-content-note"


@pytest.mark.parametrize("el", [
    MODAL,
    {"id": "modal", "rendered": False, "app": False},
    {"id": "modal", "rendered": True, "app": True},
])
def test_a_prefixed_link_never_reaches_zonewikis_own(el):
    assert hash_target([el], "#user-content-modal") is None


def test_a_raw_hash_still_finds_its_heading_or_zonewikis_own():
    assert hash_target([HEADING], "#note") == "note"
    assert hash_target([MODAL], "#modal") == "modal"
