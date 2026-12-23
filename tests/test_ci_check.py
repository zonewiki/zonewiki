"""scripts/ci-check.sh: a v* tag's run in Forgejo's CI leaves a check out only
where main's run on the same commit passed every one (A tag after main's run
in docs/spec/deployment.md); on any doubt the check runs. The scripts run in
a small repository with a run.sh that only says it ran, against a server that
gives Forgejo's answers."""

import http.server
import json
import os
import re
import shutil
import ssl
import subprocess
import threading
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parent.parent
WORKFLOW = ".forgejo/workflows/ci.yml"
MAIN_RUN = 194
RUN_URL = "https://git.example.org/me/zone/actions/runs/194"
TOKEN = "the-runs-own"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")


def a_run(sha, **changes):
    """A run as Forgejo 17.0.2 lists it (actions/runs), its repository, user
    and most of the push left out. Failed, as main's often is: the bench."""
    return {"id": MAIN_RUN, "title": "Release Zonewiki 0.9.0", "workflow_id": "ci.yml", "index_in_repo": 194,
            "ScheduleID": 0, "prettyref": "main", "is_ref_deleted": False, "commit_sha": sha,
            "is_fork_pull_request": False, "need_approval": False, "approved_by": 0, "event": "push",
            "event_payload": json.dumps({"ref": "refs/heads/main", "after": sha}), "trigger_event": "push",
            "status": "failure", "started": "2026-12-23T02:05:19Z", "stopped": "2026-12-23T04:35:44Z",
            "html_url": RUN_URL, **changes}


def the_tags_own_run(sha):
    return a_run(sha, id=195, index_in_repo=195, prettyref="v0.9.0", status="running",
                 event_payload=json.dumps({"ref": "refs/tags/v0.9.0", "after": sha}),
                 html_url="https://git.example.org/me/zone/actions/runs/195")


def the_jobs():
    """Its jobs, as actions/runs/194/jobs gives them (some fields left out)."""
    states = [("e2e", "success"), ("leaks", "success"), ("test", "success"), ("bench", "failure"),
              ("retrieval", "success"), ("image", "success"), ("github", "success")]
    return [{"id": 1029 + i, "run_id": MAIN_RUN, "attempt": 1, "name": name, "needs": None,
             "runs_on": ["docker"], "task_id": 995 + i, "status": status}
            for i, (name, status) in enumerate(states)]


class Forgejo:
    """Answers the two reads; a test changes the answers before the run."""

    def __init__(self, sha):
        self.status = 200
        self.runs = [the_tags_own_run(sha), a_run(sha)]
        self.total = None      # what total_count says; None: as many as listed
        self.jobs = the_jobs()
        self.body = None       # sent as it is, in place of the runs
        self.moved = False     # every read redirected first
        self.asked = []        # (path, Authorization)
        forgejo = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                forgejo.asked.append((self.path, self.headers["Authorization"]))
                if forgejo.moved and "moved" not in self.path:
                    self.send_response(302)
                    self.send_header("Location", f"{self.path}{'&' if '?' in self.path else '?'}moved")
                    self.end_headers()
                    return
                body = forgejo.answer(self.path.removesuffix("?moved"))
                self.send_response(forgejo.status if body is not None else 404)
                self.end_headers()
                self.wfile.write((body or "").encode())

            def log_message(self, *args):
                pass

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.url = f"http://127.0.0.1:{self.server.server_port}"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def use_tls(self, folder):
        """https from here on, with a certificate nobody trusts yet."""
        cert, key = folder / "cert.pem", folder / "key.pem"
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-subj", "/CN=localhost",
                        "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", key, "-out", cert], check=True, capture_output=True)
        context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        context.load_cert_chain(cert, key)
        self.server.socket = context.wrap_socket(self.server.socket, server_side=True)
        self.url = self.url.replace("http:", "https:")
        return cert

    def answer(self, path):
        actions = "/api/v1/repos/me/zone/actions/runs"
        if path.startswith(actions + "?"):
            total = len(self.runs) if self.total is None else self.total
            return self.body or json.dumps({"workflow_runs": self.runs, "total_count": total})
        if path == f"{actions}/{MAIN_RUN}/jobs":
            return json.dumps(self.jobs)
        return None


