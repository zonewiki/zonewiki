"""Move folder… on the folder view (docs/spec/navigation.md, The folder
view): a folder's pages to a path in a space the asker writes in, by the
assistant's folder move (rename_page on a folder), asked first as it is,
the yes tied to the question shown. The wiki is test_space_moves.py's:
alice is in dev and ops, carol in dev, bob in ops, vera (a viewer) in dev;
dana is an admin in neither, erin an editor in neither."""

import html
import re

from tests import layout
from tests.conftest import HOST, space_of
from tests.test_space_moves import commit_all, confirm_of, git, mcp, query, sign_in, wiki  # noqa: F401


def move(client, folder, space, path, **more):
    return client.post(f"/move-folder/{folder}", data={"space": space, "path": path, **more}, headers=HOST)


def dialog(client, resp):
    """The folder view a move went back to: its question, its refusal and
    the yes its form sends ("" for each it hasn't)."""
    body = client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
    part = body.split('id="folder-move-dialog"', 1)[1].split("</dialog>", 1)[0]
    found = [re.search(pattern, part) for pattern in (r'rename-ask" role="alert">([^<]*)<', r'class="rename-error">([^<]*)<',
                                                      r'name="confirmed" value="([^"]*)"')]
    return tuple(html.unescape(m.group(1)) if m else "" for m in found)


def commit(wiki, files):
    """The files (by path from the wiki's top) written and committed, in
    the repository of each space they are in."""
    for name, text in files.items():
        (wiki / name).parent.mkdir(parents=True, exist_ok=True)
        (wiki / name).write_text(text)
    for space in sorted({space_of(name) for name in files}):
        commit_all(wiki, "More pages", space)


def test_the_folder_view_offers_the_spaces_she_writes_in(client, wiki):
    body = client.get("/folder/main/notes", headers=HOST).get_data(as_text=True)
    assert "Move folder…" in body
    options = re.findall(r'<option value="([^"]*)"( selected)?>', body.split('id="folder-move-space"', 1)[1].split("</select>", 1)[0])
    assert options == [(layout.MAIN, " selected"), (layout.space("dev"), ""), (layout.space("ops"), ""), (layout.own("alice"), "")], options
    assert 'id="folder-move-path" value="notes"' in body
    # Not a space's own folder, nor where she only reads, nor for a viewer.
    assert "Move folder…" not in client.get(f"/folder/{layout.space('dev')}", headers=HOST).get_data(as_text=True)
    sign_in(client, "vera")
    assert "Move folder…" not in client.get("/folder/main/notes", headers=HOST).get_data(as_text=True)


def test_a_move_to_other_people_asks_as_the_assistants_does_and_its_yes_moves(client, wiki):
    commit(wiki, {"main/plans.md": "# Plans\n\nSee [[notes/a]].\n", layout.space("dev", "roadmap.md"): "# Roadmap\n\nSee [[/main/notes/a]].\n"})
    resp = move(client, "main/notes", layout.space("dev"), "notes")
    assert query(resp, "move_to") == layout.space("dev", "notes") and (wiki / "main/notes/a.md").exists()
    asked, refused, yes = dialog(client, resp)
    told = mcp(client, "alice", "rename_page", slug="main/notes/", new_slug=layout.space("dev", "notes"))
    assert asked and not refused and told.startswith(f"Not moved: {asked} ") and yes == confirm_of(told), (asked, told)
    # A yes to another folder, or to another question, asks again.
    for wrong in ("dev/other#" + yes.split("#")[1], layout.space("dev", "notes"), "dev/notes#000000000000"):
        assert dialog(client, move(client, "main/notes", layout.space("dev"), "notes", confirmed=wrong))[0] == asked, wrong
    assert (wiki / "main/notes/a.md").exists()
    resp = move(client, "main/notes", layout.space("dev"), "notes", confirmed=yes)
    assert resp.headers["Location"] == f"/folder/{layout.space('dev', 'notes')}"
    assert (wiki / layout.space("dev", "notes/a.md")).exists() and not (wiki / "main/notes").exists()
    assert git(wiki, "log", "-1", "--format=%s") == "Move the folder main/notes/ to another space"
    # Links follow only where every reader sees where the pages went.
    assert "[[/dev/notes/a]]" in (wiki / layout.space("dev", "roadmap.md")).read_text()
    assert "[[notes/a]]" in (wiki / "main/plans.md").read_text()


