"""Import pages (Importing pages in docs/spec/editor.md): a zip of notes
uploaded in the browser waits, unpacked, in .zone/imports/<id>/ for its
uploader's Import or Cancel; the zip itself never stays. Who imports
where, what refuses an upload, and that the waiting folder goes in every
case: after Import, Cancel, a refusal, a second upload, an hour, a
restart."""

import json
import os
import re
import subprocess
import time
from datetime import datetime, timedelta, timezone
from io import BytesIO

import pytest

from tests import layout
from tests import settings
from tests.conftest import HOST, notes_zip, sign_in, write_page
from tests.test_git import git
from tests.test_list_owners import write_space

pytestmark = pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")

USERS = {name: (f"{name}-pw", "") for name in ("alice", "bob", "carol", "dana")}


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """alice in the group dev, bob, carol a viewer, dana an admin."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev"}, "carol": {"role": "viewer"},
                                                    "dana": {"role": "admin"}})
    write_space(git_wiki_dir, "dev", "members = alice:owns\n")
    return git_wiki_dir


def upload(client, zip_bytes=None, name="My Vault.zip", follow=True, **fields):
    """POST /import; followed (follow) to its report, where it leads."""
    data = {**fields, "file": (BytesIO(notes_zip() if zip_bytes is None else zip_bytes), name)}
    return client.post("/import", data=data, headers=HOST, follow_redirects=follow)


def waiting(wiki):
    """The waiting imports' folders, and every file under them."""
    root = wiki / ".zone/imports"
    if not root.exists():
        return {}
    return {d.name: sorted(p.relative_to(d).as_posix() for p in d.rglob("*") if p.is_file())
            for d in root.iterdir()}


def import_id(resp):
    ids = set(re.findall(r'name="id" value="([0-9a-f]{32})"', resp.get_data(as_text=True)))
    assert len(ids) == 1, resp.get_data(as_text=True)[:2000]
    return ids.pop()


