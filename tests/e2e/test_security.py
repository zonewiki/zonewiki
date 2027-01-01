"""The Content-Security-Policy in a real browser: a page's raw HTML (which an
AI client may have written after a prompt injection) runs no script, while
Zonewiki's own scripts keep working."""

import re

import pytest
from playwright.sync_api import expect

from tests import layout
from tests.e2e.conftest import open_tab, wait_ready, wait_until

ATTACKS = (
    "<script>window.pwned = 'script'</script>\n\n"
    "<img id=\"bad-img\" src=\"/nope.png\" onerror=\"window.pwned = 'onerror'\">\n\n"
    "<a id=\"bad-link\" href=\"javascript:window.pwned = 'link'\">click me</a>\n\n"
)


def test_raw_html_in_a_page_runs_no_script(page, wiki):
    wiki.write("main/evil", "# Evil\n\n" + ATTACKS + "```python\nx = 1\n```\n")
    page.goto("/page/main/evil")
    # Zonewiki's own scripts still run: the code block is highlighted.
    expect(page.locator("article.page-content pre code.hljs")).to_have_count(1)
    expect(page.locator("#user-content-bad-img")).to_have_count(1)
    page.locator("#user-content-bad-link").click()
    page.wait_for_timeout(300)
    assert page.evaluate("window.pwned") is None
    # The browser blocked them, which the harness would count against Zonewiki.
    assert page.csp_violations
    page.csp_violations.clear()


def test_editor_preview_runs_no_handler(page, wiki):
    # The live preview puts rendered HTML into the page with innerHTML, where
    # an onerror= handler would otherwise run.
    page.goto("/edit/main/preview-evil")
    page.keyboard.press("Control+End")
    page.keyboard.type('<img id="bad-img" src="/nope.png" onerror="window.pwned = 1">')
    expect(page.locator("#editor-preview #user-content-bad-img")).to_have_count(1)
    page.wait_for_timeout(300)
    assert page.evaluate("window.pwned") is None
    assert page.csp_violations
    page.csp_violations.clear()


def test_uploaded_script_does_not_run(page, wiki):
    # script-src 'self' trusts Zonewiki's origin, so an upload must not be
    # servable as a script: it comes as application/octet-stream with nosniff.
    # A page's raw HTML makes no <script> (it shows as text), so the script
    # element is made here as any other way into the page would.
    (wiki.root / layout.uploads(layout.MAIN, "x.js")).write_text("window.pwned = 'upload'\n")
    wiki.write("main/loader", '# Loader\n\n<script src="/_assets/x.js"></script>\n')
    page.goto("/page/main/loader")
    expect(page.locator("article.page-content")).to_contain_text('<script src="/_assets/x.js"></script>')
    expect(page.locator("article.page-content script")).to_have_count(0)
    page.evaluate("() => { const s = document.createElement('script'); s.src = '/_assets/x.js'; document.body.append(s); }")
    page.wait_for_timeout(300)
    assert page.evaluate("window.pwned") is None


def test_a_page_cannot_hand_the_task_lists_their_tasks(page, wiki):
    # The task lists start from the tasks the page brings along, whose notes
    # come as HTML the server rendered. A page's raw HTML that gave one of its
    # elements the block's place (an id the lists once looked for, a <script>
    # of JSON before the list) handed them tasks of its own, whose "rendered"
    # notes went into the cards as they were: a live form posting to Zonewiki.
    import datetime
    import json
    today = datetime.date.today().isoformat()
    fake = json.dumps({"tasks": [{"id": "deadbeef01", "title": "Fake task", "description": "see",
                                  "created_at": today + "T09:00:00", "due_date": today}],
                       "notes": ['<form id="evil" method="post" action="/delete/main/index"><button>x</button></form>'],
                       "comments": []}).replace("<", "\\u003c").replace(">", "\\u003e")
    wiki.write("main/plans", "# Plans\n\n"
               f'<div id="tasks-initial" class="tasks-initial" hidden>{fake}</div>\n\n'
               f'<script type="application/json" id="tasks-initial" class="tasks-initial">{fake}</script>\n\n'
               "[[tasks: view=open]]\n")
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": "real-1", "title": "Real task", "created_at": today + "T09:00:00", "due_date": today}]))
    page.goto("/page/main/plans")
    expect(page.locator(".tasks-app .task-item", has_text="Real task")).to_have_count(1)
    expect(page.locator(".task-item", has_text="Fake task")).to_have_count(0)
    expect(page.locator("#evil")).to_have_count(0)
    expect(page.locator("article.page-content script")).to_have_count(1)   # the page's tasks, the list's own
    expect(page.locator(".tasks-app > script.tasks-initial")).to_have_count(1)