def test_a_folder_moved_in_its_space_asks_nothing(client, wiki):
    resp = move(client, "main/notes", layout.MAIN, "papers")
    assert resp.headers["Location"] == "/folder/main/papers" and (wiki / "main/papers/a.md").exists()


def test_a_yes_to_a_question_changed_since_asks_again(client, wiki):
    resp = move(client, "main/notes", layout.space("dev"), "notes")
    asked, _, yes = dialog(client, resp)
    commit(wiki, {"main/notes/c.md": "# C\n"})
    again, _, newer = dialog(client, move(client, "main/notes", layout.space("dev"), "notes", confirmed=yes))
    assert again and newer != yes and (wiki / "main/notes/c.md").exists()
    assert move(client, "main/notes", layout.space("dev"), "notes", confirmed=newer).headers["Location"] == f"/folder/{layout.space('dev', 'notes')}"
    assert (wiki / layout.space("dev", "notes/c.md")).exists()


def test_who_isnt_in_the_space_is_refused_as_for_a_space_that_isnt(client, wiki):
    """bob (in ops alone), dana (an admin in neither) and carol (in dev
    alone) move into a space they aren't in: refused, in the words of a
    space no one has, nothing moved."""
    commit(wiki, {layout.space("ops", "sub/x.md"): "# X\n", layout.space("dev", "sub/y.md"): "# Y\n"})
    for who, folder, space in (("bob", layout.space("ops", "sub"), "dev"), ("dana", "main/notes", "dev"),
                               ("carol", layout.space("dev", "sub"), "ops"), ("bob", "main/notes", "dev")):
        sign_in(client, who)
        there = move(client, folder, layout.space(space), "sub", confirmed=f"{layout.space(space)}/sub#0")
        none = move(client, folder, layout.space("nothere"), "sub", confirmed=f"{layout.space('nothere')}/sub#0")
        assert there.status_code == none.status_code == 302, who
        said = dialog(client, there)
        assert said[1] and said == dialog(client, none) and space not in said[1], (who, said)
        assert query(there, "move_to") == layout.space(space, "sub")
    assert (wiki / "main/notes/a.md").exists() and (wiki / layout.space("ops", "sub/x.md")).exists()


def test_a_folder_she_doesnt_see_is_no_folder(client, wiki):
    """erin, in neither space, moves dev's folder: answered as a folder that
    isn't there."""
    commit(wiki, {layout.space("dev", "sub/y.md"): "# Y\n"})
    sign_in(client, "erin")
    there, none = move(client, layout.space("dev", "sub"), layout.MAIN, "mine"), move(client, layout.space("nothere", "sub"), layout.MAIN, "mine")
    assert there.status_code == none.status_code == 404
    assert there.get_data(as_text=True).replace("dev", "nothere") == none.get_data(as_text=True)
    assert (wiki / layout.space("dev", "sub/y.md")).exists()


def test_a_viewer_moves_nothing(client, wiki):
    sign_in(client, "vera")
    resp = move(client, "main/notes", layout.MAIN, "papers")
    assert resp.status_code == 403 and (wiki / "main/notes/a.md").exists()


def test_a_spaces_own_folder_isnt_moved_by_hand(client, wiki):
    """The view offers no Move folder… for a space's own folder (its home
    page among its pages); a form sent by hand moves none of it either,
    asked or with a yes."""
    for folder in (layout.space("dev"), layout.own("alice")):
        commit(wiki, {f"{folder}/x.md": "# X\n"})
        resp = move(client, folder, layout.MAIN, "elsewhere")
        assert resp.status_code == 400, (folder, resp.headers.get("Location"))
        assert (wiki / f"{folder}/x.md").exists()


