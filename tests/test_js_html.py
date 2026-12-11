"""Tests for the browser's HTML builder, public/js/html.js.

`html` escapes every value it is handed, `trusted` marks HTML the server
made safe, `putHtml` is the one setter. The module is DOM-free but for
putHtml and htmlNodes, so these tests import it in Node (as
test_tasks_core.py does tasks-core.js) and compare what it builds; they
skip without Node.
"""

import functools
import json
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

HTML_JS = Path(__file__).resolve().parent.parent / "public" / "js" / "html.js"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")


@functools.cache
def _html_mjs() -> Path:
    # html.js as an .mjs file: an older Node only loads a file as an ES
    # module by that extension.
    path = Path(tempfile.mkdtemp(prefix="jshtml_")) / "html.mjs"
    path.write_text(HTML_JS.read_text(encoding="utf-8"), encoding="utf-8")
    return path


def run_html(body: str) -> object:
    """Run `body` (statements ending in `return …`) with html.js's exports in
    scope, and return its result as JSON; an error thrown comes back as
    {"threw": its type and message}."""
    script = (
        f"import * as H from {json.dumps(_html_mjs().as_uri())};"
        "const { html, trusted, putHtml, attrs, Html } = H;"
        "let out; try { out = (() => {" + body + "})(); }"
        " catch (e) { out = { threw: `${e.constructor.name}: ${e.message}` }; }"
        "process.stdout.write(JSON.stringify(out === undefined ? null : out));"
    )
    out = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


def built(template: str) -> object:
    """What html`…` makes of `template` (a JS template literal's inside), as text."""
    return run_html(f"return String(html`{template}`);")


def threw(result: object) -> str:
    assert isinstance(result, dict) and "threw" in result, result
    return result["threw"]


class TestEscaping:
    def test_the_five_characters_in_text_and_in_attributes(self):
        evil = "<b id=\"x\" class='y'>&amp;</b>"
        want = "&lt;b id=&quot;x&quot; class=&#39;y&#39;&gt;&amp;amp;&lt;/b&gt;"
        assert run_html(f"const v = {json.dumps(evil)};"
                        "return String(html`<p title=\"${v}\" data-x='${v}'>${v}</p>`);") == (
            f"<p title=\"{want}\" data-x='{want}'>{want}</p>")

    def test_numbers_are_text(self):
        assert built("<i data-n=\"${3}\">${0} of ${2.5}</i>") == "<i data-n=\"3\">0 of 2.5</i>"

    def test_nothing_for_null_undefined_false_and_the_empty_text(self):
        assert built("<i>${null}${undefined}${false}${''}</i>") == "<i></i>"

    def test_an_html_goes_in_as_it_is(self):
        assert run_html("const name = '<x>';"
                        "return String(html`<p>${html`<b>${name}</b>`}</p>`);") == "<p><b>&lt;x&gt;</b></p>"

    def test_an_array_is_joined_each_item_escaped(self):
        assert run_html("const rows = ['a<', 'b&'];"
                        "return String(html`<ul>${rows.map(r => html`<li>${r}</li>`)}${['<c>']}</ul>`);") == (
            "<ul><li>a&lt;</li><li>b&amp;</li>&lt;c&gt;</ul>")

    def test_attrs_in_tag_position(self):
        assert run_html("const off = true;"
                        "return String(html`<button${attrs({disabled: off})} type=\"button\">x</button>`);") == (
            "<button disabled type=\"button\">x</button>")
        assert built("<button${''}${null}${false}${[]}>x</button>") == "<button>x</button>"

    def test_a_lone_less_than_in_text_is_text(self):
        assert built("a < b ${'<i>'}") == "a < b &lt;i&gt;"