class Checkout:
    """The tagged commit as the job has it, and what a check there did."""

    def __init__(self, path):
        self.path = path
        for name in ("scripts/ci-check.sh", "scripts/main-checked.mjs", "scripts/check-release-tag.sh",
                     "scripts/check-tag-message.sh", WORKFLOW):
            (path / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(REPO / name, path / name)
        (path / "run.sh").write_text('#!/bin/sh\necho "ran $1, token ${CHECKS_TOKEN:-none}"\n')
        (path / "run.sh").chmod(0o755)
        config = path / "go" / "internal" / "store" / "config.go"
        config.parent.mkdir(parents=True)
        config.write_text('package store\n\nconst Version = "0.9.0"\n')
        self.git("init", "-q")
        self.git("add", ".")
        self.git("commit", "-q", "-m", "Release")
        self.git("tag", "-a", "v0.9.0", "-m", "Zonewiki 0.9.0")
        self.sha = self.git("rev-parse", "HEAD").strip()
        self.forgejo = Forgejo(self.sha)

    def git(self, *args):
        return subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.org",
                               "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false", *args],
                              cwd=self.path, check=True, capture_output=True, text=True).stdout

    def check(self, name="test", ref="refs/tags/v0.9.0", event="push", **env):
        env = {"PATH": os.environ["PATH"], "HOME": str(self.path), "GITHUB_EVENT_NAME": event, "GITHUB_REF": ref,
               "GITHUB_REPOSITORY": "me/zone", "GITHUB_SERVER_URL": self.forgejo.url, "CHECKS_TOKEN": TOKEN, **env}
        return subprocess.run(["sh", "scripts/ci-check.sh", name], cwd=self.path, env=env,
                              capture_output=True, text=True, timeout=60)

    def runs_the_check(self, name="test", **how):
        done = self.check(name, **how)
        assert done.returncode == 0, done.stderr
        assert done.stdout == f"ran {name}, token none\n"
        return done.stderr


@pytest.fixture
def checkout(tmp_path):
    made = Checkout(tmp_path)
    yield made
    made.forgejo.server.shutdown()
    made.forgejo.server.server_close()


def matrix():
    ci = (REPO / WORKFLOW).read_text(encoding="utf-8")
    return re.search(r"\n        check: \[(.*)\]\n", ci).group(1).split(", ")


def main_run(checkout):
    return checkout.forgejo.runs[1]


@pytest.mark.parametrize("name", matrix())
def test_a_tag_takes_mains_result(checkout, name):
    done = checkout.check(name)
    assert done.returncode == 0, done.stderr
    assert "ran " not in done.stdout
    assert f"./run.sh {name}" in done.stdout and RUN_URL in done.stdout and checkout.sha in done.stdout
    # Asked for this commit, with the run's own token.
    assert [path.split("/actions/")[1] for path, _ in checkout.forgejo.asked] == \
        [f"runs?head_sha={checkout.sha}&limit=50", "runs/194/jobs"]
    assert {auth for _, auth in checkout.forgejo.asked} == {f"token {TOKEN}"}


def test_a_main_run_that_passed_whole_counts(checkout):
    main_run(checkout)["status"] = "success"
    for job in checkout.forgejo.jobs:
        job["status"] = "success"
    assert RUN_URL in checkout.check().stdout


