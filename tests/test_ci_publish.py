"""Forgejo's github job (.forgejo/workflows/ci.yml) pushes only the commit its
own run checked (Publishing to GitHub in docs/spec/deployment.md). Its step
runs here as the workflow has it, between repositories on disk: git takes a
folder for git@github.com, and GitHub's host key is a stand-in's."""

import os
import shutil
import subprocess
import textwrap
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parent.parent
FINGERPRINT = "SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU"
TAG = "refs/tags/v0.9.0"

pytestmark = pytest.mark.skipif(shutil.which("bash") is None, reason="bash not installed")


def the_step():
    ci = (REPO / ".forgejo" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    step = ci[ci.index("\n      - name: Push to the other repository\n"):]
    return textwrap.dedent(step[step.index("\n        run: |\n") + len("\n        run: |\n"):])


class Release:
    """origin (Forgejo), other (GitHub) and job, the checkout of the run's
    commit with the lightweight tag actions/checkout makes there."""

    def __init__(self, path):
        self.path, self.home = path, path / "home"
        self.origin, self.other, self.job = path / "origin", path / "me" / "zone.git", path / "job"
        tools = path / "tools"
        for folder in (self.home, self.origin, self.other, tools):
            folder.mkdir(parents=True)
        for tool, says in (("ssh-keyscan", "github.com key"), ("ssh-keygen", f"256 {FINGERPRINT} github.com")):
            (tools / tool).write_text(f"#!/bin/sh\necho '{says}'\n")
            (tools / tool).chmod(0o755)
        self.env = {"PATH": f"{tools}:{os.environ['PATH']}", "HOME": str(self.home), "GIT_CONFIG_NOSYSTEM": "1"}
        (self.home / ".gitconfig").write_text(
            f'[user]\n\tname = t\n\temail = t@example.org\n[url "{path}/"]\n\tinsteadOf = git@github.com:\n')
        self.git(self.other, "init", "-q", "--bare")
        self.git(self.origin, "init", "-q", "-b", "main")
        shutil.copytree(REPO / "scripts", self.origin / "scripts", ignore=shutil.ignore_patterns("tiptap-bundle"))
        self.git(self.origin, "add", ".")
        self.checked = self.commit("Release")
        self.git(self.origin, "tag", "-a", "v0.9.0", "-m", "Zonewiki 0.9.0")
        self.git(path, "clone", "-q", str(self.origin), str(self.job))
        self.git(self.job, "checkout", "-q", "--detach", self.checked)
        self.git(self.job, "tag", "-f", "v0.9.0", self.checked)

    def git(self, cwd, *args):
        return subprocess.run(["git", *args], cwd=cwd, env=self.env, check=True, capture_output=True, text=True).stdout

    def commit(self, message):
        self.git(self.origin, "commit", "-q", "--allow-empty", "-m", message)
        return self.git(self.origin, "rev-parse", "HEAD").strip()

    def publish(self, ref=TAG, check=""):
        env = {**self.env, "GITHUB_REF": ref, "GITHUB_REF_NAME": ref.split("/", 2)[2],
               "PUBLISH_REPO": "me/zone", "PUBLISH_KEY": "a key", "PUBLISH_CHECK": check}
        return subprocess.run(["bash", "-c", the_step()], cwd=self.job, env=env,
                              capture_output=True, text=True, timeout=60)

    def published(self):
        lines = self.git(self.other, "for-each-ref", "--format=%(refname) %(objectname)").splitlines()
        return dict(line.split(" ") for line in lines)


@pytest.fixture
def release(tmp_path):
    return Release(tmp_path)


def test_the_tag_goes_as_it_is(release):
    done = release.publish()
    assert done.returncode == 0, done.stderr
    # The annotated tag itself, with its message.
    assert release.published() == {TAG: release.git(release.origin, "rev-parse", TAG).strip()}
    assert release.git(release.other, "for-each-ref", "--format=%(objecttype) %(contents)", TAG).strip() == "tag Zonewiki 0.9.0"


def refused(release, *says, **how):
    done = release.publish(**how)
    assert done.returncode != 0 and release.published() == {}
    for words in says:
        assert words in done.stderr


def test_a_tag_moved_since_the_run_began_is_refused(release):
    moved = release.commit("Not checked yet")
    release.git(release.origin, "tag", "-f", "-a", "v0.9.0", "-m", "Zonewiki 0.9.0")
    refused(release, release.checked, moved)


def test_a_tag_moved_while_the_job_runs_is_refused(release):
    # PUBLISH_CHECK is the job's last wait before the push.
    refused(release, release.checked, check=f"cd '{release.origin}' && git commit -q --allow-empty -m Later "
                                            "&& git tag -f -a v0.9.0 -m 'Zonewiki 0.9.0'")


def test_a_tag_made_again_with_a_mention_is_refused(release):
    # The same commit, but the checks saw another message.
    release.git(release.origin, "tag", "-f", "-a", "v0.9.0", "-m", "Thanks @anna")
    refused(release, "@anna")


def test_a_lightweight_or_deleted_tag_is_refused(release):
    release.git(release.origin, "tag", "-f", "v0.9.0", release.checked)
    refused(release, "isn't an annotated tag")
    release.git(release.origin, "tag", "-d", "v0.9.0")
    refused(release)


def test_main_goes_at_the_runs_own_commit(release):
    release.commit("Not checked yet")
    done = release.publish(ref="refs/heads/main")
    assert done.returncode == 0, done.stderr
    assert release.published() == {"refs/heads/main": release.checked}