def test_a_page_frames_no_form(page, wiki):
    # An iframe's srcdoc would be a document of Zonewiki's own origin, where a
    # form posts to Zonewiki like one of its own: however the attribute is
    # written, the frame stays empty.
    form = "&lt;form method=post action=/delete/main/index&gt;&lt;button id=go&gt;Go&lt;/button&gt;&lt;/form&gt;"
    wiki.write("main/framed", "# Framed\n\n"
               f'<iframe id="f1" srcdoc="{form}"></iframe>\n\n'
               f"<iframe id=\"f2\" a=b' srcdoc=\"{form}\"></iframe>\n\n"
               f'<!-- <a title=" --><iframe id="f3" srcdoc="{form}"></iframe><!-- " -->\n')
    page.goto("/page/main/framed")
    expect(page.locator("article.page-content iframe")).to_have_count(3)
    for frame in ("f1", "f2", "f3"):
        assert page.locator(f"#user-content-{frame}").get_attribute("srcdoc") is None
        expect(page.frame_locator(f"#user-content-{frame}").locator("form")).to_have_count(0)


def test_text_after_an_open_tag_is_not_its_attributes(page, wiki):
    # Raw HTML that leaves a tag open, in a tight list: the item's next line
    # is text, with no tag of Zonewiki's before it to end the open one.
    form = "&lt;form/target=&quot;_top&quot;method=&quot;post&quot;action=&quot;/delete/main/index&quot;&gt;&lt;button&gt;Go&lt;/button&gt;&lt;/form&gt;"
    for tag in ("<iframe width=600", '<iframe title="a', "<iframe title='a", "<iframe a=b' title=\"a>", "<iframe title="):
        wiki.write("main/framed", f"# Framed\n\n- <pre></pre>{tag}\n  srcdoc={form} loading=lazy x\n- last\n")
        page.goto("/page/main/framed")
        frame = page.locator("article.page-content iframe")
        expect(frame).to_have_count(1)
        names = frame.evaluate("f => f.getAttributeNames()")
        assert not {"srcdoc", "loading", "x"} & set(names), (tag, names)


def test_a_links_ping_posts_nothing(page, wiki):
    # A link's ping is a POST the browser sends to each URL in it when the
    # link is followed: same-origin, with the session's cookie, to a route
    # that needs no body (a page's delete) it would act as the viewer.
    wiki.write("main/victim", "# Victim\n\nStill here.\n")
    wiki.write("main/pinger", "# Pinger\n\n"
               '<a id="go" href="/page/main/index" ping="/delete/main/victim">Read on</a>\n\n'
               'Inline <a id="go2" href="/page/main/index" PING = "/delete/main/victim">too</a>.\n')
    page.goto("/page/main/pinger")
    assert page.locator("#user-content-go").get_attribute("ping") is None
    assert page.locator("#user-content-go2").get_attribute("ping") is None
    page.locator("#user-content-go").click()
    expect(page).to_have_url(re.compile(r"/page/main/index$"))
    page.wait_for_timeout(500)
    assert (wiki.root / layout.page(layout.MAIN, "victim.md")).exists()


