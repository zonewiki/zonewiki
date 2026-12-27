"""Delete for good… under Closed on Spaces (docs/spec/spaces.md, A space
deleted for good): who finds it on which row, its question, the word to
type, and the rows of a removed user's private spaces and home, which tell
an admin their name and owner alone.

The wiki of test_spaces_own.py: alice, bob and carol are editors, dana an
admin, vera a viewer."""

import re

import pytest

from tests import layout, settings
from tests import said as say
from tests.conftest import HOST, sign_in
from tests.test_private_spaces_own import make as make_private
from tests.test_spaces_own import USERS, body, confirmed_of, garden, make, page, set_members, space_file, until, wiki, write_space  # noqa: F401

TITLE = "Quillwort"   # alice's journal's title: in no answer to anyone else
SECRETS = (TITLE, "atticlist", "secretday")
CHANGED = "Nothing was deleted: something has changed since you were asked. This is the question as it is now."
GARDEN, JOURNAL, HOME = "/spaces/garden/delete", "/spaces/private/alice/journal/delete", "/spaces/private/alice/delete"


def end(client, route):
    """The space of route closed by who is signed in."""
    asked = body(client.post(route, headers=HOST))
    assert client.post(route, data={"confirmed": confirmed_of(asked)}, headers=HOST).status_code == 303, asked


def offers(client, route):
    """Spaces offers who is signed in the deletion route."""
    return f'action="{route}"' in page(client)


@pytest.fixture()
def closed(client, wiki):
    """alice's garden, which carol reads, and her journal, both closed."""
    garden(client, wiki)
    set_members(client, "garden", "alice:owns, bob:writes, carol:reads")
    make_private(client, "journal", TITLE)
    assert until(lambda: TITLE in page(client))
    assert client.post("/api/tasks/lists", json={"name": "atticlist", "for": "private:journal"}, headers=HOST).status_code == 201
    assert client.post(f"/api/save/{layout.private('alice', 'journal', 'secretday')}", data={"content": "# Day\n"}, headers=HOST).status_code == 200
    assert not offers(client, GARDEN) and not offers(client, JOURNAL), "open"
    for route in (GARDEN, JOURNAL, HOME, "/spaces/main/delete", "/spaces/dev/delete"):
        assert client.post(route, headers=HOST).status_code == 404, route
    end(client, "/spaces/garden/end")
    end(client, "/spaces/private/alice/journal/end")
    assert until(lambda: offers(client, GARDEN) and offers(client, JOURNAL))
    return wiki


def without_alice(client, monkeypatch):
    """alice removed from the settings; dana signed in."""
    monkeypatch.setattr(settings, "USERS", {n: u for n, u in USERS.items() if n != "alice"})
    sign_in(client, "dana")


def test_who_is_offered_and_does_it(client, closed):
    """Its owner and an admin; to a member, a reader, another user, a viewer
    and a visitor there is nothing to see or to ask."""
    for who in ("bob", "carol", "vera", None):
        client.post("/logout", headers=HOST)
        if who:
            sign_in(client, who)
            text = page(client)
            assert "Delete for good" not in text and "journal" not in text, who
        for route in (GARDEN, JOURNAL, HOME):
            resp = client.post(route, headers=HOST)
            none = client.post(route.replace("garden", "nothere").replace("alice", "nobody"), headers=HOST)
            assert resp.status_code == {"vera": 403, None: 302}.get(who, 404) == none.status_code and resp.data == none.data, (who, route)
    sign_in(client, "dana")
    assert offers(client, GARDEN) and offers(client, JOURNAL) and not offers(client, HOME)
    assert client.post(HOME, headers=HOST).status_code == 404
    client.set_cookie("zone-sharing", "1")                                     # the same while sharing
    assert offers(client, GARDEN) and offers(client, JOURNAL)
    for route in (GARDEN, JOURNAL):
        assert "for good?" in body(client.post(route, headers=HOST)), route


