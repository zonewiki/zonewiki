"""Links from a space's page on format 4, a repository per space: a link
from the wiki's top names that page on purpose and stays, and a missing
link's editor asks Did you mean (docs/spec/spaces.md, A new page from a
link). The OneStore forms of these (a bare link on a group's page making
a shared page) are in tests/test_space_links_create.py, rule 6."""

import html
import re

import pytest

from tests import layout
from tests.conftest import HOST, write_page
from tests.test_group_pages import git, make_wiki, sign_in

STANDUP = layout.space("dev", "standup")


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    w = make_wiki(git_wiki_dir, monkeypatch)
    write_page(w, STANDUP, "# Standup\n\nSee [[/main/idea|idea]] and [[Brand New]].\n")
    git(w, "add", "-A")
    git(w, "commit", "-q", "-m", "Standup")
    return w


def standup(wiki):
    return (wiki / f"{STANDUP}.md").read_text()


def link_href(client, page, text):
    """The href of the link reading text on page's view, unescaped."""
    body = client.get(f"/page/{page}", headers=HOST).get_data(as_text=True)
    return html.unescape(re.search(rf'<a href="([^"]*)"[^>]*>{re.escape(text)}</a>', body).group(1))


def test_space_links_top_a_link_to_the_top_stays_the_main_spaces(client, wiki):
    """[[/main/idea]] on dev's page, a link from the wiki's top, means the
    main space's idea on purpose (from dev a bare [[idea]] names dev's): its
    link opens main/idea's editor, not one of dev's, and neither that page's
    save nor a save posted as dev/idea's first, with the link named, nor a
    relink to dev/idea points the link into dev."""
    sign_in(client, "alice")
    href = link_href(client, STANDUP, "idea")
    assert href.startswith("/page/main/idea") and "on=" not in href, href
    resp = client.get(href, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"].startswith("/edit/main/idea"), resp.headers.get("Location")
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    assert 'id="space-new-banner"' not in body
    resp = client.post("/api/save/main/idea", data={"content": "# Idea\n"}, headers=HOST)
    assert resp.status_code == 200 and (wiki / layout.page(layout.MAIN, "idea.md")).exists()
    assert "[[/main/idea|idea]]" in standup(wiki)
    # An editor of dev/idea opened by hand, its first save naming the link (main/idea, what it
    # carries), and a relink to dev/idea, there now: the link stays (mdtext.MaskTopLinks).
    (wiki / layout.page(layout.MAIN, "idea.md")).unlink()
    resp = client.post(f"/api/save/{layout.space('dev', 'idea')}", data={"content": "# Idea\n", "link_on": STANDUP, "link_slug": "main/idea"}, headers=HOST)
    assert resp.status_code == 200 and (wiki / layout.space("dev", "idea.md")).exists()
    assert "[[/main/idea|idea]]" in standup(wiki) and "dev/idea" not in standup(wiki), standup(wiki)
    resp = client.post("/relink", data={"slug": "main/idea", "on": STANDUP, "target": layout.space("dev", "idea")}, headers=HOST)
    assert resp.status_code != 303, resp.headers.get("Location")
    assert "[[/main/idea|idea]]" in standup(wiki) and "dev/idea" not in standup(wiki), standup(wiki)


def test_space_links_top_did_you_mean_points_the_link_at_the_page_elsewhere(client, wiki):
    """A bare [[Brand New]] on dev's page names dev's own brand-new, not
    there; with a page of that name in alice's home, the editor the link
    opens asks Did you mean it, and its button (POST /relink) points the
    link there in the form a link to another space's page takes."""
    write_page(wiki, layout.own("alice", "brand-new"), "# Mine\n")
    sign_in(client, "alice")
    href = link_href(client, STANDUP, "Brand New")
    resp = client.get(href, headers=HOST)
    loc = resp.headers.get("Location", href)
    body = client.get(loc, headers=HOST).get_data(as_text=True)
    assert 'id="same-name-banner"' in body, (href, loc)
    assert f"<code>{layout.own('alice', 'brand-new')}</code>" in body
    form = dict(re.findall(r'<input type="hidden" name="(slug|on)" value="([^"]*)"', body.split('action="/relink"', 1)[1].split("</form>", 1)[0]))
    assert form["on"] == STANDUP, form
    resp = client.post("/relink", data={**form, "target": layout.own("alice", "brand-new")}, headers=HOST)
    assert resp.status_code == 303 and f"[[/{layout.own('alice', 'brand-new')}|Brand New]]" in standup(wiki), (resp.status_code, standup(wiki))