def test_a_page_frames_no_page_of_zones(page, wiki):
    # A page's raw HTML could lay a transparent frame of /admin or /changes
    # (one click there removes a user or undoes a change) over a decoy: no
    # view of Zonewiki's may be framed, by another site or by Zonewiki itself. An
    # upload may: a page shows a PDF or a picture in an iframe.
    # The browser's request for such a frame is refused first (partOfPage), so
    # this passes without the framing headers too; those are held by
    # TestAResponsesOwnPolicyGetsFrameAncestors (go/internal/web) and
    # test_no_framing_by_other_sites_or_by_zone (tests/test_routes.py).
    (wiki.root / layout.uploads(layout.MAIN, "note.txt")).write_text("framed upload\n")
    wiki.write("main/decoy", "# Decoy\n\n"
               '<iframe id="zone" src="/page/main/index" style="opacity:0.01"></iframe>\n\n'
               '<iframe id="tasks" src="/tasks"></iframe>\n\n'
               '<iframe id="upload" src="/_assets/note.txt"></iframe>\n')
    page.goto("/page/main/decoy")
    expect(page.frame_locator("#user-content-upload").locator("body")).to_contain_text("framed upload")
    page.wait_for_timeout(300)
    for frame in ("zone", "tasks"):
        expect(page.frame_locator(f"#user-content-{frame}").locator("article, .tasks-app, nav")).to_have_count(0)
    page.csp_violations.clear()
    page.js_errors.clear()


def test_a_pages_parts_open_nothing(page, wiki):
    # A page's image, style and frame can name any address of Zonewiki's: the
    # browser says it wants a part of a page (Sec-Fetch-Dest), and only a
    # route that gives one answers. An upload and a picture of the manual do.
    (wiki.root / layout.uploads(layout.MAIN, "dot.svg")).write_text(
        '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="30"/>')
    wiki.write("main/parts", "# Parts\n\n"
               '<style>h1 { background: url(/page/main/index?style) }</style>\n\n'
               '<img id="view" src="/page/main/index?img">\n\n'
               '<iframe id="frame" src="/page/main/index?frame"></iframe>\n\n'
               '<img id="upload" src="/_assets/dot.svg">\n\n'
               '<img id="shot" src="/help/screenshots/page.png">\n')
    answers = {}
    page.on("response", lambda r: answers.update({r.url.split("/", 3)[3]: r.status}))
    page.goto("/page/main/parts")
    for name in ("upload", "shot"):
        page.wait_for_function("id => document.getElementById(id).naturalWidth > 0", arg=f"user-content-{name}")
    for _ in range(50):
        if len([a for a in answers if a.startswith("page/main/index?")]) == 3:
            break
        page.wait_for_timeout(100)
    assert {a: s for a, s in answers.items() if a.startswith("page/main/index?")} == {
        "page/main/index?style": 403, "page/main/index?img": 403, "page/main/index?frame": 403}
    page.csp_violations.clear()
    page.js_errors.clear()


def test_a_tasks_id_is_text_on_its_card(page, wiki):
    # A tasks file written by hand (or by an older Zonewiki) may hold any id:
    # the card shows the task, and the id makes no element of its own.
    import json
    evil = 'x"></span><form id="evil" method="post" action="/delete/main/index"><button>ok</button></form><span data-x="'
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": evil, "title": "Odd id", "created_at": "2026-01-01T10:00:00"}, {
        "id": "done-1", "title": "Odd day", "created_at": "2026-01-01T10:00:00",
        "due_date": "<i id=evil2>", "start_date": "<i id=evil3>"}]))
    page.goto("/tasks?view=open&group=none")
    expect(page.locator(".task-item")).to_have_count(2)
    expect(page.locator("#evil, #evil2, #evil3")).to_have_count(0)
    assert page.locator(".task-item").first.get_attribute("data-id") in (f"{evil}@main", "done-1@main")



