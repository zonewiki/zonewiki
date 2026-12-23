"""Markdown rendering as pages show it: wikilinks, image widths, task dates,
frontmatter, sources, code, autolinks, callouts, external links, the
breadcrumb. The text helpers underneath (slugs, titles, frontmatter
parsing, checkbox toggling) have Go tests (go/internal/web/text_test.go, go/internal/wiki/text_test.go)."""

import re

import pytest

from tests.conftest import HOST, rendered, write_page
from tests.settings import REPO


def main_preview(client, text):
    """The editor's preview of text as written on a page of main: a bare wikilink is main's."""
    return client.post("/api/preview?page=main/index", data=text.encode("utf-8"), headers=HOST).get_data(as_text=True)


class TestWikilinks:

    def test_existing_page_link(self, client, wiki_dir):
        write_page(wiki_dir, "main/target-page", "# Target Page\n")
        result = main_preview(client, "See [[target-page]]")
        assert 'href="/page/main/target-page"' in result
        assert 'wikilink-missing' not in result

    def test_missing_page_has_missing_class(self, client):
        result = main_preview(client, "See [[nonexistent-page]]")
        assert 'wikilink-missing' in result
        assert 'href="/page/main/nonexistent-page?on=main%2Findex"' in result

    def test_pipe_alias(self, client, wiki_dir):
        write_page(wiki_dir, "main/target", "# Target\n")
        result = main_preview(client, "See [[target|Custom Label]]")
        assert "Custom Label" in result
        assert 'href="/page/main/target"' in result

    def test_slugifies_page_name(self, client, wiki_dir):
        write_page(wiki_dir, "main/my-page", "# My Page\n")
        assert 'href="/page/main/my-page"' in main_preview(client, "See [[My Page]]")

    def test_multiple_wikilinks(self, client, wiki_dir):
        write_page(wiki_dir, "main/page-a", "# A\n")
        write_page(wiki_dir, "main/page-b", "# B\n")
        assert main_preview(client, "[[page-a]] and [[page-b]]").count("href=") == 2

    def test_html_special_chars_in_label_escaped(self, client, wiki_dir):
        write_page(wiki_dir, "main/target", "# Target\n")
        result = main_preview(client, "[[target|A & B]]")
        assert ">A &amp; B</a>" in result

    def test_special_char_in_page_name(self, client, wiki_dir):
        write_page(wiki_dir, "main/a-b", "# A & B\n")
        assert 'href="/page/main/a-b"' in main_preview(client, "[[A & B]]")

    def test_in_a_table_cell(self, client, wiki_dir):
        # A table splits its rows at |, not at a wikilink's.
        write_page(wiki_dir, "main/target", "# Target\n")
        result = main_preview(client, "| Page | Note |\n|---|---|\n| [[target|The target]] | x |\n")
        assert '<td><a href="/page/main/target" class="wikilink">The target</a></td>' in result
        assert result.count("<td>") == 2

    def test_not_in_an_html_attribute(self, client, wiki_dir):
        # Raw HTML is goldmark's: a wikilink in an attribute stays text.
        result = main_preview(client, '<span title="[[target]]">t</span>')
        assert '<span title="[[target]]">t</span>' in result

    def test_toc_is_no_directive(self, client):
        # [[toc]] was removed (the side column lists a page's headings): it is
        # an ordinary wikilink now, to a page named toc.
        result = main_preview(client, "[[toc]]\n\n## Section A\n\nbody\n")
        assert '<nav class="toc">' not in result
        assert 'href="/page/main/toc?on=main%2Findex" class="wikilink wikilink-missing"' in result

    def test_a_heading_that_starts_or_ends_with_a_sign_has_the_id_its_links_name(self, client, wiki_dir):
        """One function gives a heading's id (mdtext.HeadingID) and a
        [[page#Section]] link's anchor: "& more" is more on the page as in
        the link, where the page's own had a hyphen for the sign."""
        write_page(wiki_dir, "main/faq", "# FAQ\n\n## & more\n\nx\n\n## What now ?\n\ny\n")
        html = client.get("/page/main/faq", headers=HOST).get_data(as_text=True)
        assert '<h2 id="more">' in html and '<h2 id="what-now">' in html
        link = main_preview(client, "[[faq#& more]] [[faq#What now ?]]")
        assert 'href="/page/main/faq#more"' in link and 'href="/page/main/faq#what-now"' in link

    def test_section_links(self, client, wiki_dir):
        """[[Page#Section]]: a link to a heading on that page; [[#Section]]
        to one on this page."""
        write_page(wiki_dir, "main/garden", "# Garden\n")
        out = main_preview(client, "[[Garden#Raised beds!]] [[Garden#Beds|beds]] [[#Notes]] [[Nowhere#Beds]]\n")
        assert '<a href="/page/main/garden#raised-beds" class="wikilink">Garden › Raised beds!</a>' in out
        assert '<a href="/page/main/garden#beds" class="wikilink">beds</a>' in out
        assert '<a href="#notes" class="wikilink">Notes</a>' in out
        assert '<a href="/page/main/nowhere?on=main%2Findex#beds" class="wikilink wikilink-missing">' in out


