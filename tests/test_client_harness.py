"""The API tests' client says what the server was doing (tests/goserver.py).

An answer that never comes, or is cut off, fails its test with an error
from Python's HTTP client that names no cause, and the server's log is
gone with the test's folder. The client adds to that error whether the
server still runs and how its log ends, so a failure seen once on a busy
machine can be told from what it leaves behind.
"""

import pytest

from tests.conftest import HOST


def test_an_answer_that_never_comes_says_what_the_server_did(client):
    assert client.get("/", headers=HOST).status_code in (200, 302)
    server = client.live.server
    server.proc.kill()
    server.proc.wait()
    with pytest.raises(OSError) as failed:
        client.get("/", headers=HOST)
    note, = failed.value.__notes__
    assert note.startswith("GET / wasn't answered whole: the server") and "has ended with" in note and "Its log ends:" in note