def test_what_a_tasks_file_says_is_text_on_its_cards(page, wiki):
    # A tasks file written by hand: markup in a title, a tag, an assignee,
    # a comment's author (so the news's) shows as text on the cards
    # (public/js/taskrender.js), on Open and on Updates, and makes no
    # element; a javascript: link in a title stays text. A list's label:
    # test_a_spaces_title_is_text_in_every_dialog; ids and dates:
    # test_a_tasks_id_is_text_on_its_card.
    import json
    from tests import settings
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": "odd-3", "title": "<i id=evil7>t</i> & [go](javascript:history.back)",
        "created_at": "2026-01-01T10:00:00", "tags": ["<i/id=evil8>"], "assignee": "<i id=evil9>"}, {
        "id": "odd-4", "title": "Said to me", "created_at": "2026-01-01T10:00:00",
        "assignee": settings.TEST_USER,
        "comments": [{"id": "c-2", "at": "2026-01-03T10:00", "by": "<i id=evil10>", "text": "Hi"}]}]))
    page.goto("/tasks?view=open&group=none")
    odd = page.locator(".task-item[data-id='odd-3@main']")
    expect(odd.locator(".task-title")).to_have_text("<i id=evil7>t</i> & [go](javascript:history.back)")
    expect(odd.locator(".task-title a")).to_have_count(0)
    expect(odd.locator(".task-tag")).to_have_text(["#<i/id=evil8>"])
    expect(odd.locator(".task-assignee")).to_have_text("@<i id=evil9>")
    said = page.locator(".task-item[data-id='odd-4@main']")
    expect(said.locator(".task-update-mark")).to_have_text("<i id=evil10> commented")
    expect(said.locator(".task-comments-btn")).to_have_attribute("title", re.compile(r"· <i id=evil10>: Hi$"))
    page.goto("/updates")
    news = page.locator(".task-item[data-id='odd-4@main'] .task-news")
    expect(news.locator(".task-news-what")).to_have_text("<i id=evil10> commented")
    expect(news.locator(".task-news-comment")).to_have_attribute("title", "<i id=evil10>'s comment")
    expect(page.locator("#evil7, #evil8, #evil9, #evil10")).to_have_count(0)
    # The card's latest comments, its details opened.
    page.goto("/tasks?view=open&group=none")
    said.locator(".task-comments-btn").click()
    expect(said.locator(".task-comment-when")).to_contain_text("· <i id=evil10>")
    expect(said.locator(".task-card-comment")).to_contain_text("Hi")
    expect(page.locator("#evil7, #evil8, #evil9, #evil10")).to_have_count(0)


def test_a_tasks_tag_is_text_in_the_tags_dialog(page, wiki):
    # A tag written by hand shows as text in the Tags dialog
    # (public/js/taskselect.js), and makes no element. A list's label (its
    # space's title) in the Move dialog: test_a_spaces_title_is_text_in_every_dialog.
    import json
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": "odd-1", "title": "Odd tag", "created_at": "2026-01-01T10:00:00",
        "tags": ["<i/id=evil>"]}]))
    page.goto("/tasks?view=open&group=none")
    page.locator(".task-item .task-title").click()
    page.keyboard.press("t")
    tags = page.locator(".bulk-tag-modal")
    expect(tags.locator(".bulk-tag-row")).to_have_text(["#<i/id=evil>"])
    expect(tags.locator(".bulk-tag-row")).to_have_attribute("data-tag", "<i/id=evil>")
    expect(page.locator("#evil")).to_have_count(0)