@pytest.mark.parametrize("how", [
    {"ref": "refs/heads/main"},
    {"ref": "refs/pull/7/head", "event": "pull_request"},
    {"event": "pull_request"},
    {"event": "workflow_dispatch"},
    {"ref": "refs/heads/v0.9.0"},
])
def test_only_a_pushed_tag_asks(checkout, how):
    checkout.runs_the_check(**how)
    assert checkout.forgejo.asked == []


@pytest.mark.parametrize("changes", [
    pytest.param({"commit_sha": "0" * 40}, id="another commit"),
    pytest.param({"workflow_id": "codeql.yml"}, id="another workflow"),
    pytest.param({"event": "pull_request"}, id="a pull request"),
    pytest.param({"event": "workflow_dispatch"}, id="started by hand"),
    pytest.param({"trigger_event": "schedule"}, id="a schedule"),
    pytest.param({"event_payload": json.dumps({"ref": "refs/heads/dev"})}, id="another branch"),
    pytest.param({"event_payload": json.dumps({"ref": "refs/tags/main"})}, id="a tag named main"),
    pytest.param({"event_payload": "{}"}, id="no ref"),
    pytest.param({"event_payload": "?"}, id="an unreadable push"),
    pytest.param({"status": "running"}, id="running"),
    pytest.param({"status": "waiting"}, id="waiting"),
    pytest.param({"status": "cancelled"}, id="cancelled"),
    pytest.param({"status": None}, id="no status"),
    pytest.param({"html_url": None}, id="no address for the log"),
])
def test_another_run_doesnt_count(checkout, changes):
    main_run(checkout).update(changes)
    assert "The checks run: " in checkout.runs_the_check()


@pytest.mark.parametrize("status", ["failure", "cancelled", "skipped", "running", "waiting", "blocked", "unknown", None])
@pytest.mark.parametrize("job", matrix())
def test_every_check_must_have_passed(checkout, job, status):
    next(j for j in checkout.forgejo.jobs if j["name"] == job)["status"] = status
    checkout.runs_the_check("leaks")


def test_a_missing_check_doesnt_count(checkout):
    checkout.forgejo.jobs = [j for j in checkout.forgejo.jobs if j["name"] != "e2e"]
    checkout.runs_the_check()


def test_two_jobs_of_a_checks_name_dont_count(checkout):
    checkout.forgejo.jobs.append(dict(checkout.forgejo.jobs[0], id=2000, status="failure"))
    checkout.runs_the_check()


def test_another_runs_jobs_dont_count(checkout):
    for job in checkout.forgejo.jobs:
        job["run_id"] = 193
    checkout.runs_the_check()


def test_no_run_for_main_doesnt_count(checkout):
    checkout.forgejo.runs = checkout.forgejo.runs[:1]
    checkout.runs_the_check()


def test_a_list_cut_short_doesnt_count(checkout):
    checkout.forgejo.total = 3
    assert "listed 2 of 3 runs" in checkout.runs_the_check()


@pytest.mark.parametrize("status", [201, 401, 403, 404, 500])
def test_an_error_doesnt_count(checkout, status):
    # Even with a whole answer in its body.
    checkout.forgejo.status = status
    assert f"answered {status}" in checkout.runs_the_check()


@pytest.mark.parametrize("body", ["{", "null", "[]", "{}", '{"workflow_runs": null, "total_count": 0}', "<html>"])
def test_an_unreadable_answer_doesnt_count(checkout, body):
    checkout.forgejo.body = body
    checkout.runs_the_check()


@pytest.mark.parametrize("jobs", [None, {}, {"message": "no"}, []])
def test_unreadable_jobs_dont_count(checkout, jobs):
    checkout.forgejo.jobs = jobs
    checkout.runs_the_check()


def test_a_redirect_isnt_followed(checkout):
    checkout.forgejo.moved = True
    checkout.runs_the_check()
    assert len(checkout.forgejo.asked) == 1


