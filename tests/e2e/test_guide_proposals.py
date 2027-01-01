"""A change of the wiki's guide an assistant proposed, read and confirmed on
a phone: from the line on the guide, without the page going sideways."""

import re

import pytest
from playwright.sync_api import expect

from tests import settings

GUIDE = "main/wiki-guide"


@pytest.fixture(autouse=True)
def token(monkeypatch):
    """The tester's assistant's, set before the server starts."""
    monkeypatch.setattr(settings, "MCP_TOKEN", "test-token")


def test_a_proposed_change_is_confirmed_on_a_phone(new_page, wiki):
    wiki.write(GUIDE, "# Guide\n\nShort.\n")
    page = new_page(viewport={"width": 390, "height": 800})

    def call(tool, **args):
        resp = page.request.post("/mcp", headers={"Authorization": f"Bearer {settings.MCP_TOKEN}"}, data={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
        return resp.json()["result"]["content"][0]["text"]
    guides = re.findall(r"main/[\w/-]+:[0-9a-f]{8}", call("read_guides", slug="main/x"))
    call("write_page", slug=GUIDE, overwrite=True, content="# Guide\n\n" + "long " * 200 + "x" * 600 + "\n", guides=guides)

    page.goto(f"/page/{GUIDE}")
    page.get_by_role("link", name="Read the change").click()
    expect(page.locator(".diff-add")).to_contain_text("x" * 600)
    diff = page.locator(".diff-whole")
    assert diff.evaluate("e => e.scrollWidth <= e.clientWidth"), "a long line is wrapped, none of it past the edge"
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    page.get_by_role("button", name="Confirm").click()
    expect(page.get_by_role("status")).to_contain_text("Confirmed")
    page.get_by_role("link", name=f"Open {GUIDE}").click()
    expect(page.locator(".page-content")).to_contain_text("long long")
    expect(page.locator(".guide-waits")).to_have_count(0)