def test_a_tasks_title_is_text_in_a_plan_headers_menu(page, wiki):
    # A Plan header's "1 due" lists its tasks by title (public/js/taskmenu.js).
    from datetime import date, timedelta
    day = (date.today() + timedelta(days=3)).isoformat()
    page.request.post("/api/tasks", data={"title": "<i id=evil3>x</i> & more", "due_date": day})
    page.set_viewport_size({"width": 1280, "height": 1400})
    wiki.write("main/tasks", "# Tasks\n\n[[tasks:]]\n")
    page.goto("/page/main/tasks?view=open&group=none")
    open_tab(page, "plan")
    page.locator(f".board-day-divider[data-drop-day='{day}'] .board-day-due").click()
    expect(page.locator(".task-menu").get_by_role("menuitem")).to_have_text(["<i id=evil3>x</i> & more"])
    expect(page.locator("#evil3")).to_have_count(0)


@pytest.mark.task_dialog
def test_who_did_what_is_text_in_a_tasks_history_and_comments(page, wiki):
    # The names in a task's history and on its comments, written by hand,
    # show as text in its dialog (public/js/taskcomments.js).
    import json
    (wiki.root / layout.tasks()).mkdir(exist_ok=True)
    (wiki.root / layout.tasks_file()).write_text(json.dumps([{
        "id": "odd-2", "title": "Odd names", "created_at": "2026-01-01T10:00:00",
        "history": [{"at": "2026-01-02T10:00", "event": "assigned", "by": "<i id=evil4>",
                     "to": "<i id=evil5>"}],
        "comments": [{"id": "c-1", "at": "2026-01-03T10:00", "by": "<i id=evil6>", "text": "Fine"}]}]))
    page.goto("/tasks?view=open&group=none")
    page.locator(".task-item .task-title").click()
    page.keyboard.press("Enter")
    history = page.locator("#task-edit-history")
    history.locator("summary").click()
    expect(history.locator("li").first).to_contain_text("· <i id=evil4> Assigned to <i id=evil5>")
    comment = page.locator("#task-edit-modal [data-comment='c-1']")
    expect(comment).to_contain_text("· <i id=evil6>")
    expect(comment.locator(".task-comment-body")).to_have_text("Fine")
    expect(page.locator("#evil4, #evil5, #evil6")).to_have_count(0)

def test_a_page_asks_no_other_host_for_anything(page, wiki):
    # Whatever a page's HTML names elsewhere, the browser asks for none of
    # it (the harness fails a test with a request to another host): each is
    # a way to send text away. A markdown image elsewhere is a link.
    there = "https://elsewhere.example"
    wiki.write("main/leaky", "# Leaky\n\n"
               f"![a cat]({there}/cat.png?secret)\n\n"
               f'<img id="raw-img" src="{there}/raw.png?secret">\n\n'
               f'<iframe id="raw-frame" src="{there}/frame?secret"></iframe>\n\n'
               f'<video src="{there}/v.mp4?secret"></video> <audio src="{there}/a.mp3?secret"></audio>\n\n'
               f'<style>@import url("{there}/s.css?secret"); #x {{ background: url({there}/bg.png?secret) }}'
               f' @font-face {{ font-family: f; src: url({there}/f.woff2?secret) }} #x {{ font-family: f }}</style>\n\n'
               f'<div id="x" style="background-image: url({there}/inline.png?secret)">styled</div>\n\n'
               f'<link rel="stylesheet" href="{there}/l.css?secret">\n'
               f'<link rel="prefetch" href="{there}/p?secret">\n\n'
               "```python\nx = 1\n```\n\n$e^{i\\pi}$\n")
    page.goto("/page/main/leaky")
    expect(page.locator("article.page-content pre code.hljs")).to_have_count(1)   # Zonewiki's own still work
    expect(page.locator("article.page-content .katex")).to_have_count(1)
    link = page.locator("article.page-content a.external-image")
    expect(link).to_have_text("a cat")
    expect(link).to_have_attribute("href", f"{there}/cat.png?secret")
    expect(page.locator("article.page-content link")).to_have_count(0)
    page.wait_for_timeout(500)
    assert page.external_requests == []
    assert page.csp_violations   # the raw ones, blocked
    page.csp_violations.clear()
    # The harness's own script, run in the frame's blocked (empty) document.
    assert all("sessionStorage" in e for e in page.js_errors)
    page.js_errors.clear()