class TestImageWidths:
    """![alt|300](url) sizes the image."""

    def test_sets_width_from_alt_pipe(self, client):
        result = main_preview(client, "![photo|300](/img.png)\n")
        assert 'width:300px' in result
        assert 'alt="photo"' in result
        assert '|300' not in result

    def test_no_pipe_in_alt_unchanged(self, client):
        result = main_preview(client, "![just a photo](/img.png)\n")
        assert 'alt="just a photo"' in result and "style=" not in result

    def test_max_width_always_set(self, client):
        assert 'max-width:100%' in main_preview(client, "![x|100](/img.png)\n")

    def test_multiple_images(self, client):
        result = main_preview(client, "![a|200](/a.png) ![b|400](/b.png)\n")
        assert 'width:200px' in result
        assert 'width:400px' in result
        assert 'class="img-block"' not in result   # two images: not alone

    def test_alone_in_its_paragraph_is_a_block(self, client):
        """An image alone in its paragraph is marked, so wide screens may
        let it grow beyond the text; one inside a sentence is not."""
        assert '<p class="img-block"><img src="/a.png" alt="a" style="max-width:100%;width:200px" /></p>' \
            in main_preview(client, "![a|200](/a.png)\n")
        out = main_preview(client, "![Map](/_assets/map.png)\n\nSee ![icon](/_assets/i.png) here.\n")
        assert '<p class="img-block"><img src="/_assets/map.png" alt="Map" /></p>' in out
        assert "<p>See <img" in out