def test_a_private_import_shows_its_report_and_imports_on_import(client, wiki):
    sign_in(client, "alice")
    resp = upload(client, **{"for": "private"})
    body = resp.get_data(as_text=True)
    assert resp.status_code == 200, body[:500]
    assert "Import “My Vault”" in body and "<strong>2 pages</strong>" in body and "<strong>1 file</strong>" in body
    assert "It is an Obsidian vault" in body   # its .obsidian/ left out, but seen
    assert "<code>~/alice/home/my-vault/</code>" in body
    # Nothing in the wiki yet; what waits is what was unpacked, never the zip.
    assert not (wiki / layout.own("alice", "my-vault")).exists()
    id = import_id(resp)
    assert waiting(wiki) == {id: ["import.json", "notes/My Vault/Garden.md", "notes/My Vault/Roses.md",
                                  "notes/My Vault/pic.png"]}
    assert json.loads((wiki / ".zone/imports" / id / "import.json").read_text())["user"] == "alice"
    resp = client.post("/import/apply", data={"id": id}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == f"/page/{layout.own("alice", "my-vault/index")}"
    assert "[[my-vault/roses|Roses]]" in (wiki / layout.own("alice", "my-vault/garden.md")).read_text()
    assert (wiki / layout.uploads(layout.own("alice"), "pic.png")).read_bytes() == b"\x89PNG\r\n\x1a\n"
    assert git(wiki, "log", "-1", "--format=%s %an", space=layout.own("alice")) == "Import 2 pages and 1 file from My Vault alice\n"
    assert waiting(wiki) == {}
    assert client.get(f"/page/{layout.own("alice", "my-vault/index")}", headers=HOST).status_code == 200


def test_the_upload_leads_to_its_report_which_only_its_uploader_sees(client, wiki):
    """POST /import answers 303 to GET /import?id=, so a reload sends no zip
    again; that report is its uploader's alone, 404 to anyone else."""
    sign_in(client, "alice")
    resp = upload(client, follow=False, **{"for": "private"})
    assert resp.status_code == 303, resp.get_data(as_text=True)[:500]
    [id] = waiting(wiki)
    assert resp.headers["Location"] == f"/import?id={id}"
    resp = client.get(resp.headers["Location"], headers=HOST)
    body = resp.get_data(as_text=True)
    assert resp.status_code == 200 and "Import “My Vault”" in body and import_id(resp) == id
    assert "<strong>2 pages</strong>" in body and "It is an Obsidian vault" in body
    assert client.get("/import?id=" + "0" * 32, headers=HOST).status_code == 404
    assert client.get("/import?id=nonsense", headers=HOST).status_code == 404
    for who in ("bob", "dana"):   # an admin neither
        sign_in(client, who)
        assert client.get(f"/import?id={id}", headers=HOST).status_code == 404
    sign_in(client, "alice")
    assert client.post("/import/cancel", data={"id": id}, headers=HOST).status_code == 303
    assert client.get(f"/import?id={id}", headers=HOST).status_code == 404   # gone


def followed(client, resp):
    """What the form's script ends with: the progress its upload's answer
    names, asked until it says a report or why there is none."""
    assert resp.status_code == 200, resp.get_data(as_text=True)[:500]
    path = resp.get_json()["progress"]
    end = time.monotonic() + 30
    while time.monotonic() < end:
        resp = client.get(path, headers=HOST)
        if "step" not in resp.get_json():
            return path, resp
        time.sleep(0.02)
    raise AssertionError("the work on the zip didn't end")


def test_the_forms_script_is_answered_in_json(client, wiki):
    """Sent by js/importform.js (Accept: application/json): where to ask how
    far the work on the zip is, which its uploader alone may, and which ends
    with the report's address or the refusal with its status; what refuses the
    upload before that work is answered at once. All as JSON, no 303 or form."""
    sign_in(client, "alice")
    ask = {"Accept": "application/json", **HOST}
    data = lambda zipped=None: {"file": (BytesIO(zipped or notes_zip()), "My Vault.zip")}
    path, resp = followed(client, client.post("/import", data=data(), headers=ask))
    [id] = waiting(wiki)
    assert path == f"/import/progress?id={id}"
    assert resp.status_code == 200 and resp.get_json() == {"report": f"/import?id={id}"}
    assert client.get(f"/import?id={id}", headers=HOST).status_code == 200
    sign_in(client, "bob")
    assert client.get(path, headers=HOST).status_code == 404
    sign_in(client, "alice")
    path, resp = followed(client, client.post("/import", data=data(b"just some text, no zip"), headers=ask))
    assert resp.status_code == 400 and "not a zip of notes" in resp.get_json()["error"]
    resp = client.get(path.replace("/progress", ""), headers=HOST)   # the page reloaded: the form with why
    assert resp.status_code == 400 and "not a zip of notes" in resp.get_data(as_text=True)
    assert waiting(wiki) == {}
    path, resp = followed(client, client.post("/import", data=data(), headers=ask))
    [id] = waiting(wiki)
    client.post("/import/apply", data={"id": id}, headers=HOST)
    resp = client.post("/import", data=data(), headers=ask)   # my-vault is there now
    assert resp.status_code in (400, 409) and "is there already" in resp.get_json()["error"]
    for gone in (path, f"/import?id={id}"):   # imported
        resp = client.get(gone, headers=HOST)
        assert resp.status_code == 404 and "isn't waiting any more" in resp.get_data(as_text=True)


def test_the_report_is_the_uploads_not_converted_again(client, wiki):
    """GET /import?id= shows what the upload's conversion found (import.json),
    not a second conversion: notes changed in the waiting folder meanwhile
    change the report only at Import, which converts again."""
    sign_in(client, "alice")
    id = import_id(upload(client, notes_zip({"My Vault/Garden.md": "See [[Nowhere]].\n", "My Vault/Roses.md": "Red.\n"})))
    notes = wiki / ".zone/imports" / id / "notes/My Vault"
    (notes / "Tulips.md").write_text("Yellow ones.\n")
    (notes / "Garden.md").write_text("# Garden\n")
    body = client.get(f"/import?id={id}", headers=HOST).get_data(as_text=True)
    assert "<strong>2 pages</strong>" in body and "Links to nothing" in body and "Nowhere" in body
    assert client.post("/import/apply", data={"id": id}, headers=HOST).status_code == 303
    assert (wiki / "main/my-vault/tulips.md").exists()


def test_a_groups_import_and_one_into_the_shared_wiki(client, wiki):
    sign_in(client, "alice")
    resp = upload(client, **{"for": "group:dev"})
    assert "<code>dev/my-vault/</code>" in resp.get_data(as_text=True)
    assert client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST).headers["Location"] == \
        f"/page/{layout.space("dev", "my-vault/index")}"
    assert (wiki / layout.space("dev", "my-vault/roses.md")).exists() and (wiki / layout.uploads(layout.space("dev"), "pic.png")).exists()
    # A group he isn't in is no choice, and refused: never read as the shared wiki.
    sign_in(client, "bob")
    resp = upload(client, folder="Notes/From Home", **{"for": "group:dev"})
    assert resp.status_code == 400 and "choose another Space" in resp.get_data(as_text=True)
    assert waiting(wiki) == {}
    resp = upload(client, folder="Notes/From Home")
    assert "<code>main/notes/from-home/</code>" in resp.get_data(as_text=True)
    assert client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST).status_code == 303
    assert (wiki / "main/notes/from-home/garden.md").exists() and (wiki / layout.uploads(layout.MAIN, "pic.png")).exists()
    assert "[[notes/from-home/index|My Vault]]" in (wiki / "main/index.md").read_text()


