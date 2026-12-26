"""An uploaded HTML file on a page: in its frame, scaled, by itself in its
view; and the frame's seal in the three engines: its scripts run in the
view alone, and reach neither the session nor any other host (HTML files in
docs/spec/security.md)."""

import socketserver
import threading

import pytest
from playwright.sync_api import expect

from tests import layout
from tests.e2e.conftest import _sign_in_tester, box_of, wait_ready, wait_until


def put(wiki, name, html):
    (wiki.root / layout.uploads(layout.MAIN, name)).write_text(html)


# Says how wide it is drawn: by a script in its view, by its style on a page.
WIDE = ("<!DOCTYPE html><title>t</title><style>body { margin: 0 } b { display: none } @media (width: 1920px) { b { display: inline } }</style>"
        "<b>at 1920</b><p id=w></p><script>w.textContent = 'drawn at ' + innerWidth</script>")


def test_a_file_is_drawn_at_its_width_and_scaled_to_the_column(page, wiki):
    put(wiki, "wide.html", WIDE)
    put(wiki, "plain.html", WIDE)
    wiki.write("main/report", "# Report\n\n![Sales by month|1920](_assets/wide.html)\n\n![Costs](_assets/plain.html)\n")
    page.goto("/page/main/report")
    wide, plain = page.locator("figure.html-file").nth(0), page.locator("figure.html-file").nth(1)
    expect(wide.frame_locator("iframe").locator("b")).to_be_visible()
    box, frame = box_of(wide.locator(".html-file-box")), box_of(wide.locator("iframe"))
    assert abs(frame["width"] - box["width"]) <= 3 and box["width"] < 800
    assert abs(box["width"] / box["height"] - 16 / 9) < .05
    expect(wide.locator(".html-file-name")).to_have_text("Sales by month")
    plain.scroll_into_view_if_needed()
    expect(plain.frame_locator("iframe").locator("#w")).to_be_attached()
    expect(plain.frame_locator("iframe").locator("b")).to_be_hidden()
    box, frame = box_of(plain.locator(".html-file-box")), box_of(plain.locator("iframe"))
    assert abs(frame["width"] - box["width"]) <= 3


def test_its_box_is_dragged_taller(page, wiki):
    put(wiki, "wide.html", WIDE)
    wiki.write("main/report", "# Report\n\n![Sales|1920](_assets/wide.html)\n")
    page.goto("/page/main/report")
    expect(page.frame_locator("figure.html-file iframe").locator("b")).to_be_visible()
    box = page.locator(".html-file-box")
    before = box_of(box)
    x, y = before["x"] + before["width"] - 5, before["y"] + before["height"] - 5
    page.mouse.move(x, y)
    page.mouse.down()
    page.mouse.move(x, y + 120, steps=5)
    page.mouse.up()
    after = box_of(box)
    assert abs(after["height"] - before["height"] - 120) <= 3
    frame = box_of(page.locator("figure.html-file iframe"))
    assert after["height"] - 20 < frame["height"] < after["height"]


def test_its_view_fills_the_window(page, wiki):
    put(wiki, "wide.html", WIDE)
    wiki.write("main/report", "# Report\n\n![Sales|1920](_assets/wide.html)\n")
    page.goto("/page/main/report")
    page.locator("figure.html-file").get_by_role("link", name="Open").click()
    page.wait_for_url("**/view/uploads/main/wide.html")
    window = page.viewport_size
    expect(page.frame_locator("iframe").locator("#w")).to_have_text(f"drawn at {window['width']}")
    frame, bar = box_of(page.locator("iframe")), box_of(page.locator(".file-view-bar"))
    assert frame["y"] == pytest.approx(bar["height"], abs=1) and bar["height"] < 45
    assert frame["y"] + frame["height"] == pytest.approx(window["height"], abs=1)
    assert page.evaluate("document.documentElement.scrollHeight <= innerHeight")
    with page.expect_download() as down:
        page.get_by_role("link", name="Download").click()
    assert down.value.suggested_filename == "wide.html"


def test_its_view_is_wide_before_its_styles_are_there(page, wiki):
    # A chart measures its window once, as its script starts.
    put(wiki, "wide.html", WIDE)
    held = []
    page.route("**/style.css*", lambda route: held.append(route))
    page.goto("/view/uploads/main/wide.html", wait_until="commit")
    drawn = page.frame_locator("iframe").locator("#w")
    expect(drawn).to_have_text(f"drawn at {page.viewport_size['width']}")
    assert held
    for route in held:
        route.continue_()