class TestRenderMd:

    def test_renders_basic_markdown(self, client):
        assert "<strong>bold</strong>" in main_preview(client, "**bold** text")

    def test_task_dates_rendered(self, client):
        result = main_preview(client, "- [x] done task <!--t:2026-01-15T10:00:00 d:2026-01-16T11:00:00-->")
        assert "task-date-created" in result and "task-date-done" in result
        assert "2026-01-16" in result and "<!--" not in result

    def test_code_block_not_modified(self, client):
        result = main_preview(client, "```python\nprint('hello')\n```")
        assert "<code" in result
        assert "print" in result

    def test_html_enabled(self, client):
        assert "<div>" in main_preview(client, "<div>raw html</div>")

    def test_checkboxes_rendered(self, client):
        assert 'type="checkbox"' in main_preview(client, "- [ ] pending\n- [x] done\n")

    def test_ampersand_escaped_once(self, client):
        result = main_preview(client, "plain task with & ampersand")
        assert "&amp;" in result
        assert "&amp;amp;" not in result

    def test_frontmatter_stripped_from_body_and_rendered_as_meta(self, client):
        text = "---\ntags: work\ntldr: Quick summary.\n---\n\n# Title\n\nBody.\n"
        result = main_preview(client, text)
        assert "tags: work" not in result
        assert "tldr:" not in result
        assert '<p class="page-tldr">Quick summary.</p>' in result
        assert 'class="task-tag page-tag"' in result
        assert "<p>Body.</p>" in result

    def test_no_frontmatter_no_meta_block(self, client):
        assert "page-frontmatter" not in main_preview(client, "# Title\n\nBody.\n")

    def test_page_view_shows_neither_tags_nor_tldr_in_the_text(self, client, wiki_dir):
        # The page's header has them (the meta row).
        text = "---\ntags: work\ntldr: Quick summary.\n---\n\n# Title\n\nBody.\n"
        result = rendered(client, wiki_dir, text)
        assert "page-frontmatter" not in result
        assert "page-tldr" not in result
        assert "task-tag" not in result

    def test_sources_listed_at_the_end_as_links(self, client, wiki_dir):
        text = ("---\nsources:\n  - https://a.example/x\n  - '[Doc](https://b.example)'\n"
                "  - '[[index]]'\n  - <b>raw</b>\n---\n\n# Title\n\nBody.\n")
        result = rendered(client, wiki_dir, text)
        assert result.index("<p>Body.</p>") < result.index('<section class="page-sources">')
        sources = result[result.index('<section class="page-sources">'):]
        assert '<h2 id="sources">Sources</h2>' in sources
        assert '>https://a.example/x</a>' in sources
        assert 'href="https://b.example"' in sources and '>Doc</a>' in sources
        assert 'href="/page/main/index" class="wikilink"' in sources
        assert "<b>raw</b>" in sources  # inline HTML, as in the body

    def test_sources_heading_id_kept_apart_from_the_pages_own(self, client):
        result = main_preview(client, "---\nsources: https://a.example\n---\n# T\n\n## Sources\n\nMine.\n")
        assert '<h2 id="sources-1">Sources</h2>' in result

    def test_sources_in_the_side_toc(self, client, wiki_dir):
        write_page(wiki_dir, "main/src", "---\nsources: https://a.example\n---\n# T\n\n## A\n\n## B\n")
        page = client.get("/page/main/src", headers=HOST).get_data(as_text=True)
        assert '<li><a href="#sources">Sources</a></li>\n</ul>' in page

    def test_no_sources_no_list(self, client):
        assert "page-sources" not in main_preview(client, "---\ntags: a\n---\n# T\n\nBody.\n")


def _breadcrumb(page: str) -> str:
    start = page.index('<div class="breadcrumb"')
    return page[start:page.index('<span class="breadcrumb-right">', start) if 'breadcrumb-right' in page else None]


class TestBreadcrumb:

    def test_home_and_title(self, client, wiki_dir):
        write_page(wiki_dir, "main/my-page", "# My Page\n")
        page = client.get("/page/main/my-page", headers=HOST).get_data(as_text=True)
        bc = _breadcrumb(page)
        assert 'class="breadcrumb-home' in bc
        assert "<span>My Page</span>" in bc
        assert 'data-slug="main/my-page"' in bc and 'data-title="My Page"' in bc

    def test_nested_slug_shows_ancestor(self, client, wiki_dir):
        write_page(wiki_dir, "main/journal/my-entry", "# My Entry\n")
        page = client.get("/page/main/journal/my-entry", headers=HOST).get_data(as_text=True)
        assert 'href="/folder/main/journal" class="crumb-folder">Journal</a>' in page

    def test_extra_crumb_with_url(self, client, wiki_dir):
        write_page(wiki_dir, "main/my-page", "# My Page\n")
        page = client.get("/edit/main/my-page", headers=HOST).get_data(as_text=True)
        bc = _breadcrumb(page)
        assert '<a href="/page/main/my-page">My Page</a>' in bc and "Edit" in bc

    def test_title_escaped(self, client, wiki_dir):
        write_page(wiki_dir, "main/my-page", "# <script>alert(1)</script>\n")
        page = client.get("/page/main/my-page", headers=HOST).get_data(as_text=True)
        assert "<script>alert" not in page
        assert "&lt;script&gt;" in page