def test_a_dokuwikis_data_folder_is_imported_as_one(client, wiki):
    sign_in(client, "alice")
    zip_bytes = notes_zip({"data/pages/start.txt": "====== Team Wiki ======\nSee [[wiki:intro]].\n",
                           "data/pages/wiki/intro.txt": "===== Intro =====\n{{:pic.png?100|A pic}} //hi//\n",
                           "data/pages/wiki/blocks.txt": "  * one\n    - two\n^ A ^ B ^\n| 1 | ::: |\n"
                                                         "<code python>\nx = 1\n</code>\nSee((a note)).\n",
                           "data/media/pic.png": b"\x89PNG\r\n\x1a\n", "data/attic/start.1.txt.gz": b"old"})
    resp = upload(client, zip_bytes, name="team.zip", folder="team")
    body = resp.get_data(as_text=True)
    assert resp.status_code == 200, body[:500]
    # Named after the zip, not its one folder data/.
    assert "Import “team”" in body and "It is a DokuWiki" in body
    assert "<strong>2 pages</strong>" in body and "<strong>1 file</strong>" in body
    assert client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST).status_code == 303
    assert (wiki / "main/team/wiki/intro.md").read_text() == "# Intro\n![A pic|100](/_assets/pic.png) *hi*\n"
    assert (wiki / "main/team/wiki/blocks.md").read_text() == (
        "# blocks\n\n- one\n  1. two\n\n| A | B |\n|---|---|\n| 1 |  |\n\n```python\nx = 1\n```\n\n"
        "See[^1].\n\n[^1]: a note\n")
    index = (wiki / "main/team/index.md").read_text()
    assert index.startswith("# Team Wiki\nSee [[team/wiki/intro|Intro]].\n\nImported from a DokuWiki: 2 pages.")
    assert "## Lost on the way\n\n- `pages/wiki/blocks.txt`: `:::` or `||`, a merged table cell, is an empty cell\n" in index


