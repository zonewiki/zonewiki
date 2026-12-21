"""A new space's import (A new space's import in docs/spec/routes.md): the
home of a made space, a private space or the personal space that holds no
page besides its home offers Import pages, with that space chosen on the
form, to who may write there; one page more in the space, and it goes.
And the form's private:<space>, which imports into a private space of the
asker's and never into anyone else's.

The wiki of test_spaces_own.py: alice, bob and carol are editors, dana an
admin, vera a viewer."""

import re

from tests import layout
from tests.conftest import HOST, notes_zip
from tests.test_import import import_id, upload
from tests.test_spaces_own import git, sign_in, until, wiki  # noqa: F401  (wiki: the fixture)

BOX = 'class="space-import"'


def body(resp):
    return resp.data.decode()


def offer(client, slug):
    """The box's link on the page slug, None without the box."""
    resp = client.get(f"/page/{slug}", headers=HOST)
    assert resp.status_code == 200, slug
    text = body(resp)
    if BOX not in text:
        return None
    box = text.split(BOX, 1)[1].split("</aside>", 1)[0]
    return re.search(r'href="([^"]+)"', box).group(1)


def made_garden(client):
    """alice makes the garden, bob writing in it, carol reading; its home made."""
    sign_in(client, "alice")
    assert client.post("/spaces", data={"name": "garden", "title": "The garden", "members": "bob, carol:reads"},
                       headers=HOST).status_code == 303
    assert until(lambda: client.get("/groups/garden", headers=HOST).status_code == 302)


def made_journal(client):
    sign_in(client, "alice")
    assert client.post("/spaces", data={"for": "me", "name": "journal", "title": "Journal", "members": ""},
                       headers=HOST).status_code == 303
    assert until(lambda: client.get("/private/journal", headers=HOST).headers.get("Location", "").startswith("/page/"))


def test_a_new_made_spaces_home_offers_an_import_to_who_writes_there(client, wiki):
    made_garden(client)
    home = layout.space("garden", "index")
    assert offer(client, home) == "/import?for=group%3Agarden"
    form = body(client.get("/import?for=group%3Agarden", headers=HOST))
    assert '<option value="group:garden" selected>' in form
    sign_in(client, "bob")
    assert offer(client, home) == "/import?for=group%3Agarden"
    for who in ("carol", "dana"):   # reads it alone; an admin who isn't in it
        sign_in(client, who)
        resp = client.get(f"/page/{home}", headers=HOST)
        assert resp.status_code in (200, 404) and BOX not in body(resp), who
    sign_in(client, "alice")
    client.set_cookie("zone-sharing", "1")
    assert offer(client, home) is None, "not in sharing mode"
    client.delete_cookie("zone-sharing")


def test_one_page_more_in_the_space_and_the_offer_goes(client, wiki):
    made_garden(client)
    home = layout.space("garden", "index")
    assert offer(client, home)
    (wiki / layout.space("garden", "plans.md")).write_text("# Plans\n")
    assert offer(client, home) is None
    # A subfolder's page is the space's too.
    (wiki / layout.space("garden", "plans.md")).unlink()
    (wiki / layout.space("garden", "beds")).mkdir()
    (wiki / layout.space("garden", "beds/north.md")).write_text("# North\n")
    assert offer(client, home) is None


def test_the_offer_stays_while_only_the_home_is_written(client, wiki):
    made_garden(client)
    (wiki / layout.space("garden", "index.md")).write_text("# The garden\n\nOur vegetable patch.\n")
    assert offer(client, layout.space("garden", "index")) == "/import?for=group%3Agarden"


def test_a_private_spaces_home_and_the_personal_ones(client, wiki):
    made_journal(client)
    assert offer(client, layout.page(layout.private("alice", "journal"), "index")) == "/import?for=private%3Ajournal"
    # The personal space is asked alone: the journal's pages aren't its.
    client.get("/private", headers=HOST)
    (wiki / layout.private("alice", "journal", "day.md")).write_text("# Day\n")
    assert offer(client, layout.page(layout.private("alice", "journal"), "index")) is None
    assert offer(client, layout.own("alice", "index")) == "/import?for=private"
    (wiki / layout.own("alice", "todo.md")).write_text("# Todo\n")
    assert offer(client, layout.own("alice", "index")) is None


def test_never_on_the_wikis_own_home_nor_another_page(client, wiki):
    sign_in(client, "alice")
    (wiki / layout.MAIN / "index.md").write_text("# Home\n\nHello.\n")
    assert offer(client, layout.page(layout.MAIN, "index")) is None
    sign_in(client, "carol")   # in dev
    assert offer(client, layout.space("dev", "notes")) is None


def test_an_import_into_a_private_space_goes_into_it_and_links_from_its_home(client, wiki):
    made_journal(client)
    form = body(client.get("/import?for=private%3Ajournal", headers=HOST))
    select = form.split('id="import-for"', 1)[1].split("</select>", 1)[0]
    assert re.findall(r'<option value="([^"]*)"', select) == ["", "private", "private:journal"]
    assert '<option value="private:journal" selected>' in select
    resp = upload(client, notes_zip({"vault/a.md": "# A\n"}), **{"for": "private:journal"})
    assert "~/alice/journal/my-vault/" in body(resp)
    applied = client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST)
    assert applied.status_code == 303
    assert (wiki / layout.private("alice", "journal", "my-vault/a.md")).exists()
    assert "[[~/alice/journal/my-vault/index|" in (wiki / layout.private("alice", "journal", "index.md")).read_text()
    assert offer(client, layout.page(layout.private("alice", "journal"), "index")) is None


def test_private_colon_names_only_the_askers_own_space(client, wiki):
    made_journal(client)
    sign_in(client, "bob")   # bob has no journal: the form doesn't choose one, nor alice's
    form = body(client.get("/import?for=private%3Ajournal", headers=HOST))
    assert "private:journal" not in form
    resp = upload(client, notes_zip({"vault/a.md": "# A\n"}), **{"for": "private:journal"})
    assert layout.private("alice", "journal") not in body(resp)
    assert not (wiki / layout.private("alice", "journal", "my-vault")).exists()
    # Nor is it read as the main space: a Space the asker can't choose is refused.
    assert resp.status_code == 400
    assert "choose another Space" in body(resp)
    assert 'name="id"' not in body(resp)
    assert not (wiki / layout.MAIN / "my-vault").exists()