class TestDisabledAttributeStripping:
    """Task-list checkboxes are clickable (no `disabled`). It used to strip
    every ` disabled` in the whole HTML, eating the word from ordinary prose."""

    def test_word_disabled_in_prose_survives(self, client):
        assert "The account is disabled today." in main_preview(client, "The account is disabled today.\n")

    def test_disabled_attribute_in_raw_html_elsewhere_survives(self, client):
        # Not a <button>: a page's buttons show as text (TestRawHTMLDefused, go/internal/render/markdown_test.go).
        assert '<span class="x" disabled>' in main_preview(client, '<span class="x" disabled>x</span>\n')

    def test_task_checkbox_is_still_enabled(self, client):
        html = main_preview(client, "- [ ] task\n")
        checkbox = re.search(r'<input[^>]*task-list-item-checkbox[^>]*>', html).group(0)
        assert "disabled" not in checkbox


class TestDirectivesInsideCode:
    """[[wikilinks]] and [[tasks:]] are pre-processed on the raw text.
    Inside code they must stay literal — they used to be rewritten into HTML
    that then showed up escaped inside the code block (or embedded a whole tasks
    app inside a <pre>)."""

    def test_wikilink_in_fenced_code_stays_literal(self, client):
        html = main_preview(client, "```\nsee [[some page]]\n```\n")
        assert "see [[some page]]" in html
        assert "wikilink" not in html

    def test_wikilink_in_tilde_fence_stays_literal(self, client):
        assert "[[a|b]]" in main_preview(client, "~~~md\n[[a|b]]\n~~~\n")

    def test_wikilink_in_inline_code_stays_literal(self, client):
        html = main_preview(client, "Write `[[page]]` to link, e.g. [[page]].\n")
        assert "<code>[[page]]</code>" in html
        assert html.count('class="wikilink') == 1

    def test_double_backtick_inline_code(self, client):
        html = main_preview(client, "``a ` [[x]]`` and [[y]]\n")
        assert "[[x]]" in html
        assert 'href="/page/main/y?on=main%2Findex"' in html

    def test_tasks_directive_in_code_not_embedded(self, client):
        html = main_preview(client, "```\n[[tasks: tag=work]]\n```\n")
        assert "tasks-app" not in html
        assert "[[tasks: tag=work]]" in html

    def test_directives_outside_code_still_work(self, client):
        html = main_preview(client, "## A\n\n`code` then [[link]]\n\n```\nx\n```\n\n[[tasks:]]\n")
        assert 'href="/page/main/link?on=main%2Findex"' in html
        assert "tasks-app" in html


class TestTextLikeMaskTokens:
    """A page's own text that looks like the private-use tokens masking
    uses (\\ue000N\\ue001 for code, \\ue002N\\ue003 for [[task:…]]) stays as
    written. It used to be taken for a token: the page failed to render
    or showed another code span there."""

    def test_page_renders_with_the_text_as_written(self, client):
        assert "x 5 y" in main_preview(client, "x 5 y\n")
        html = main_preview(client, "`code` x 0 y\n")
        assert "x 0 y" in html and html.count("<code>code</code>") == 1

    def test_task_ref_lookalikes_stay(self, client):
        assert "x 5 y" in main_preview(client, "x 5 y [[task:abcd1234]]\n")
        html = main_preview(client, "0 [[task:abcd1234]]\n")
        assert html.count("task-ref-missing") == 1 and "0" in html