def test_only_its_uploader_sees_applies_or_cancels_a_waiting_import(client, wiki):
    sign_in(client, "alice")
    id = import_id(upload(client))
    for who in ("bob", "dana"):   # an admin neither
        sign_in(client, who)
        assert client.post("/import/apply", data={"id": id}, headers=HOST).status_code == 404
        assert client.post("/import/cancel", data={"id": id}, headers=HOST).status_code == 404
        assert id not in client.get("/import", headers=HOST).get_data(as_text=True)
    assert list(waiting(wiki)) == [id] and not (wiki / "main/my-vault").exists()
    sign_in(client, "alice")
    assert client.post("/import/apply", data={"id": id}, headers=HOST).status_code == 303


def test_a_viewer_neither_sees_the_form_nor_uploads(client, wiki):
    sign_in(client, "carol")
    assert client.get("/import", headers=HOST).status_code == 403
    assert upload(client).status_code == 403 and waiting(wiki) == {}
    assert "/import" not in {p["slug"] for p in client.get("/api/pages-list", headers=HOST).get_json()}
    sign_in(client, "bob")
    # The search list is the one way in: no button on the New Page form, nor elsewhere.
    assert "/import" in {p["slug"] for p in client.get("/api/pages-list", headers=HOST).get_json()}
    assert "/import" not in client.get("/new", headers=HOST, query_string={"for": "private"}).get_data(as_text=True)
    form = client.get("/import", headers=HOST, query_string={"private": "1"}).get_data(as_text=True)
    assert 'enctype="multipart/form-data"' in form and 'name="private" value="1" checked' in form


def test_the_form_says_what_to_zip_and_asks_for_the_space(client, wiki):
    sign_in(client, "alice")
    form = client.get("/import", headers=HOST, query_string={"for": "group:dev"}).get_data(as_text=True)
    assert '<label for="import-for">Space</label>' in form
    select = form.split('id="import-for"', 1)[1].split("</select>", 1)[0]
    assert re.findall(r'<option value="([^"]*)"', select) == [layout.MAIN, "group:dev", "private"]
    assert '<option value="group:dev" selected>' in select   # for= still starts it there
    assert form.index('id="import-for"') < form.index('id="import-folder"')
    assert "DokuWiki" in form and "<code>data/</code>" in form and 'name="format"' not in form
    # Each source's line links its section of the manual, which is there.
    manual = client.get("/help/importing", headers=HOST).get_data(as_text=True)
    for section in ("from-obsidian", "from-dokuwiki", "from-a-folder-of-markdown"):
        assert f'href="/help/importing#{section}"' in form, section
        assert f'id="{section}"' in manual, section
    # Each link says where it leads, read alone in a screen reader's list too.
    assert all(f">How to {what}</a>" in form for what in ("export from Obsidian", "export from DokuWiki", "zip a folder"))


@pytest.mark.parametrize("zip_bytes,words", [
    (notes_zip({"../evil.md": "# Evil\n"}), "not a zip of notes: the name"),
    (b"just some text, no zip", "not a zip of notes"),
    (notes_zip({"vault/pic.png": b"png"}), "no markdown notes"),
    (b"", "Choose the zip file"),
], ids=["a-name-leading-out", "not-a-zip", "no-notes", "no-file"])
def test_a_refused_zip_leaves_nothing_waiting(client, wiki, zip_bytes, words):
    sign_in(client, "alice")
    resp = upload(client, zip_bytes)
    body = resp.get_data(as_text=True)
    assert resp.status_code == 400 and words in body.replace("&#34;", '"'), body[:2000]
    assert waiting(wiki) == {} and not (wiki / "main/my-vault").exists() and not (wiki.parent / "evil.md").exists()
    assert 'enctype="multipart/form-data"' in body   # the form again, to try another