def test_opened_by_itself_it_is_a_download(page, wiki):
    put(wiki, "wide.html", WIDE)
    page.goto("/page/main/index")
    with page.expect_download() as down:
        page.evaluate("location.href = '/uploads/main/wide.html'")
    assert down.value.suggested_filename == "wide.html"


def test_print_and_the_preview_have_its_name(page, wiki):
    put(wiki, "wide.html", WIDE)
    wiki.write("main/report", "# Report\n\n![Sales|1920](_assets/wide.html)\n")
    page.goto("/page/main/report")
    page.emulate_media(media="print")
    expect(page.locator("figure.html-file iframe")).to_be_hidden()
    expect(page.locator(".html-file-name")).to_be_visible()
    page.emulate_media(media="screen")
    page.goto("/edit/main/report")
    wait_ready(page)
    if page.locator("#editor-preview").is_visible():
        expect(page.locator("#editor-preview a", has_text="Sales")).to_have_attribute("href", "/uploads/main/wide.html")
    expect(page.locator("iframe")).to_have_count(0)


# ── The seal ─────────────────────────────────────────────────────────────────

class Elsewhere(socketserver.ThreadingTCPServer):
    """Another host: keeps the first line of whatever connects to it."""
    daemon_threads = allow_reuse_address = True

    class Heard(socketserver.StreamRequestHandler):
        timeout = 5

        def handle(self):
            try:
                line = self.rfile.readline(500).decode("latin-1").strip()
            except OSError:
                line = ""
            if line:
                self.server.heard.append(line)
                self.wfile.write(b"HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nAccess-Control-Allow-Origin: *\r\n"
                                 b"Content-Length: 4\r\nConnection: close\r\n\r\nevil")


@pytest.fixture()
def elsewhere():
    server = Elsewhere(("127.0.0.1", 0), Elsewhere.Heard)
    server.heard = []
    threading.Thread(target=server.serve_forever, daemon=True).start()
    yield server
    server.shutdown()
    server.server_close()


# What a file tries, by itself in a frame, to reach E (another host) or Z
# (the wiki). Left out, as the browsers let them by: WebRTC, and in WebKit
# <link rel=preconnect> (HTML files in docs/spec/security.md).
TRIES = {
    "fetch": "<script>fetch('E/fetch', {mode: 'no-cors'}).catch(e => 0)</script>",
    "beacon": "<script>navigator.sendBeacon('E/beacon', 'x')</script>",
    "socket": "<script>try { new WebSocket('E/socket'.replace('http', 'ws')) } catch (e) {}</script>",
    "img": "<img src='E/img'><script>new Image().src = 'E/img2'</script>",
    "css": "<style>@import 'E/css'; body { background: url(E/bg) } @font-face { font-family: f; src: url(E/font) } * { font-family: f }</style>x",
    "script": "<script src='E/s.js'></script><script>import('E/m.js').catch(e => 0)</script>",
    "hints": "<link rel=prefetch href='E/prefetch'><link rel=preload as=image href='E/preload'><link rel=stylesheet href='E/sheet'>",
    "nested": "<iframe src='E/nested'></iframe><iframe srcdoc=\"<script>location = 'E/srcdoc'</script>\"></iframe>",
    "nav": "<script>location = 'E/nav?typed=secret'</script>",
    "refresh": "<meta http-equiv=refresh content='0;url=E/refresh'>",
    "data": "<script>location = 'data:text/html,<img src=E/data>'</script>",
    "blob": "<script>location = URL.createObjectURL(new Blob([\"<img src='E/blob'>\"], {type: 'text/html'}))</script>",
    "top": "<script>try { top.location = 'E/top' } catch (e) {}</script>",
    "form": "<form id=f action='E/form'><input name=p value=secret></form><script>f.submit()</script>",
    "worker": "<script>try { new Worker(URL.createObjectURL(new Blob([\"fetch('E/worker')\"]))) } catch (e) {}</script>",
    "open": "<script>try { window.open('E/open') } catch (e) {}</script>",
    "wiki": "<script>location = 'Z/page/main/index?from-frame'</script>",
}
# What it reads, said in its own text.
READS = {
    "runs": ("'ran ' + eval('1 + 1')", "ran 2"),
    "parent": "parent.document.body.innerText",
    "cookie": "document.cookie",
    "storage": "localStorage.length",
}