class TestRefused:
    @pytest.mark.parametrize("value", ["true", "{a: 1}", "() => 1", "Symbol('s')"])
    def test_a_value_that_is_not_text(self, value):
        assert threw(run_html(f"return html`<p>${{{value}}}</p>`;")).startswith("TypeError")

    @pytest.mark.parametrize("template", [
        "<a href=${'x'}>a</a>", "<a href= ${'x'}>a</a>", "<a href=x${'y'}>a</a>",
        "<a href=${html`x`}>a</a>", "<a href=${''}>a</a>"])
    def test_a_hole_in_an_unquoted_attribute_value(self, template):
        assert "unquoted" in threw(built(template))

    @pytest.mark.parametrize("template", [
        "<b ${'onclick=x'}>a</b>", "<b data-${'x'}=\"1\">a</b>", "<${'b'}>a</b>", "<b x=\"1\" ${3}>a</b>"])
    def test_text_in_tag_position(self, template):
        assert "tag" in threw(built(template))

    @pytest.mark.parametrize("template", [
        "<script>var a = ${'1'};</script>", "<style>b { color: ${'red'} }</style>",
        "<!-- ${'x'} -->", "<script src=\"/a.js\"></script><style>${html`b{}`}</style>"])
    def test_a_hole_in_script_style_or_a_comment(self, template):
        assert threw(built(template)).startswith("Error")

    @pytest.mark.parametrize("template", [
        "<b title=", "<b ", "<a href=\\\"", "<script>", "<!-- "])
    def test_an_html_that_ends_inside_a_tag_script_or_comment(self, template):
        # Put into another, its holes would be read as text: html`${open}${x}>`
        # with open = html`<b title=` lets x = 'a onclick=…' in unquoted.
        assert "ends inside" in threw(built(template))

    def test_after_a_script_text_is_text_again(self):
        assert built("<script src=\"/a.js\"></script><p>${'<i>'}</p>") == "<script src=\"/a.js\"></script><p>&lt;i&gt;</p>"

    def test_an_html_is_made_by_html_or_trusted_only(self):
        assert threw(run_html("return new Html(Symbol('html'), '<b>');")).startswith("TypeError")


class TestTrustedAndPut:
    def test_trusted_goes_in_as_a_placeholder_kept_beside_the_text(self):
        # putHtml fills it with the part parsed on its own (tests/e2e/test_html_trusted.py):
        # as text, the Html would be its placeholders, so it isn't handed out.
        assert "putHtml" in threw(run_html("return String(html`<div>${trusted('<p>a</p>')}</div>`);"))
        assert "putHtml" in threw(run_html("return String(trusted('<p>a</p>'));"))
        assert "putHtml" in threw(run_html("return `${html`<i>${html`<b>${trusted('x')}</b>`}</i>`}`;"))
        assert run_html("return trusted('<b>') instanceof Html;") is True

    @pytest.mark.parametrize("text", [
        "<img src=", "<b ", '<a href="x', "<!-- a", "<style>b{}", "<b title='x'", "<!--><img title=\"-->"])
    def test_a_trusted_that_leaves_a_tag_or_comment_open_goes_in(self, text):
        # Its own nodes are all it can spoil (tests/e2e/test_html_trusted.py).
        assert run_html(f"html`${{trusted({json.dumps(text)})}}${{'x onerror=y'}}>`; return 1;") == 1

    @pytest.mark.parametrize("template", [
        "<textarea>${trusted('<b>')}</textarea>", "<title>${html`<b>x</b>`}</title>",
        "<b title=\"${trusted('x')}\">", "<b ${trusted('x')}>", "<style>${trusted('x')}</style>"])
    def test_a_trusted_where_no_element_goes_is_refused(self, template):
        assert threw(built(template)).startswith("Error")

    def test_a_textarea_or_title_holds_escaped_text(self):
        assert built("<textarea>${'</textarea><b>'}</textarea><p>${'<i>'}</p>") == (
            "<textarea>&lt;/textarea&gt;&lt;b&gt;</textarea><p>&lt;i&gt;</p>")

    @pytest.mark.parametrize("template", ["<style></stylex>${'x'}</style>", "<script></scripts>${'x'}</script>"])
    def test_a_style_or_script_ends_at_its_own_end_tag_only(self, template):
        assert "escaping means nothing" in threw(built(template))

    def test_put_html_sets_inner_html_from_an_html(self):
        assert run_html("const el = { innerHTML: '' }; putHtml(el, html`<b>${'<'}</b>`); return el.innerHTML;") == (
            "<b>&lt;</b>")

    def test_put_html_refuses_a_string(self):
        assert threw(run_html("const el = { innerHTML: 'was' }; putHtml(el, '<b>x</b>');")).startswith("TypeError")
        assert run_html("const el = { innerHTML: 'was' };"
                        "try { putHtml(el, '<b>x</b>'); } catch { /* refused */ } return el.innerHTML;") == "was"