def test_sharing_mode_moves_nothing_and_tells_nothing(client, wiki):
    """The question names a folder's first page A-Z, the assistant's words:
    in sharing mode, a screen shown to others, it could name a noshare page
    the view hides. So Move folder... isn't there, the route is refused as
    Tell's is, before the move is tried (a form sent by hand moves no
    noshare page along, asked or not), and a link back with move_to puts no
    question."""
    commit(wiki, {"main/notes/a.md": "---\ntags: noshare\n---\n# A\n"})
    client.set_cookie("zone-sharing", "1")
    for space, path in ((layout.MAIN, "papers"), (layout.space("dev"), "notes")):
        resp = move(client, "main/notes", space, path)
        assert resp.status_code == 404, (space, resp.headers.get("Location"))
    assert (wiki / "main/notes/a.md").exists() and not (wiki / "main/papers").exists()
    body = client.get(f"/folder/main/notes?move_to={layout.space('dev', 'notes')}", headers=HOST).get_data(as_text=True)
    assert "notes/a" not in body and "folder-move-dialog" not in body and "Move folder…" not in body


def test_a_top_folder_is_refused_alike_whatever_is_there(client, wiki):
    """bob, in ops alone: a space's own folder, and the folders above it,
    are refused by their names alone, the same bytes whether the space or
    its user is there, his or not. So is a name in another case, which is
    no space's: 404 with ops there or not."""
    sign_in(client, "bob")
    answers = {folder: move(client, folder, layout.MAIN, "elsewhere")
               for folder in ("", "~", "~/bob", layout.MAIN, layout.space("dev"), layout.space("ops"), layout.space("nothere"),
                              layout.own("alice"), layout.own("bob"), layout.own("nobody"))}
    assert {(r.status_code, r.get_data()) for r in answers.values()} == {(400, answers[""].get_data())}, [(f, r.status_code) for f, r in answers.items() if r.status_code != 400]
    answers = {folder: move(client, folder, layout.MAIN, "elsewhere") for folder in ("Nothere", "Ops", "Dev", "~/Alice/Home", "~/Nobody/Home")}
    assert {(r.status_code, r.get_data()) for r in answers.values()} == {(404, answers["Nothere"].get_data())}, [(f, r.status_code) for f, r in answers.items()]
    assert (wiki / layout.space("dev", "roadmap.md")).exists()


def test_an_empty_folder_name_is_refused_in_the_operations_words(client, wiki):
    """No folder given in the main space: the dialog opens again with the
    move's refusal, not as if nothing had been sent."""
    resp = move(client, "main/notes", layout.MAIN, " / ")
    assert query(resp, "move_to") == "" and dialog(client, resp)[1], resp.headers["Location"]
    assert (wiki / "main/notes/a.md").exists()


def test_a_top_folder_spelt_as_the_wiki_folds_it_is_no_space(client, wiki):
    """A space's top is told by its name's exact bytes on format 4
    (place.StoreOf): opſ (ops as EqualFold folds it, ſ as s) names no
    space, so its move, and that of a folder in it, answers 404 as zzqſ's
    (whose fold names no space) does, telling nothing of ops; nothing of
    ops moves, and its view offers no Move folder…"""
    commit(wiki, {layout.space("ops", "x.md"): "# X\n", layout.space("ops", "sub/y.md"): "# Y\n"})
    for folder in ("opſ", "opſ/sub"):
        resp, none = move(client, folder, layout.MAIN, "elsewhere"), move(client, folder.replace("op", "zzq"), layout.MAIN, "elsewhere")
        assert resp.status_code == 404, (folder, resp.status_code, resp.headers.get("Location"))
        assert resp.get_data() == none.get_data(), folder
    assert (wiki / layout.space("ops", "x.md")).exists() and (wiki / layout.space("ops", "sub/y.md")).exists()
    assert not (wiki / "main/elsewhere").exists()
    assert "Move folder…" not in client.get("/folder/opſ", headers=HOST).get_data(as_text=True)