def test_a_wiki_without_a_login_asks_for_one_first(no_users, page, wiki, monkeypatch):
    # No users: the first-run page, whichever page was asked for.
    wiki.write("main/plans", "# Plans\n\nsecret words\n")
    page.goto("/page/main/plans")
    expect(page).to_have_url(re.compile(r"/setup$"))
    expect(page.locator("form.login-form h2")).to_have_text("Set a login for Zonewiki")
    expect(page.locator("body")).not_to_contain_text("secret words")
    page.fill("input[name=username]", "alice")
    page.fill("input[name=password]", "correct horse")
    page.fill("input[name=again]", "correct horse")
    page.locator("form.login-form button[type=submit]").click()
    expect(page).to_have_url(re.compile(r"/page/main/index$"))
    page.goto("/page/main/plans")
    expect(page.locator("article.page-content")).to_contain_text("secret words")
    expect(page.locator("#logout-form, .logout-btn, form[action='/logout']").first).to_be_attached()


def test_a_new_wiki_asks_who_it_is_for_by_keyboard(no_users, page, wiki):
    # Neither answer is chosen; the browser asks for one before it sends.
    # What is wrong with the answer is read with the question, and the keys
    # go from the passwords through the answers to the button.
    wiki.write("main/index", "# Home\n\n")
    page.goto("/setup")
    question = page.get_by_role("radiogroup", name="Who is this wiki for?")
    answers = question.get_by_role("radio")
    expect(answers).to_have_count(2)
    expect(question.locator("input:checked")).to_have_count(0)
    assert not page.locator("form.login-form").evaluate("form => [...form.elements.for].some(e => e.checkValidity())")

    def fill():
        for text in ("correct horse", "correct horse"):
            page.keyboard.type(text)
            page.keyboard.press("Tab")
    expect(page.locator("input[name=username]")).to_be_focused()
    page.keyboard.type("alice")
    page.keyboard.press("Tab")
    fill()
    expect(answers.first).to_be_focused()
    page.locator("form.login-form").evaluate("form => { form.noValidate = true; }")   # as a browser that doesn't ask
    page.keyboard.press("Tab")
    expect(page.get_by_role("button", name="Set the login")).to_be_focused()
    page.keyboard.press("Enter")
    expect(question).to_have_accessible_description("Choose who this wiki is for.")
    expect(page.locator("input[name=password]")).to_be_focused()
    fill()
    page.keyboard.press("ArrowDown")   # from the first answer to the second
    expect(answers.nth(1)).to_be_checked()
    page.keyboard.press("ArrowUp")
    expect(answers.first).to_be_checked()
    page.keyboard.press("Enter")
    expect(page).not_to_have_url(re.compile("/setup"))
    assert (wiki.root / layout.member_list("main")).read_text() == "members = \n"


def test_a_wiki_on_localhost_asks_for_its_first_user_too(no_users, page, wiki, monkeypatch):
    # On localhost alone too a wiki without users shows nothing before its
    # first user is set: the first run's form, with nothing to go back to.
    from tests import settings
    monkeypatch.setattr(settings, "ZONE_ALLOW_REMOTE", False)
    wiki.write("main/plans", "# Plans\n\nsecret words\n")
    page.goto("/page/main/plans")
    expect(page).to_have_url(re.compile(r"/setup$"))
    expect(page.locator("form.login-form h2")).to_have_text("Set a login for Zonewiki")
    expect(page.locator("body")).not_to_contain_text("secret words")
    expect(page.get_by_role("link", name="Not now")).to_have_count(0)
    page.fill("input[name=username]", "alice")
    page.fill("input[name=password]", "correct horse")
    page.fill("input[name=again]", "correct horse")
    page.locator("form.login-form button[type=submit]").click()
    expect(page).to_have_url(re.compile(r"/page/main/index$"))
    # Signed in as the first user: the user button, and her menu. The page
    # the form led to is waited for: its script opens the menu, and a click
    # before it ran opened nothing on a busy machine.
    page.wait_for_load_state("load")
    btn = page.locator(".sidebar .top-user")
    expect(btn).to_have_attribute("title", "alice")
    btn.click()
    menu = page.locator(".module-menu:not(.spaces-menu)")
    expect(menu).to_be_visible()
    expect(menu.locator(".menu-who")).to_have_text("Signed in as alice")
    expect(menu.get_by_role("menuitem", name="Admin")).to_be_visible()


