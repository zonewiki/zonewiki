"""Tests for the browser's icons, public/js/icons.js.

Each is markup made by html`` (public/js/html.js), so it goes into a
template as it is while the text beside it is still escaped, and no other
module draws one of its own. The modules import in Node, as in
test_js_html.py; they skip without it.
"""

import functools
import json
import re
import shutil
import subprocess
from pathlib import Path

import pytest

JS = Path(__file__).resolve().parent.parent / "public" / "js"


@functools.cache
def _icons(tmp: Path) -> dict:
    """Every icon by its name, as it stands in a template beside a text that needs escaping."""
    # As .mjs files: an older Node only loads a file as an ES module by that extension.
    (tmp / "html.mjs").write_text((JS / "html.js").read_text(encoding="utf-8"), encoding="utf-8")
    (tmp / "icons.mjs").write_text((JS / "icons.js").read_text(encoding="utf-8").replace("./html.js", "./html.mjs"), encoding="utf-8")
    script = (
        f"const {{ html, Html }} = await import({json.dumps((tmp / 'html.mjs').as_uri())});"
        f"const I = await import({json.dumps((tmp / 'icons.mjs').as_uri())});"
        "const all = [...Object.entries(I.ICONS), ...Object.entries(I.FORMAT_ICONS).map(([k, v]) => ['format ' + k, v])];"
        "process.stdout.write(JSON.stringify(Object.fromEntries(all.map(([k, v]) =>"
        " [k, v instanceof Html ? String(html`<b title=\"${'<i>'}\">${v}${'<i>'}</b>`) : 'not html``']))));"
    )
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


@pytest.fixture(scope="module")
def icons(tmp_path_factory):
    if shutil.which("node") is None:
        pytest.skip("node not installed")
    before, after = '<b title="&lt;i&gt;">', "&lt;i&gt;</b>"
    found = _icons(tmp_path_factory.mktemp("jsicons"))
    odd = {k: v for k, v in found.items() if not (v.startswith(before) and v.endswith(after))}
    assert not odd
    return {k: v[len(before):-len(after)] for k, v in found.items()}


def test_an_icon_is_one_sign_or_one_hidden_svg(icons):
    # Its name is said by who shows it: an svg that spoke would say it twice.
    odd = {k: v for k, v in icons.items()
           if len(v) != 1 and not re.fullmatch(r'<svg [^>]*aria-hidden="true"[^>]*>(?:(?!<svg).)+</svg>', v)}
    assert icons and not odd


def test_no_other_module_draws_an_icon(icons):
    signs = "".join(v for v in icons.values() if len(v) == 1 and not v.isascii())
    # An svg, or a sign that stands first in an element's markup.
    own = re.compile(rf"<svg|(?<=[^=\s])>[{signs}]")
    found = {}
    for path in JS.rglob("*.js"):
        code = re.sub(r"^\s*//.*$", "", path.read_text(encoding="utf-8"), flags=re.M)
        if path.name != "icons.js" and (hits := own.findall(code)):
            found[path.name] = hits
    assert not found, f"Take the icon from public/js/icons.js, or add it there: {found}"