@pytest.mark.skipif(shutil.which("openssl") is None, reason="openssl not installed")
def test_the_token_goes_to_no_server_with_a_wrong_certificate(checkout, tmp_path):
    # Whatever the environment says: with 0, node would check none.
    cert = checkout.forgejo.use_tls(tmp_path)
    checkout.runs_the_check(NODE_TLS_REJECT_UNAUTHORIZED="0")
    checkout.runs_the_check()
    assert checkout.forgejo.asked == []
    done = checkout.check(NODE_TLS_REJECT_UNAUTHORIZED="0", NODE_EXTRA_CA_CERTS=str(cert))
    assert RUN_URL in done.stdout, done.stderr


def test_no_server_and_no_node_run_the_check(checkout, tmp_path):
    checkout.runs_the_check(GITHUB_SERVER_URL="http://127.0.0.1:1")
    # The tools the script needs, without node.
    tools = tmp_path / "bin"
    tools.mkdir()
    for tool in ("sh", "git", "dirname"):
        (tools / tool).symlink_to(shutil.which(tool))
    checkout.runs_the_check(PATH=str(tools))


def test_a_new_check_in_the_matrix_must_have_passed_too(checkout):
    workflow = checkout.path / WORKFLOW
    ci = workflow.read_text(encoding="utf-8")
    workflow.write_text(ci.replace("check: [test, ", "check: [fuzz, test, "), encoding="utf-8")
    checkout.runs_the_check()
    checkout.forgejo.jobs.append(dict(checkout.forgejo.jobs[0], id=2000, name="fuzz"))
    assert RUN_URL in checkout.check().stdout


def test_a_check_the_matrix_doesnt_name_runs(checkout):
    assert "not in ci.yml's matrix" in checkout.runs_the_check("bench")


@pytest.mark.parametrize("matrix_line", ["check: test", "check: []", "check: [test] # and more", "checks: [test]",
                                         "check: [test]\n        check: [e2e]"])
def test_a_matrix_it_cant_read_runs_the_check(checkout, matrix_line):
    workflow = checkout.path / WORKFLOW
    ci = workflow.read_text(encoding="utf-8")
    workflow.write_text(re.sub(r"check: \[test, .*\]", matrix_line, ci), encoding="utf-8")
    assert "matrix in ci.yml can't be read" in checkout.runs_the_check()


def test_the_tag_itself_is_checked_still(checkout):
    # What main's run couldn't check: the version, and the message.
    checkout.git("tag", "-a", "v0.9.1", "-m", "Zonewiki 0.9.1")
    done = checkout.check(ref="refs/tags/v0.9.1")
    assert done.returncode == 1 and "The tag v0.9.1 isn't the version" in done.stderr
    assert "Not run again" not in done.stdout and "ran " not in done.stdout
    checkout.git("tag", "-f", "-a", "v0.9.0", "-m", "Thanks @anna")
    done = checkout.check()
    assert done.returncode == 1 and "@anna" in done.stderr
    checkout.git("tag", "-f", "v0.9.0")
    done = checkout.check()
    assert done.returncode == 1 and "isn't an annotated tag" in done.stderr


def test_a_failed_check_fails_the_job(checkout):
    (checkout.path / "run.sh").write_text("#!/bin/sh\nexit 3\n")
    assert checkout.check(ref="refs/heads/main").returncode == 3


def test_the_workflow_runs_the_checks_through_it():
    ci = (REPO / WORKFLOW).read_text(encoding="utf-8")
    checks = ci[ci.index("\n  checks:\n"):ci.index("\n  bench:\n")]
    assert "\n        run: scripts/ci-check.sh ${{ matrix.check }}\n" in checks
    assert "\n          CHECKS_TOKEN: ${{ github.token }}\n" in checks
    # The jobs' names are the matrix's, by which main's are found.
    assert "\n    name: ${{ matrix.check }}\n" in checks
    # The step always runs: no condition of its own could leave a check out.
    assert not re.search(r"\n {6,}(- )?if:", checks) and "continue-on-error" not in checks
