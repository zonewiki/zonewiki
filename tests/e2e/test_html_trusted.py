"""trusted() inside an html`` template, as the browser builds it.

html`` puts each trusted() part in as a placeholder, and putHtml and
htmlNodes parse each part on its own: markup that a part leaves open
(a tag, an attribute, a comment, a style) spoils its own nodes only, never
the template around it. See HTML in the browser is escaped by default in
docs/spec/security.md.
"""

import pytest

BUILD = """async ([parts, after, how]) => {
  const { html, trusted, putHtml, htmlNodes } = await import('/public/js/html.js');
  const h = html`${parts.map(p => trusted(p))}<a class="after" href="${after}">${after}</a>`;
  const div = document.createElement('div');
  if (how === 'nodes') div.append(htmlNodes(h)); else putHtml(div, h);
  const a = div.querySelector(':scope > a.after');
  return {
    onerror: div.querySelectorAll('[onerror]').length,
    href: a && a.getAttribute('href'), text: a && a.textContent,
    attrs: a && a.getAttributeNames(),
  };
}"""

AFTER = ' src=x onerror=alert(1) '


@pytest.mark.parametrize("how", ["put", "nodes"])
@pytest.mark.parametrize("part", [
    '<!--><img title="-->', '<!---><img title="-->',          # comments that end at once
    '<svg><style><img title="</style>',                       # a style in SVG is no raw text
    '<img src=', '<!-- draft\n\nmore', '<div title="x\n<p>text</p>\n', '<style>p{}\n\nx',
])
def test_a_trusted_part_spoils_its_own_nodes_only(page, part, how):
    page.goto("/page/main/index")
    got = page.evaluate(BUILD, [[part], AFTER, how])
    assert got == {"onerror": 0, "href": AFTER, "text": AFTER, "attrs": ["class", "href"]}


def test_a_forged_placeholder_is_never_filled(page):
    page.goto("/page/main/index")
    got = page.evaluate("""async () => {
      const { html, trusted, putHtml } = await import('/public/js/html.js');
      const forged = Array.from({ length: 2000 }, (_, i) => `<template data-trusted="${i}"></template>`).join('');
      const div = document.createElement('div');
      putHtml(div, html`<p>${forged}</p>${trusted('<b class="one">1</b>')}${trusted(forged)}`);
      return { ones: div.querySelectorAll('.one').length, text: div.querySelector('p').textContent === forged };
    }""")
    assert got == {"ones": 1, "text": True}


@pytest.mark.parametrize("box", ["xmp", "noscript", "iframe", "noembed", "noframes", "template"])
def test_a_placeholder_the_browser_keeps_no_element_for_is_refused(page, box):
    # In these the placeholder is text (or inert content), so the part would
    # be dropped without a word.
    page.goto("/page/main/index")
    got = page.evaluate("""async box => {
      const { html, trusted, putHtml } = await import('/public/js/html.js');
      const strings = Object.assign([`<${box}>`, `</${box}>`], { raw: [`<${box}>`, `</${box}>`] });
      try { putHtml(document.createElement('div'), html(strings, trusted('<b>x</b>'))); return 'filled'; }
      catch (e) { return String(e); }
    }""", box)
    assert "putHtml" in got and "trusted()" in got