def test_a_wrong_word_keeps_the_question_and_the_right_one_deletes(client, closed):
    sign_in(client, "alice")
    asked = client.post(JOURNAL, headers=HOST)
    text = body(asked)
    assert asked.status_code == 200 and f"Delete {TITLE} for good?" in text and "Type journal to delete it." in text
    wrong = client.post(JOURNAL, data={"confirmed": confirmed_of(text), "typed": "jurnal"}, headers=HOST)
    text = body(wrong)
    assert wrong.status_code == 400 and f"Nothing was deleted: to delete {TITLE} for good, type journal." in text
    assert f"Delete {TITLE} for good?" in text and 'name="typed"' in text and f'action="{JOURNAL}"' in text
    done = client.post(JOURNAL, data={"confirmed": confirmed_of(text), "typed": "journal"}, headers=HOST)
    text = body(done)
    assert done.status_code == 200 and f"{TITLE} is deleted for good." in text and f'action="{JOURNAL}"' not in text
    assert not (closed / layout.member_list("~alice/journal")).exists() and not (closed / layout.private("alice", "journal")).exists()
    assert client.post(JOURNAL, headers=HOST).status_code == 404
    text = body(client.post(GARDEN, headers=HOST))
    assert "Its name stays taken." in text
    done = body(client.post(GARDEN, data={"confirmed": confirmed_of(text), "typed": "garden"}, headers=HOST))
    assert "The garden is deleted for good." in done and "garden/delete" not in done
    assert "ended = erased" in space_file(closed, "garden") and "The garden" not in page(client)
    assert make(client, "garden").status_code == 409


def test_an_old_question_shows_the_new_one(client, closed):
    """A yes to the question as it was before the garden's list changed:
    nothing is deleted, and the question comes as it is now."""
    sign_in(client, "alice")
    old = confirmed_of(body(client.post(GARDEN, headers=HOST)))
    write_space(closed, "garden", space_file(closed, "garden").replace("carol:reads", "carol:writes"))
    assert until(lambda: confirmed_of(body(client.post(GARDEN, headers=HOST))) != old)
    again = client.post(GARDEN, data={"confirmed": old, "typed": "garden"}, headers=HOST)
    text = body(again)
    assert again.status_code == 200 and CHANGED in text and "Delete The garden for good?" in text and confirmed_of(text) != old
    assert (closed / layout.space("garden")).exists()


def test_an_admin_is_told_name_and_owner_alone(client, closed, monkeypatch):
    """alice's closed journal as an admin finds it, and once she is removed
    her journal and her home: no title, list or page of hers in the page's
    source, a question, a refusal, an answer or the server's log, from
    where dana signs in."""
    before = len(client.live.log.read_text())
    sign_in(client, "dana")
    seen = [page(client), body(client.post(JOURNAL, headers=HOST))]
    assert "Delete the private space journal of alice for good?" in seen[1]
    without_alice(client, monkeypatch)
    assert until(lambda: offers(client, HOME))
    text = say.signs(page(client))
    rows = re.findall(r'<li data-private-space="[^"]*" data-owner="alice">.*?</li>', text, re.S)
    words = [" ".join(re.sub(r"<[^>]+>", " ", row).split()) for row in rows]
    assert words == ["[private] home of alice (removed) Delete for good…", "[private] journal private space of alice (removed) Delete for good…"]
    seen.append(text)
    for route, word, name in ((JOURNAL, "journal", "The private space journal of alice"), (HOME, "alice", "The home of alice")):
        text = body(client.post(route, headers=HOST))
        assert "Until you delete it, a user added again under the name alice gets it back." in text
        wrong = body(client.post(route, data={"confirmed": confirmed_of(text), "typed": "x"}, headers=HOST))
        done = body(client.post(route, data={"confirmed": confirmed_of(wrong), "typed": word}, headers=HOST))
        assert f"{name} is deleted for good." in done and f'action="{route}"' not in done
        seen += [text, wrong, done]
    log = client.live.log.read_text()[before:]
    for line in ("dana deleted the space ~alice/journal for good", "dana deleted the space ~alice for good"):
        assert line in log
    for text in (*seen, log):
        assert not [s for s in SECRETS if s in text]
    assert not (closed / layout.private("alice", "home")).exists()


def test_a_user_added_again_has_no_row_and_keeps_everything(client, closed, monkeypatch):
    without_alice(client, monkeypatch)
    assert until(lambda: offers(client, HOME))
    yes = confirmed_of(body(client.post(HOME, headers=HOST)))
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    assert until(lambda: not offers(client, HOME))
    assert client.post(HOME, data={"confirmed": yes, "typed": "alice"}, headers=HOST).status_code == 404
    sign_in(client, "alice")
    assert offers(client, JOURNAL)


def test_a_space_closed_for_good_can_be_deleted(client, wiki):
    garden(client, wiki)
    write_space(wiki, "garden", space_file(wiki, "garden") + "ended = private\n")
    assert until(lambda: offers(client, GARDEN)) and not offers(client, "/spaces/garden/restore")
    text = body(client.post(GARDEN, headers=HOST))
    assert "is deleted for good." in body(client.post(GARDEN, data={"confirmed": confirmed_of(text), "typed": "garden"}, headers=HOST))