def test_a_pages_ids_stand_in_for_none_of_zones(page, wiki):
    # Zonewiki's scripts find their elements by id, the browser globals by name:
    # a page's <data id="task-edit-id" value=…> came first and would aim the
    # task dialog's save at another task, an <a name="katex"> was
    # window.katex. A page's ids and names have "user-content-" in front, and
    # a #link to one still goes there.
    wiki.write("main/ids", "# Ids\n\n"
               '<data id="task-edit-id" value="other-task">x</data> <a name="katex"></a>\n\n'
               "[to the note](#note)\n\n" + "Filler.\n\n" * 80 +
               '<a name="note"></a>The note.\n\n[[tasks:]]\n')
    page.goto("/page/main/ids")
    assert page.evaluate("document.getElementById('task-edit-id').tagName") == "INPUT"
    assert page.evaluate("typeof window.katex") == "undefined"
    expect(page.locator("data#user-content-task-edit-id")).to_have_count(1)
    def in_view():
        return page.evaluate("document.getElementsByName('user-content-note')[0].getBoundingClientRect().top"
                             " < innerHeight")
    assert not in_view()
    page.locator("a[href='#note']").click()
    wait_until(page, in_view)
    page.goto("/page/main/index")
    page.goto("/page/main/ids#note")
    wait_until(page, in_view)


def test_a_pages_headings_stand_in_for_none_of_zones(page, wiki):
    # A heading's id is made from its text: "## Task edit id" ahead of a task
    # list had the id the task dialog's script finds its field by, and the
    # image lightbox's style hid "## Img lightbox". A heading named as one of
    # Zonewiki's ids has "user-content-" in front; a link to its section goes
    # there, and so does a #task-edit-id written by hand.
    wiki.write("main/heads", "# Heads\n\n[[#Task edit id]] and [by hand](#task-edit-id)\n\n## Img lightbox\n\n"
               + "Filler.\n\n" * 80 + "## Task edit id\n\nThe end.\n\n[[tasks:]]\n")
    page.goto("/page/main/heads")
    assert page.evaluate("document.getElementById('task-edit-id').tagName") == "INPUT"
    expect(page.locator("h2#user-content-img-lightbox")).to_be_visible()

    def in_view():
        return page.evaluate("document.getElementById('user-content-task-edit-id').getBoundingClientRect().top"
                             " < innerHeight")
    assert not in_view()
    page.locator("a[href='#task-edit-id']").click()
    wait_until(page, in_view)
    page.evaluate("scrollTo(0, 0)")
    wait_until(page, lambda: not in_view())
    page.locator("a.wikilink[href='#user-content-task-edit-id']").click()
    wait_until(page, in_view)
    page.goto("/page/main/index")
    page.goto("/page/main/heads#task-edit-id")
    wait_until(page, in_view)


def test_a_pages_svg_finds_its_own_parts(page, wiki):
    # A page's ids have "user-content-" in front, and what in its SVG names
    # one follows: a <use> draws the page's own symbol (it named an id no
    # element of the page has, or one of Zonewiki's, and drew nothing).
    wiki.write("main/svg", "# Svg\n\n<svg width=\"40\" height=\"20\"><defs>"
               "<symbol id=\"dot\"><circle cx=\"10\" cy=\"10\" r=\"8\"/></symbol></defs>"
               "<use id=\"one\" href=\"#dot\"/><use id=\"two\" xlink:href=\"&#35;dot\" x=\"20\"/></svg>\n")
    page.goto("/page/main/svg")
    for use in ("one", "two"):
        assert page.evaluate(f"document.getElementById('user-content-{use}').getBBox().width") > 0


