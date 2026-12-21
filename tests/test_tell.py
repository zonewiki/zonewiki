"""Telling someone about a page (docs/spec/navigation.md, Telling someone
about a page): Tell… in a page's menu, or the tool tell, tells users who
read the page, or the members of a group of the teller's, that the teller
wants them to see it, with a line. Nothing is written into the page and
nothing is committed: it is a mention that was told, in each one's
.zone/watch/<user>.json, shown on Updates, mailed and read as one."""

import re
from urllib.parse import parse_qs, urlsplit

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST
from tests.test_git import commit_messages, save
from tests.test_page_mentions import bell, kept
from tests.test_task_notify import BASE, USER_SETTINGS, USERS, login, mail_on, mails, smtp  # noqa: F401  (fixtures)
from tests.test_watch import tool


@pytest.fixture()
def wiki_dir(git_wiki_dir):
    return git_wiki_dir


@pytest.fixture()
def alice(client, wiki_dir, monkeypatch, smtp):
    """Signed in as alice, on a wiki that sends mail: notify's alice, bob,
    carol (a viewer) and dan; alice, bob and dan are in dev."""
    groups = {"alice": {"groups": "dev"}, "bob": {"groups": "dev"}, "dan": {"groups": "dev"}}
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS",
                        {name: {**USER_SETTINGS.get(name, {}), **groups.get(name, {})} for name in USERS})
    monkeypatch.setattr(settings, "BASE_URL", BASE)
    monkeypatch.setattr(settings, "ENV", {"ZONE_SMTP_HOST": "127.0.0.1", "ZONE_SMTP_PORT": str(smtp.server_address[1]),
                                          "ZONE_SMTP_TLS": "none", "ZONE_MAIL_FROM": "wiki@example.org"})
    login(client, "alice")
    return client


def tell(client, slug, **form):
    """Tell… sent: where it leads back to, and what it says there."""
    resp = client.post(f"/tell/{slug}", data=form, headers=HOST)
    if resp.status_code != 303:
        return resp.status_code, {}
    loc = urlsplit(resp.headers["Location"])
    return loc.path, {k: v[0] for k, v in parse_qs(loc.query, keep_blank_values=True).items()}


def told_rows(client):
    """Updates' rows for pages one was told of: (title, who, where it leads, the line)."""
    html = client.get("/updates", headers=HOST).get_data(as_text=True)
    return re.findall(r'<li class="updates-row updates-mention"[^>]*><a class="updates-row-page" href="([^"]*)">([^<]*)</a>'
                      r'(?: <span class="updates-row-folder"[^>]*>[^<]*</span>)? '
                      r'<span class="updates-row-what"><strong>([^<]*)</strong> wants you to see this</span>.*?'
                      r'(?:<p class="updates-row-said">([^<]*)</p>)?</li>', html, re.S)


def test_tell_tells_who_reads_the_page_and_writes_nothing(alice, smtp, wiki_dir):
    mail_on(alice, "bob", "mentioned")
    save(alice, "main/roadmap", "# Roadmap\n\nQ1.\n")
    before, text = commit_messages(wiki_dir), (wiki_dir / "main/roadmap.md").read_text()
    where, said = tell(alice, "main/roadmap", user="bob, carol", note="Have a look\n  before Friday")
    assert (where, said) == ("/page/main/roadmap", {"told": "bob,carol"})
    # Nothing of the wiki: no commit, the page as it was.
    assert commit_messages(wiki_dir) == before and (wiki_dir / "main/roadmap.md").read_text() == text
    m = kept(wiki_dir, "bob")["main/roadmap"]
    assert (m["by"], m["told"], m["note"], "sha" in m) == ("alice", True, "Have a look before Friday", False)
    assert kept(wiki_dir, "carol")["main/roadmap"]["told"] and kept(wiki_dir, "alice") == {} and kept(wiki_dir, "dan") == {}
    # Mailed to who turned mentions on (bob; carol didn't).
    (to, mail), = mails(smtp, 1)
    mail = mail.replace("\r\n", "\n")
    assert to == "bob@example.org" and "Subject: alice wants you to see: Roadmap" in mail
    assert f"alice wants you to see this page on Zonewiki:\n\n  Roadmap\n  {BASE}/page/main/roadmap\n\nalice wrote: Have a look before Friday\n" in mail
    # On his Updates, counted, the page itself (not a place in it); a viewer has it too.
    login(alice, "bob")
    assert bell(alice) == 1 and told_rows(alice) == [("/page/main/roadmap", "Roadmap", "alice", "Have a look before Friday")]
    alice.get("/page/main/roadmap", headers=HOST)   # opening it reads it
    assert bell(alice) == 0 and kept(wiki_dir, "bob") == {}
    login(alice, "carol")
    assert told_rows(alice) == [("/page/main/roadmap", "Roadmap", "alice", "Have a look before Friday")]


