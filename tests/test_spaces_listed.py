"""A listed space (docs/spec/users.md, A listed space): its owners mark
it Listed under Manage… on Spaces, and every user who isn't in it sees
its name, its title and its owners there, in Listed spaces, and nothing
else of it; an admin turns listing off for the wiki (listed-spaces, the
Admin page's Wiki tab), and then no space is shown to who isn't in it.

The users of test_spaces_own.py: alice, bob and carol are editors, dana
an admin, vera a viewer. alice owns the space garden, bob writes in it,
vera reads it; carol and dana are outside it."""

import pytest

from tests.conftest import HOST, sign_in
from tests.test_spaces_own import body, page, space_file, until, wiki, write_space  # noqa: F401 (wiki: the fixture)

GARDEN = "title = Garden beds\nmembers = alice:owns, bob:writes, vera:reads\n"


def listed_section(text):
    """Listed spaces on /spaces, "" where there is none."""
    if 'id="listed-spaces"' not in text:
        return ""
    return text.split('id="listed-spaces"', 1)[1].split("</ul>", 1)[0]


def mark(client, space, on):
    return client.post(f"/spaces/{space}/listed", data={"listed": "yes"} if on else {}, headers=HOST)


def test_an_owner_lists_a_space_and_every_user_sees_its_name_title_and_owners(client, wiki):
    write_space(wiki, "garden", GARDEN)
    sign_in(client, "alice")
    text = page(client)
    assert 'action="/spaces/garden/listed"' in text and "Every user sees its title, name and owners here" in text
    resp = mark(client, "garden", True)
    assert resp.status_code == 303 and "listed = yes" in space_file(wiki, "garden")
    assert "Listed Garden beds" in page(client, resp.headers["Location"])
    assert 'value="yes" checked> Listed' in page(client) and "listed it" in page(client)   # Manage…, and its Changes
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))
    text = page(client)
    row = listed_section(text).split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    assert "Garden beds" in row and "(garden)" in row and "owned by alice" in row
    for other in ("bob", "vera", "pages", "people", "href", "writes", "reads"):
        assert other not in row.replace("[people]", ""), other      # the row's icon
    assert text.replace(listed_section(text), "").count("Garden beds") == 0 and "garden" not in text.replace(listed_section(text), "")
    sign_in(client, "dana")                         # an admin sees it under Other spaces, as before
    text = page(client)
    assert listed_section(text) == "" and 'space-listed"> · listed<' in text.split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    sign_in(client, "alice")
    assert mark(client, "garden", False).status_code == 303 and "listed" not in space_file(wiki, "garden")
    sign_in(client, "carol")
    assert until(lambda: "garden" not in page(client).lower())


@pytest.mark.parametrize("who,status", [("bob", 403), ("vera", 403), ("dana", 403), ("carol", 404)])
def test_only_its_owners_list_a_space(client, wiki, who, status):
    """A member who writes, one who reads, an admin outside it: refused,
    and offered no switch; to who is outside it there is no such space."""
    write_space(wiki, "garden", GARDEN)
    sign_in(client, who)
    assert 'action="/spaces/garden/listed"' not in page(client)
    resp = mark(client, "garden", True)
    assert resp.status_code == status
    assert "listed" not in space_file(wiki, "garden")
    if who == "carol":
        assert "garden" not in body(resp).lower()
        assert body(mark(client, "nothere", True)) == body(resp)


def test_an_editor_who_reads_it_doesnt_list_it(client, wiki):
    write_space(wiki, "porch", "members = alice:owns, carol:reads\n")
    sign_in(client, "carol")
    assert mark(client, "porch", True).status_code == 403 and "listed" not in space_file(wiki, "porch")


def test_the_main_space_and_a_personal_one_are_never_listed(client, wiki):
    sign_in(client, "dana")
    before = space_file(wiki, "main")
    assert mark(client, "main", True).status_code == 400 and space_file(wiki, "main") == before
    sign_in(client, "alice")
    assert mark(client, "~alice", True).status_code == 404