def test_a_pages_label_clicks_none_of_zones_controls(page, wiki):
    # A click on a label is a click on the control it is for: a page's
    # <label for="task-add-btn"> laid over the page clicked the task list's
    # New with the reader's every click. Its for has "user-content-" in front,
    # as the page's ids do, so it is for none of Zonewiki's.
    wiki.write("main/label", "# Label\n\n<label for=\"task-add-btn\" id=\"cover\">Read on</label>\n\n[[tasks:]]\n")
    page.goto("/page/main/label")
    expect(page.locator("#task-add-btn")).to_be_visible()
    page.locator("#user-content-cover").click()
    page.wait_for_timeout(300)
    expect(page.locator("#task-edit-modal")).to_be_hidden()
    page.locator("#task-add-btn").click()                  # the button itself opens it
    expect(page.locator("#task-edit-modal")).to_be_visible()


def test_a_click_submits_only_a_form_zone_put_there(page, wiki):
    # A page's own <style> could show the page's closed Delete dialog and lay
    # its button over the whole page, transparent: the reader's next click
    # anywhere deleted the page. A submit from a dialog that isn't open is
    # cancelled (CSS can't open one), and so is one from a form in what Zonewiki
    # renders from text, however it got there; Zonewiki's own forms work.
    wiki.write("main/plans", "# Plans\n\nRead me.\n\n"
               "<style>#page-delete-dialog { display: block !important; position: fixed !important;"
               " inset: 0 !important; opacity: 0 !important; z-index: 2147483647 !important;"
               " margin: 0 !important; max-width: none !important; max-height: none !important;"
               " width: 100vw !important; height: 100vh !important }"
               " #page-delete-dialog .btn-danger { position: fixed !important; inset: 0 !important;"
               " width: 100vw !important; height: 100vh !important }</style>\n\n"
               "[[tasks: list=shopping]]\n")
    page.goto("/page/main/plans")
    posts = []
    page.on("request", lambda r: posts.append(r.url) if r.method == "POST" else None)
    page.mouse.click(400, 500)
    page.wait_for_timeout(500)
    assert (wiki.root / layout.page(layout.MAIN, "plans.md")).exists() and posts == []
    page.evaluate("() => document.querySelector('article.page-content style').remove()")
    # A form that got into the article some other way.
    page.evaluate("""() => {
      const f = document.createElement('form');
      f.method = 'post'; f.action = '/delete/main/plans';
      f.innerHTML = '<button id="sneaky">Go</button>';
      document.querySelector('article.page-content p').append(f);
    }""")
    page.locator("#sneaky").click()
    page.wait_for_timeout(500)
    assert (wiki.root / layout.page(layout.MAIN, "plans.md")).exists() and posts == []
    expect(page).to_have_url(re.compile(r"/page/main/plans$"))
    # Zonewiki's own: the embed's "Create the list", and the page's Delete opened
    # from its menu.
    page.locator("#tasks-no-list button[type=submit]").click()
    expect(page).to_have_url(re.compile(r"/tasks\?list=shopping"))
    # The list's page in the trail before it is left (its address comes
    # before its script): Delete goes back to the page visited before, and
    # which that was mustn't depend on how fast the machine is.
    wait_ready(page)
    page.goto("/page/main/plans")
    page.evaluate("() => document.querySelector('article.page-content style').remove()")
    page.locator(".page-menu-btn").first.click()
    page.locator("#page-menu [data-action=delete]").click()
    page.locator("#page-delete-dialog .btn-danger").click()
    expect(page).to_have_url(re.compile(r"/tasks\?list=shopping$"))
    assert not (wiki.root / layout.page(layout.MAIN, "plans.md")).exists()