def test_a_group_tells_each_member_who_reads_the_page(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n")
    assert tell(alice, "main/roadmap", group="dev") == ("/page/main/roadmap", {"told": "bob,dan"})
    assert kept(wiki_dir, "bob")["main/roadmap"]["told"] and kept(wiki_dir, "dan")["main/roadmap"]["told"]
    assert kept(wiki_dir, "carol") == {} and kept(wiki_dir, "alice") == {}
    # Without a line: the row says only who.
    login(alice, "dan")
    assert told_rows(alice) == [("/page/main/roadmap", "Roadmap", "alice", "")]


def test_only_who_reads_it_is_told(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n")
    save(alice, layout.own("alice", "diary"), "# Diary\n")
    # Someone who is no user, or a group she isn't in: nobody is told.
    # The page is told why by a code it says in its own words: no words of
    # an address are said as the wiki's.
    where, said = tell(alice, "main/roadmap", user="bob, zed")
    assert where == "/page/main/roadmap" and said == {"tell_error": "refused"}
    assert tell(alice, "main/roadmap", group="ops")[1] == {"tell_error": "refused"}
    assert tell(alice, "main/roadmap", user="", note="hi")[1] == {"tell_error": "none-named"}
    assert kept(wiki_dir, "bob") == {}
    # Her private page: nobody else reads it, so the menu has no Tell…, and the route tells nobody.
    assert tell(alice, layout.own("alice", "diary"), user="bob")[1] == {"tell_error": "nobody-else"}
    assert 'data-action="tell"' not in alice.get("/page/~/alice/home/diary", headers=HOST).get_data(as_text=True)
    assert kept(wiki_dir, "bob") == {}
    # bob about her private page, or a page that isn't there: not found, as if there were none.
    login(alice, "bob")
    assert tell(alice, layout.own("alice", "diary"), user="dan") == (404, {})
    assert tell(alice, "main/no-such-page", user="dan") == (404, {})
    assert kept(wiki_dir, "dan") == {}


def test_the_menu_offers_who_reads_the_page(alice):
    save(alice, "main/roadmap", "# Roadmap\n")
    html = alice.get("/page/main/roadmap", headers=HOST).get_data(as_text=True)
    assert '<button type="button" role="menuitem" data-action="tell">Tell…</button>' in html
    people = re.search(r'<datalist id="tell-people">(.*?)</datalist>', html).group(1)
    assert re.findall(r'value="([^"]*)"', people) == ["bob", "carol", "dan"]        # not herself
    groups = re.search(r'<datalist id="tell-groups">(.*?)</datalist>', html).group(1)
    assert groups == '<option value="dev">bob, dan</option>'


def test_the_page_says_who_was_told_only_of_who_reads_it(alice, wiki_dir):
    """Back from Tell…, the page says who was told by names the server
    hands its script: only who can be told of the page (the names in its
    Tell… dialog), all of them or none, so no words of a link are shown."""
    save(alice, "main/roadmap", "# Roadmap\n")
    told = lambda query: re.findall(r'data-told="([^"]*)"', alice.get(f"/page/main/roadmap?{query}", headers=HOST).get_data(as_text=True))
    assert told("told=bob,carol") == ["bob, carol"]
    for words in ("sign-in-again-at-zone-login-example", "bob,sign-in-again", "zed", "bob,alice", ""):
        assert told(f"told={words}") == [], words
    save(alice, layout.own("alice", "diary"), "# Diary\n")                     # nobody else reads it
    assert "data-told" not in alice.get("/page/~/alice/home/diary?told=bob", headers=HOST).get_data(as_text=True)


def test_an_assistant_tells_for_its_user(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n")
    save(alice, layout.own("alice", "diary"), "# Diary\n")
    before = commit_messages(wiki_dir)
    text, err = tool(alice, "tell", slug="main/roadmap", to=["bob"], groups=["dev"], note="Q1 is in")
    assert not err and text.startswith("Told bob, dan that the user wants them to see ") and "/page/main/roadmap" in text
    assert kept(wiki_dir, "bob")["main/roadmap"]["note"] == "Q1 is in" and commit_messages(wiki_dir) == before
    text, err = tool(alice, "tell", slug="main/roadmap", to=["zed"])
    assert err and "zed" in text
    # bob's assistant doesn't find her private page; a viewer's assistant tells nobody.
    text, err = tool(alice, "tell", token="bob-token", slug=layout.own("alice", "diary"), to=["dan"])
    assert err and text.startswith("No page") and kept(wiki_dir, "dan").get(layout.own("alice", "diary")) is None
    text, err = tool(alice, "tell", token="carol-token", slug="main/roadmap", to=["dan"])
    assert err and kept(wiki_dir, "dan")["main/roadmap"]["by"] == "alice"