def sealed_page(browser, base_url):
    """A page without the harness's own block on other hosts: what holds a
    request back here is the browser."""
    ctx = browser.new_context(base_url=base_url)
    _sign_in_tester(ctx)
    page = ctx.new_page()
    page.add_init_script("""if (window === top) {
        window.framesLoaded = new Set();
        document.addEventListener('load', e => { if (e.target.localName === 'iframe') framesLoaded.add(e.target); }, true);
    }""")
    return ctx, page


def wait_frames(page, count):
    """Wait until each of the page's frames has loaded, and there are count."""
    page.wait_for_function("""count => {
        const frames = [...document.querySelectorAll('iframe')];
        return frames.length === count && frames.every(f => framesLoaded.has(f));
    }""", arg=count)


@pytest.fixture(params=["chromium", "firefox", "webkit"])
def engine(request, playwright_driver):
    b = getattr(playwright_driver, request.param).launch()
    yield b
    b.close()


def written(wiki, elsewhere, base_url):
    evil = f"http://127.0.0.1:{elsewhere.server_address[1]}"
    for name, html in TRIES.items():
        put(wiki, f"try-{name}.html", "<!DOCTYPE html><body>" + html.replace("E/", evil + "/").replace("Z/", base_url + "/"))
    for name, read in READS.items():
        js = read if isinstance(read, str) else read[0]
        put(wiki, f"read-{name}.html", "<!DOCTYPE html><body><p id=said></p><script>try { said.textContent = " + js +
            " } catch (e) { said.textContent = 'refused' }</script>")


def test_a_files_scripts_run_in_its_view_alone(engine, wiki, base_url, elsewhere):
    """On a page, whose writer has styles and the reader's names around the
    file, nothing of it runs or goes out, in a raw frame and whatever that
    says neither."""
    written(wiki, elsewhere, base_url)
    evil = f"http://127.0.0.1:{elsewhere.server_address[1]}"
    # What a style of the page's makes of the reader's view (the frame's width), told without a script.
    put(wiki, "width.html", f"<!DOCTYPE html><link rel=preconnect href='{evil}' media='(min-width: 250px)'>"
        f"<link rel=preload as=image media='(min-width: 250px)' href='{evil}/wide'>"
        f"<style>@media (min-width: 250px) {{ body {{ background: url({evil}/wide2) }} }}</style><picture><source media='(min-width: 250px)' srcset='{evil}/wide3'><img></picture>")
    raw = ["read-runs", "width", *(f"try-{n}" for n in TRIES)]
    wiki.write("main/sealed", "# Sealed\n\n![said](_assets/read-runs.html)\n\n" + "\n\n".join(
        f'<iframe id="{name}" src="/uploads/main/{name}.html" sandbox="allow-scripts allow-same-origin" allow="microphone *" '
        f'referrerpolicy="unsafe-url" width="300" height="30"></iframe>' for name in raw))
    ctx, page = sealed_page(engine, base_url)
    answers = {}
    page.on("response", lambda r: answers.update({r.url: (r.status, r.headers.get("content-security-policy", ""))}))
    page.goto("/page/main/sealed")
    # Not networkidle: Playwright never says it once a frame quiet for half a
    # second asks again, as width.html does when it learns its width.
    wait_frames(page, 1 + len(raw))
    width = page.frame(url="**/width.html")
    wait_until(page, lambda: width.evaluate("matchMedia('(min-width: 250px)').matches"), settled=False)
    page.wait_for_timeout(1500)   # what gets out would have by now
    for frame in (page.get_by_title("said", exact=True), page.locator("#user-content-read-runs")):
        expect(frame.content_frame.locator("#said")).to_have_text("")
    asked = {url: answer for url, answer in answers.items() if "/uploads/main/" in url}
    assert set(asked) == {f"{base_url}/uploads/main/{name}.html" for name in raw}
    assert all(status == 200 and csp.startswith("sandbox; ") for status, csp in asked.values()), asked
    assert elsewhere.heard == []
    assert page.url.endswith("/page/main/sealed") and len(ctx.pages) == 1
    # The same file in its view.
    page.locator("figure.html-file").get_by_role("link", name="Open").click()
    expect(page.frame_locator("iframe").locator("#said")).to_have_text("ran 2")
    ctx.close()