def test_a_folder_there_already_is_refused(client, wiki):
    write_page(wiki, "main/my-vault/old", "# Old\n")
    sign_in(client, "alice")
    resp = upload(client)
    assert resp.status_code == 409 or resp.status_code == 400
    assert "is there already" in resp.get_data(as_text=True) and waiting(wiki) == {}
    # The folder is one in the space chosen (the main space here): a ~ path names no one's
    # private space there, and is refused alike whoever it would be.
    resp, hers = upload(client, folder=layout.own("bob", "x")), upload(client, folder=layout.own("alice", "x"))
    assert resp.status_code == 400 and "can&#39;t have a &#34;~&#34; in its name (&#34;main/~/bob/home/x&#34;)" in resp.get_data(as_text=True), resp.status_code
    said = lambda r: re.search(r"A page or folder can&#39;t have [^<]*", r.get_data(as_text=True))[0]  # noqa: E731
    assert hers.status_code == 400 and said(hers).replace("alice", "bob") == said(resp), said(hers)
    assert waiting(wiki) == {}


def test_too_big_a_zip_is_refused_and_says_so(client, wiki, monkeypatch):
    monkeypatch.setattr(settings, "CONFIG_FILE", "upload-max = 2KB\n")
    sign_in(client, "alice")
    resp = upload(client, notes_zip({"a.md": os.urandom(5000)}))   # random bytes don't pack
    assert resp.status_code == 413 and "at most 2 KB" in resp.get_data(as_text=True)
    assert waiting(wiki) == {}
    # Small as a zip, but more than four times upload-max unpacked.
    resp = upload(client, notes_zip({"a.md": "x" * 20000}))
    assert resp.status_code == 413 and "unpack to at most 8 KB" in resp.get_data(as_text=True)
    assert waiting(wiki) == {}


def test_a_zip_too_big_by_its_length_gets_the_form_and_why(client, wiki, monkeypatch):
    """Refused on its Content-Length before it is read: the form again, with
    why, as a zip found too big as it is read gets, not a page of plain text."""
    monkeypatch.setattr(settings, "CONFIG_FILE", "upload-max = 2KB\n")
    sign_in(client, "alice")
    resp = upload(client, notes_zip({"a.md": os.urandom(100_000)}), folder="kept")   # over 2 KB and the form's 64 KB
    body = resp.get_data(as_text=True)
    assert resp.status_code == 413 and resp.content_type.startswith("text/html"), body[:500]
    assert '<h1>Import pages</h1>' in body and 'role="alert"' in body
    assert "The zip is too large: an upload may be at most 2 KB" in body
    assert 'data-max-bytes="2048"' in body
    assert waiting(wiki) == {}


def test_too_many_files_are_refused_and_it_says_what_to_do(client, wiki):
    """More entries than one import takes (importMaxEntries, 20,000): the
    refusal says how to import it anyway, and what that costs."""
    sign_in(client, "alice")
    resp = upload(client, notes_zip({f"n{i}.md": "" for i in range(20001)}))
    body = resp.get_data(as_text=True)
    assert resp.status_code == 413, body[:2000]
    assert "more than 20000 files and folders" in body and "Import its folders in parts" in body
    assert waiting(wiki) == {}


def test_a_full_wiki_refuses_the_upload(client, wiki, monkeypatch):
    (wiki / "main/big.md").write_text("# Big\n\n" + "x" * 5000)
    monkeypatch.setattr(settings, "CONFIG_FILE", "storage-max = 6KB\n")
    sign_in(client, "alice")
    resp = upload(client, notes_zip({"a.md": "x" * 3000}))
    assert resp.status_code == 507 and "room" in resp.get_data(as_text=True)
    assert waiting(wiki) == {}