def test_the_admin_turns_listing_off_and_on(client, wiki):
    write_space(wiki, "garden", GARDEN + "listed = yes\n")
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))
    assert client.post("/admin/wiki/listed-spaces", data={}, headers=HOST).status_code == 404     # not an admin
    sign_in(client, "dana")
    assert 'name="listed" value="yes" checked' in page(client, "/admin/wiki")
    resp = client.post("/admin/wiki/listed-spaces", data={}, headers=HOST)
    assert resp.status_code == 303 and "listed-spaces = no" in (wiki / ".zone/config").read_text()
    assert "no longer" in page(client, resp.headers["Location"])
    sign_in(client, "carol")
    assert until(lambda: "garden" not in page(client).lower())
    sign_in(client, "alice")
    text = page(client)
    assert 'action="/spaces/garden/listed"' not in text and "space-listed" not in text
    resp = mark(client, "garden", False)
    assert resp.status_code == 400 and "turned listed spaces off" in body(resp)
    assert "listed = yes" in space_file(wiki, "garden")
    sign_in(client, "dana")
    assert client.post("/admin/wiki/listed-spaces", data={"listed": "yes"}, headers=HOST).status_code == 303
    assert "listed-spaces" not in (wiki / ".zone/config").read_text()
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))


@pytest.mark.parametrize("text", ["listed = yes\nended = yes\n", "listed = yes\ncolour = green\n", "listed = often\n"],
                         ids=["ended", "unknown key", "neither yes nor no"])
def test_an_ended_space_and_one_whose_file_cant_be_read_are_not_listed(client, wiki, text):
    write_space(wiki, "garden", GARDEN + text)
    write_space(wiki, "porch", "title = The porch\nmembers = alice:owns\nlisted = yes\n")
    sign_in(client, "carol")
    assert until(lambda: "The porch" in listed_section(page(client)))
    assert "garden" not in page(client).lower()


def test_a_space_is_listed_in_sharing_mode_too(client, wiki):
    write_space(wiki, "garden", GARDEN + "listed = yes\n")
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))
    client.set_cookie("zone-sharing", "1")
    assert "Garden beds" in listed_section(page(client))
    assert client.post("/spaces/garden/ask", headers=HOST).status_code == 303


def test_owners_through_a_group_or_admins_are_not_named(client, wiki):
    """A group's people and who is an admin are seen by no other user
    (Groups): a listed space owned through @dev or admins names neither."""
    write_space(wiki, "garden", "title = Garden beds\nmembers = alice:owns, @dev:owns, admins:owns\nlisted = yes\n")
    sign_in(client, "bob")
    assert until(lambda: "Garden beds" in listed_section(page(client)))
    row = listed_section(page(client)).split('data-space="garden"', 1)[1].split("</li>", 1)[0]
    assert "alice" in row
    for hidden in ("carol", "dana", "dev"):
        assert hidden not in row.replace("(garden)", ""), hidden


def archive(client, space, yes):
    return client.post(f"/spaces/{space}/archive", data={"archived": "yes" if yes else "no"}, headers=HOST)


def test_an_archived_space_is_not_listed_and_comes_back_listed_when_unarchived(client, wiki):
    """Archived, a listed space keeps its listed in its file and is shown
    to nobody outside it, as one never listed; unarchived, it is listed
    again as before."""
    write_space(wiki, "garden", GARDEN + "listed = yes\n")
    write_space(wiki, "porch", "title = The porch\nmembers = alice:owns\nlisted = yes\n")
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))
    sign_in(client, "alice")
    assert archive(client, "garden", True).status_code == 303
    assert "listed = yes" in space_file(wiki, "garden") and "archived = yes" in space_file(wiki, "garden")
    sign_in(client, "carol")
    assert until(lambda: "garden" not in page(client).lower())
    assert "The porch" in listed_section(page(client))
    assert body(mark(client, "garden", True)) == body(mark(client, "nothere", True))
    sign_in(client, "alice")
    assert archive(client, "garden", False).status_code == 303
    assert "listed = yes" in space_file(wiki, "garden") and "archived" not in space_file(wiki, "garden")
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))


def test_an_owner_switches_listed_while_archived_and_it_holds_once_unarchived(client, wiki):
    write_space(wiki, "garden", GARDEN + "archived = yes\n")
    sign_in(client, "alice")
    assert 'action="/spaces/garden/listed"' in page(client)
    assert mark(client, "garden", True).status_code == 303
    assert "listed = yes" in space_file(wiki, "garden") and "archived = yes" in space_file(wiki, "garden")
    sign_in(client, "carol")
    assert "garden" not in page(client).lower()
    sign_in(client, "alice")
    assert archive(client, "garden", False).status_code == 303
    sign_in(client, "carol")
    assert until(lambda: "Garden beds" in listed_section(page(client)))