class TestUrlAttributes:
    @pytest.mark.parametrize("attr", ["href", "src", "action", "formaction", "HREF"])
    @pytest.mark.parametrize("url", [
        "javascript:alert(1)", "JavaScript:x", " javascript:x", "java\tscript:x", "java\nscript:x",
        "data:text/html,x", "vbscript:x"])
    def test_an_unsafe_url_becomes_a_hash(self, attr, url):
        assert run_html(f"const u = {json.dumps(url)}; return String(html`<a {attr}=\"${{u}}\">a</a>`);") == (
            f"<a {attr}=\"#\">a</a>")

    @pytest.mark.parametrize("url", ["https://example.org/?a=1&b=2", "http://x", "mailto:a@b", "/page", "#top",
                                     "page/sub", "?q=1"])
    def test_a_safe_url_stays_escaped(self, url):
        esc = url.replace("&", "&amp;")
        assert run_html(f"const u = {json.dumps(url)}; return String(html`<a href=\"${{u}}\">a</a>`);") == (
            f"<a href=\"{esc}\">a</a>")

    def test_the_value_so_far_is_what_is_checked(self):
        # After a fixed start the scheme is the template's; a start split
        # over holes is checked whole.
        assert built("<a href=\"/p/${'javascript:x'}\">a</a>") == "<a href=\"/p/javascript:x\">a</a>"
        assert built("<a href='${'java'}${'script:x'}'>a</a>") == "<a href='java#'>a</a>"
        assert built("<a title=\"${'javascript:x'}\">a</a>") == "<a title=\"javascript:x\">a</a>"

    @pytest.mark.parametrize("template", [
        "<a href=\"${trusted('data:x')}\">a</a>", "<a href=\"${html`${'javascript:x'}`}\">a</a>",
        "<b title=\"${trusted('\\\" onmouseover=\\\"x')}\">a</b>", "<b title='${html`x`}'>a</b>",
        "<b title=\"a ${[html`x`]}\">a</b>", "<b title=\"${attrs({a: 1})}\">a</b>"])
    def test_an_html_or_attrs_in_an_attribute_value_is_refused(self, template):
        # Only a plain value goes into a value: an Html's quotes would end it,
        # and its link would go unchecked.
        assert "attribute value" in threw(built(template))