class TestAutolinks:
    """Bare URLs become links (GFM autolinks) for text the paste prompt never
    saw: files edited on disk, unnamed pastes, URLs inside pasted text."""

    def test_bare_url_www_and_email(self, client):
        html = main_preview(client, "see https://example.com/a?b=1. and www.x.org, or me@x.org\n")
        assert '<a href="https://example.com/a?b=1" target="_blank" rel="noopener noreferrer">https://example.com/a?b=1</a>.' in html
        assert '<a href="http://www.x.org" target="_blank" rel="noopener noreferrer">www.x.org</a>' in html
        assert '<a href="mailto:me@x.org">me@x.org</a>' in html

    def test_code_and_existing_links_untouched(self, client):
        html = main_preview(client, "`https://code.org` and [named](https://y.org)\n\n```\nhttps://fenced.org\n```\n")
        assert "<code>https://code.org</code>" in html
        assert html.count("<a ") == 1 and '<a href="https://y.org" target="_blank" rel="noopener noreferrer">named</a>' in html
        assert "https://fenced.org" in html and 'href="https://fenced.org"' not in html

    def test_wikilinks_still_work_next_to_urls(self, client, wiki_dir):
        write_page(wiki_dir, "main/garden", "# Garden\n")
        html = main_preview(client, "[[Garden]] https://example.com\n")
        assert 'href="/page/main/garden"' in html
        assert '<a href="https://example.com" target="_blank" rel="noopener noreferrer">' in html


class TestCallouts:
    @pytest.mark.parametrize("kind", ["NOTE", "TIP", "IMPORTANT", "WARNING", "CAUTION"])
    def test_each_kind(self, client, kind):
        html = main_preview(client, f"> [!{kind}]\n> Mind **this**.\n")
        assert f'<div class="markdown-alert markdown-alert-{kind.lower()}">' in html
        assert f'<p class="markdown-alert-title">{kind.title()}</p>' in html
        assert "<strong>this</strong>" in html

    def test_plain_quote_stays_a_quote(self, client):
        html = main_preview(client, "> just a quote\n")
        assert "<blockquote>" in html and "markdown-alert" not in html

    def test_wikilink_inside_callout(self, client, wiki_dir):
        write_page(wiki_dir, "main/garden", "# Garden\n")
        html = main_preview(client, "> [!TIP]\n> See [[Garden]].\n")
        assert "markdown-alert-tip" in html and 'href="/page/main/garden"' in html


class TestExternalLinks:
    """Links to other sites open in a new tab; Zonewiki's own links don't."""

    def test_marked_in_rendered_pages(self, client):
        out = main_preview(client, "[a](https://example.com) https://x.org www.y.org [p](/page/main/x) [[Home]] [m](mailto:a@b.c)\n")
        ext = ' target="_blank" rel="noopener noreferrer"'
        assert f'<a href="https://example.com"{ext}>a</a>' in out
        assert f'<a href="https://x.org"{ext}>' in out and f'<a href="http://www.y.org"{ext}>' in out
        assert '<a href="/page/main/x">p</a>' in out and '<a href="mailto:a@b.c">m</a>' in out
        assert out.count("_blank") == 3

    def test_full_url_to_leaf_itself_stays(self, client):
        out = main_preview(client, "[me](http://localhost:5000/page/main/y) [other](http://other:5000/)\n")
        assert '<a href="http://localhost:5000/page/main/y">me</a>' in out
        assert '<a href="http://other:5000/" target="_blank"' in out


def test_a_diagram_keeps_no_attribute_a_page_may_not_have():
    """What the renderer defuses in a page's raw HTML (defuseHTML in
    go/internal/render/markdown.go) is taken out of a diagram too."""
    [attrs] = re.findall(r"^const DIAGRAM_ATTRS = \[(.*)\];$", (REPO / "public" / "js" / "figures.js").read_text(encoding="utf-8"), re.M)
    assert {"srcdoc", "ping", "attributionsrc"} <= set(re.findall(r"'(\w+)'", attrs)), attrs