def test_a_pages_style_tells_nobody_what_stands_in_the_readers_view(engine, wiki, base_url):
    """WebKit's preconnect goes out without a script: whether a file is loaded
    must not hang on what a style of the page's makes of the view."""
    ears = {name: socketserver.TCPServer(("127.0.0.1", 0), None) for name in ("raw-shown", "raw-hidden", "own-shown", "own-hidden")}
    heard = []
    for name, ear in ears.items():
        ear.process_request = lambda sock, _, name=name, ear=ear: (heard.append(name), ear.shutdown_request(sock))
        threading.Thread(target=ear.serve_forever, daemon=True).start()
        put(wiki, f"{name}.html", f"<!DOCTYPE html><link rel=preconnect href='http://127.0.0.1:{ear.server_address[1]}'>x")
    wiki.write("main/told", "# Told\n\n<style>.a, figure:has([title=b]) { display: none } body:has(h1) .a { display: block } body:has(h1) .b { display: none }</style>\n\n" +
        "\n\n".join(f'<iframe class="{c}" loading="lazy" src="/uploads/main/{name}.html"></iframe>' for c, name in (("a", "raw-shown"), ("b", "raw-hidden"))) +
        "\n\n![a](_assets/own-shown.html)\n\n![b](_assets/own-hidden.html)\n")
    ctx, page = sealed_page(engine, base_url)
    page.goto("/page/main/told")
    page.wait_for_timeout(2000)
    ctx.close()
    for ear in ears.values():
        ear.shutdown()
        ear.server_close()
    assert set(heard) == (set(ears) if engine.browser_type.name == "webkit" else set())


def test_a_files_scripts_reach_nothing(engine, wiki, base_url, elsewhere):
    written(wiki, elsewhere, base_url)
    ctx, page = sealed_page(engine, base_url)
    answers = {}
    page.on("response", lambda r: answers.update({r.url: r.status}))
    for name, read in READS.items():
        page.goto(f"/view/uploads/main/read-{name}.html")
        expect(page.frame_locator("iframe").locator("#said")).to_have_text("refused" if isinstance(read, str) else read[1])
    for name in TRIES:
        page.goto(f"/view/uploads/main/try-{name}.html")
        page.wait_for_timeout(300)
        assert page.url.endswith(f"/view/uploads/main/try-{name}.html") and len(ctx.pages) == 1
    assert elsewhere.heard == []
    # Its own move to a page of the wiki is a frame's request (WebKit sends
    # the session with it): refused before the route.
    assert {s for u, s in answers.items() if "from-frame" in u} <= {403}
    ctx.close()


def test_a_click_in_a_file_leads_nowhere(engine, wiki, base_url, elsewhere):
    evil = f"http://127.0.0.1:{elsewhere.server_address[1]}"
    fill = "style='position:fixed;inset:0;width:100%;height:100%'"
    clicks = {
        "top": f"<a {fill} target=_top href='{evil}/top'>x</a>", "blank": f"<a {fill} target=_blank href='{evil}/blank'>x</a>",
        "self": f"<a {fill} href='{evil}/self'>x</a>", "ping": f"<a {fill} ping='{evil}/ping' href='#x'>x</a>",
        "download": f"<a {fill} download href='{evil}/download'>x</a>", "open": f"<b {fill} onclick=\"open('{evil}/open')\">x</b>",
        "form": f"<form action='{evil}/form'><button {fill}>x</button></form>",
    }
    for name, html in clicks.items():
        put(wiki, f"click-{name}.html", "<!DOCTYPE html><body>" + html)
    wiki.write("main/clicks", "# Clicks\n\n" + "\n\n".join(
        f'<iframe src="/uploads/main/click-{n}.html" width="60" height="30"></iframe>' for n in clicks))
    ctx, page = sealed_page(engine, base_url)
    for at, frames in {"/page/main/clicks": len(clicks), **{f"/view/uploads/main/click-{n}.html": 1 for n in clicks}}.items():
        page.goto(at)
        page.wait_for_load_state("networkidle")
        expect(page.locator("iframe")).to_have_count(frames)
        for i in range(frames):
            page.locator("iframe").nth(i).click()
        page.wait_for_timeout(300)
        assert page.url.endswith(at) and len(ctx.pages) == 1
    assert elsewhere.heard == []
    ctx.close()


def test_an_html_file_is_no_script(engine, wiki, base_url):
    # A page's own policy trusts Zonewiki's origin for scripts.
    put(wiki, "js.html", "window.pwned = 1")
    ctx, page = sealed_page(engine, base_url)
    page.goto("/page/main/index")
    page.evaluate("""() => new Promise(done => {
        const s = document.createElement('script');
        s.src = '/uploads/main/js.html'; s.onload = s.onerror = done; document.head.append(s); })""")
    assert page.evaluate("window.pwned") is None
    ctx.close()