class TestAttrs:
    """attrs({name: value}): the attributes a tag has only sometimes, the one
    thing html`` takes in tag position."""

    def test_each_value_escaped_true_bare_false_null_undefined_left_out(self):
        assert run_html("return String(html`<b${attrs({disabled: true, title: 'a\"<&\\'', hidden: false,"
                        " x: null, y: undefined, 'data-n': 3, 'xlink:title': ''})}>x</b>`);") == (
            "<b disabled title=\"a&quot;&lt;&amp;&#39;\" data-n=\"3\" xlink:title=\"\">x</b>")
        assert built("<b${attrs({})}>x</b>") == "<b>x</b>"

    @pytest.mark.parametrize("name", ["href", "src", "action", "formaction", "xlink:href", "data", "HREF"])
    def test_an_unsafe_url_becomes_a_hash(self, name):
        assert run_html(f"return String(html`<a${{attrs({{'{name}': 'javascript:alert(1)'}})}}>a</a>`);") == (
            f"<a {name}=\"#\">a</a>")
        assert run_html(f"return String(html`<a${{attrs({{'{name}': '/p?a=1&b'}})}}>a</a>`);") == (
            f"<a {name}=\"/p?a=1&amp;b\">a</a>")

    def test_every_srcset_entry_is_checked(self):
        assert run_html("return String(html`<img${attrs({srcset: 'a.png 1x, b.png 2x'})}>`);") == (
            "<img srcset=\"a.png 1x, b.png 2x\">")
        assert run_html("return String(html`<img${attrs({srcset: 'a.png 1x, javascript:x 2x'})}>`);") == (
            "<img srcset=\"#\">")

    @pytest.mark.parametrize("name", ["onclick", "ONload", "style", "Style", "srcdoc", "1x", "a b", "a\"", "", "a=b",
                                      "-x", "a>b"])
    def test_names_refused(self, name):
        assert "attribute name" in threw(run_html(f"return html`<b${{attrs({{{json.dumps(name)}: 'x'}})}}>`;"))

    @pytest.mark.parametrize("value", ["{}", "html`<i>`", "trusted('x')", "() => 1"])
    def test_a_value_that_is_not_text(self, value):
        assert "not text" in threw(run_html(f"return html`<b${{attrs({{title: {value}}})}}>`;"))

    @pytest.mark.parametrize("template", ["<p>${attrs({a: 1})}</p>", "<p>${[attrs({a: 1})]}</p>",
                                          "${attrs({a: 1})}"])
    def test_attrs_only_in_tag_position(self, template):
        assert "only in tag position" in threw(built(template))

    @pytest.mark.parametrize("template", [
        # The review's probe: a nested html`` read ` href="` as text, so
        # the link check never saw it.
        "<a${html` href=\"${'javascript:alert(1)'}\"`}>a</a>",
        "<button${html` disabled`}>x</button>", "<b${[html` x`]}>", "<b${trusted(' onclick=\"x\"')}>"])
    def test_an_html_in_tag_position_is_refused(self, template):
        assert "tag position" in threw(built(template))


class TestAttributesWhereEscapingMeansNothing:
    @pytest.mark.parametrize("template", [
        "<b onclick=\"${'x'}\">a</b>", "<b ONMOUSEOVER='f(${1})'>a</b>", "<b style=\"color: ${'red'}\">a</b>",
        "<iframe srcdoc=\"${'<form>'}\"></iframe>", "<b onclick=\"a${''}\">a</b>"])
    def test_a_value_in_an_on_style_or_srcdoc_attribute(self, template):
        assert "escaping means nothing" in threw(built(template))

    @pytest.mark.parametrize("template, want", [
        ("<use xlink:href=\"${'javascript:x'}\"/>", "<use xlink:href=\"#\"/>"),
        ("<object data=\"${'data:text/html,x'}\"></object>", "<object data=\"#\"></object>"),
        ("<img srcset=\"${'javascript:x 1x'}\">", "<img srcset=\"#\">"),
        ("<img srcset=\"a.png 1x, ${'javascript:x'} 2x\">", "<img srcset=\"a.png 1x, # 2x\">"),
        ("<img srcset=\"${'a.png'} 1x\">", "<img srcset=\"a.png 1x\">"),
    ])
    def test_more_url_attributes_are_checked(self, template, want):
        assert built(template) == want

    @pytest.mark.parametrize("template, refusal", [
        # Round 2's probe: the browser reads these differently from a
        # scanner that kept the name going past attrs(), took '/' as
        # ending a name, or NBSP as space.
        ("<a x${attrs({title: 't'})}onclick=\"${'a'}\">", "escaping means nothing"),
        ("<a href ${attrs({title: 't'})}=\"${' onclick=x'}\">", "tag position"),
        ("<a href/=\"${' onclick=x'}\">", "tag position"),
        ("<a\\u00a0href=\"${' onclick=x'}\">", "tag position"),
        ("<scr${attrs({})}ipt>${'x'}</script>", "inside <script>"),
        ("<b${html``}>", "tag position"),
    ])
    def test_the_tag_is_read_as_a_browser_reads_it(self, template, refusal):
        assert refusal in threw(built(template))

    def test_a_name_right_after_attrs_is_a_new_attribute(self):
        assert built("<a x${attrs({title: 't'})}href=\"${'javascript:x'}\">") == "<a x title=\"t\"href=\"#\">"

    def test_after_an_attribute_text_is_text_again(self):
        assert built("<a href=\"/x\" onclick=\"\">${'javascript:y'}</a>") == "<a href=\"/x\" onclick=\"\">javascript:y</a>"