def test_the_waiting_folder_goes_on_cancel_and_on_a_second_upload(client, wiki):
    sign_in(client, "alice")
    first = import_id(upload(client))
    second = import_id(upload(client, name="Other.zip"))
    assert list(waiting(wiki)) == [second]   # one waits per user
    assert client.post("/import/apply", data={"id": first}, headers=HOST).status_code == 404
    sign_in(client, "bob")
    bobs = import_id(upload(client))
    sign_in(client, "alice")
    resp = client.post("/import/cancel", data={"id": second}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/import"
    assert list(waiting(wiki)) == [bobs] and not (wiki / "other").exists()


def test_the_waiting_folder_goes_after_an_hour(client, wiki):
    sign_in(client, "alice")
    id = import_id(upload(client))
    meta = wiki / ".zone/imports" / id / "import.json"
    data = json.loads(meta.read_text())
    data["at"] = (datetime.now(timezone.utc) - timedelta(minutes=59)).isoformat()
    meta.write_text(json.dumps(data))
    client.get("/import", headers=HOST)
    assert list(waiting(wiki)) == [id]
    data["at"] = (datetime.now(timezone.utc) - timedelta(minutes=61)).isoformat()
    meta.write_text(json.dumps(data))
    assert client.post("/import/apply", data={"id": id}, headers=HOST).status_code == 404
    assert waiting(wiki) == {} and not (wiki / "main/my-vault").exists()


def test_the_waiting_folder_goes_at_a_restart(client, wiki, monkeypatch):
    sign_in(client, "alice")
    id = import_id(upload(client))
    (wiki / ".zone/imports/0123/notes").mkdir(parents=True)   # an upload cut off by a crash
    monkeypatch.setattr(settings, "CONFIG_FILE", "upload-max = 50MB\n")   # the server restarts with it
    sign_in(client, "alice")
    assert waiting(wiki) == {}
    assert client.post("/import/apply", data={"id": id}, headers=HOST).status_code == 404


def test_an_import_refused_at_import_keeps_what_waits(client, wiki):
    sign_in(client, "alice")
    id = import_id(upload(client))
    write_page(wiki, "main/my-vault/meanwhile", "# Meanwhile\n")
    resp = client.post("/import/apply", data={"id": id}, headers=HOST)
    assert resp.status_code in (400, 409) and "is there already" in resp.get_data(as_text=True)
    assert list(waiting(wiki)) == [id]


def test_a_note_named_as_a_guide_becomes_no_guide(client, wiki):
    """AGENTS.md and CLAUDE.md in a vault would be a folder's guide: renamed,
    and the report says why, so alice's import goes through and dana's makes
    no guide either."""
    vault = {"Vault/AGENTS.md": "# For my agents\n", "Vault/sub/CLAUDE.md": "# Claude\n", "Vault/a.md": "[[AGENTS]]\n"}
    for who in ("alice", "dana"):
        sign_in(client, who)
        resp = upload(client, notes_zip(vault), folder=f"{who}-vault")
        body = resp.get_data(as_text=True)
        assert "a page of that name would be a guide for assistants" in body.replace("&#39;", "'")
        assert client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST).status_code == 303
        assert (wiki / f"main/{who}-vault/agents-.md").exists() and (wiki / f"main/{who}-vault/sub/claude-.md").exists()
        assert not (wiki / f"main/{who}-vault/agents.md").exists()
        assert f"[[{who}-vault/agents-|AGENTS]]" in (wiki / f"main/{who}-vault/a.md").read_text()


def test_the_import_is_undone_whole(client, wiki):
    sign_in(client, "alice")
    resp = upload(client)
    client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST)
    sha = git(wiki, "rev-parse", "HEAD").strip() + "@" + layout.MAIN
    resp = client.post("/changes/undo", data={"sha": sha}, headers=HOST)
    assert resp.status_code in (302, 303)
    assert sorted(p.name for p in (wiki / "main/my-vault").rglob("*")) == [] and not (wiki / layout.uploads(layout.MAIN, "pic.png")).exists(), resp.headers
    assert "my-vault" not in (wiki / "main/index.md").read_text()
    # The empty folders the undo leaves are no clash: it can be imported again.
    resp = upload(client)
    assert resp.status_code == 200 and client.post("/import/apply", data={"id": import_id(resp)}, headers=HOST).status_code == 303
