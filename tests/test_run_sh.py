"""run.sh's container calls and the pre-commit hook, against a fake engine.

A stub `podman` first on PATH records its arguments, so these run without a
container engine. run.sh and the hook are copied into a scratch git repo:
run.sh works in its own folder, and git calls with a temporary index must not
touch this repo's.
"""

import contextlib
import fcntl
import os
import re
import shutil
import signal
import subprocess
import time
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parent.parent
# How ask runs its command through scripts/gocache.sh, as the engine logs it.
wrap = 'sh -c if [ -f "$0" ]; then exec sh "$0" "$@"; fi; exec "$@" '

FAKE_ENGINE = """#!/bin/sh
echo "$*" >> "$FAKE_LOG"
case "$1" in
  build)
    echo "debconf: noise a RUN step prints"
    [ -z "$FAKE_BUILD_FAILS" ] || exit 1
    while [ "$1" != --iidfile ]; do shift; done
    echo fake-image > "$2" ;;
  compose) echo "env ZONE_BIND=$ZONE_BIND ZONE_UID=$ZONE_UID ZONE_GID=$ZONE_GID ZONE_BUILD=$ZONE_BUILD" >> "$FAKE_LOG"
    case " $* " in *" run "*) exit "${FAKE_EXIT:-0}" ;; esac ;;
  create) echo fake-container ;;
  ps) [ -z "$FAKE_PS" ] || echo "$FAKE_PS" ;;
  logs) echo "${FAKE_LOGS-Zonewiki 0.5 (fake) listening on [::]:5080}" ;;
  inspect) echo "$FAKE_STARTED" ;;
  image) exit 1 ;;
  run|start)
    case "$*" in *--cpus=*) [ -z "$FAKE_NO_LIMITS" ] || exit 126 ;; esac
    sleep "${FAKE_RUN_SECONDS:-0}"
    exit "${FAKE_EXIT:-0}" ;;
esac
exit 0
"""

pytestmark = pytest.mark.skipif(not shutil.which("bash"), reason="needs bash")


def _git(cwd, *args, env=None):
    return subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@t", *args],
                          cwd=cwd, env=env, capture_output=True, text=True)


@pytest.fixture
def sandbox(tmp_path):
    """A git repo with run.sh and the hook, and an env whose engine is the stub.
    A checkout to run.sh: the Containerfile and the compose files beside it."""
    repo = tmp_path / "repo"
    (repo / ".githooks").mkdir(parents=True)
    for name in ("run.sh", "Containerfile", "compose.yaml", "compose.build.yaml", "compose.podman.yaml"):
        shutil.copy(REPO / name, repo / name)
    shutil.copy(REPO / ".githooks" / "pre-commit", repo / ".githooks" / "pre-commit")
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    engine = bin_dir / "podman"
    engine.write_text(FAKE_ENGINE)
    engine.chmod(0o755)
    env = {k: v for k, v in os.environ.items()
           if not k.startswith(("GIT_", "ZONE_"))}
    # Without a local gitleaks where it has a folder of its own (the tools
    # image): the hook then takes the engine, which is what is tested here.
    path = [d for d in env.get("PATH", "").split(os.pathsep)
            if d and not (os.path.exists(os.path.join(d, "gitleaks")) and not os.path.exists(os.path.join(d, "bash")))]
    env["PATH"] = os.pathsep.join([str(bin_dir), *path])
    env["FAKE_LOG"] = str(tmp_path / "engine.log")
    # A machine of 16 threads, not in CI: ./run.sh test runs Go's tests and
    # pytest at the same time there.
    env.pop("CI", None)
    nproc = bin_dir / "nproc"
    nproc.write_text("#!/bin/sh\necho 16\n")
    nproc.chmod(0o755)
    _git(repo, "init", "-q")
    _git(repo, "config", "core.hooksPath", ".githooks")
    (repo / "notes.txt").write_text("one\n")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "init")
    return repo, env, tmp_path / "engine.log"


def _engine_calls(log, verb):
    return [l for l in log.read_text().splitlines() if l.startswith(verb + " ")]


def test_leaks_passes_an_absolute_index_inside_the_repo(sandbox):
    repo, env, log = sandbox
    env["GIT_INDEX_FILE"] = str(repo / ".git" / "index.lock")
    r = subprocess.run(["./run.sh", "leaks", "--pre-commit", "--staged"],
                       cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    assert "-e GIT_INDEX_FILE=/repo/.git/index.lock" in run


def test_leaks_passes_a_relative_index(sandbox):
    repo, env, log = sandbox
    env["GIT_INDEX_FILE"] = ".git/next-index-1.lock"
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    assert "-e GIT_INDEX_FILE=/repo/.git/next-index-1.lock" in run


def test_leaks_refuses_an_index_outside_the_repo(sandbox, tmp_path):
    repo, env, log = sandbox
    env["GIT_INDEX_FILE"] = str(tmp_path / "elsewhere.lock")
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 2
    assert "outside the repo" in r.stderr
    assert not log.exists() or not _engine_calls(log, "run")


def test_leaks_without_an_index_passes_none(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    assert "GIT_INDEX_FILE" not in run


@pytest.fixture
def worktree(sandbox):
    """A git worktree of the sandbox's repo, with run.sh and the hook in it."""
    repo, env, log = sandbox
    _git(repo, "add", "run.sh", ".githooks")
    _git(repo, "commit", "-q", "--no-verify", "-m", "the scripts")
    tree = repo.parent / "tree"
    assert _git(repo, "worktree", "add", "-q", str(tree), "-b", "feature").returncode == 0
    return repo, tree, env, log


def test_leaks_in_a_worktree_mounts_the_repos_git_folder(worktree):
    """.git is a file there, naming the repo's .git by its host path: the
    container gets that folder at the same path, read-only."""
    repo, tree, env, log = worktree
    r = subprocess.run(["./run.sh", "leaks"], cwd=tree, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    git_dir = (repo / ".git").resolve()
    assert f"-v {git_dir}:{git_dir}:ro,z " in run and f"-v {tree.resolve()}:/repo:z" in run
    assert "GIT_INDEX_FILE" not in run


def test_leaks_in_the_repo_itself_mounts_nothing_more(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    assert run.count(" -v ") == 1


def test_tmp_is_in_memory_in_a_local_run_and_in_ci(sandbox):
    """The tests make and delete many small wikis under /tmp: on the
    container's overlay that was 1.27 GB of SSD writes for one package of Go
    tests, 19 MB in memory (2026-12-08), and in CI's copy the tests spent
    their time waiting for the disk's syncs (2026-12-23)."""
    repo, env, log = sandbox
    for copied, call in (("", "run"), ("1", "create")):
        env["ZONE_COPY_REPO"] = copied
        r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env, capture_output=True, text=True)
        assert r.returncode == 0, r.stderr
        (made,) = _engine_calls(log, call)
        assert " --tmpfs /tmp:rw,exec,size=8g " in made
        log.unlink()


def test_leaks_in_a_worktree_passes_its_index_by_its_own_path(worktree, tmp_path):
    repo, tree, env, log = worktree
    index = (repo / ".git").resolve() / "worktrees" / "tree" / "index.lock"
    env["GIT_INDEX_FILE"] = str(index)
    r = subprocess.run(["./run.sh", "leaks", "--pre-commit", "--staged"], cwd=tree, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    assert f"-e GIT_INDEX_FILE={index} " in run
    # One in neither place still can't be reached.
    log.unlink()
    env["GIT_INDEX_FILE"] = str(tmp_path / "elsewhere.lock")
    r = subprocess.run(["./run.sh", "leaks"], cwd=tree, env=env, capture_output=True, text=True)
    assert r.returncode == 2 and "outside the repo" in r.stderr and not log.exists()


@pytest.mark.parametrize("commit_args", [[], ["-a"], ["notes.txt"]])
def test_hook_scans_a_commit_in_a_worktree(worktree, commit_args):
    """The regression: in a worktree the scan didn't run (exit 2), and the
    commit went in unchecked."""
    repo, tree, env, log = worktree
    if not _no_local_gitleaks(env):
        pytest.skip("a local gitleaks takes the hook's other path")
    (tree / "notes.txt").write_text("two\n")
    if not commit_args:
        _git(tree, "add", "notes.txt")
    r = _git(tree, "commit", "-q", "-m", "change", *commit_args, env=env)
    assert r.returncode == 0 and "didn't run" not in r.stderr, r.stderr
    (run,) = _engine_calls(log, "run")
    git_dir = (repo / ".git").resolve()
    assert f"-v {git_dir}:{git_dir}:ro,z " in run and "--pre-commit --staged" in run
    if commit_args:   # a temporary index, beside the worktree's own
        assert f"-e GIT_INDEX_FILE={git_dir}/worktrees/tree/" in run
    env["FAKE_EXIT"] = "3"
    (tree / "notes.txt").write_text("three\n")
    r = _git(tree, "commit", "-q", "-m", "leak", "-a", env=env)
    assert r.returncode != 0 and "commit refused" in r.stderr


def test_copy_mode_removes_its_container_and_volumes(sandbox):
    repo, env, log = sandbox
    env["ZONE_COPY_REPO"] = "1"
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (create,) = _engine_calls(log, "create")
    # No --rm: podman's would leave the anonymous volumes; the trap removes both.
    assert create.startswith("create ") and "--rm" not in create
    assert _engine_calls(log, "start") == ["start -a fake-container"]
    assert _engine_calls(log, "rm") == ["rm -f -v fake-container"]


def test_a_ci_run_removes_what_a_cancelled_run_left(sandbox):
    """A cancelled job's tests go on in their container (the runner kills
    only the job's own): the next run of the repository removes them, and
    leaves its own run's and another repository's alone."""
    repo, env, log = sandbox
    env.update(ZONE_COPY_REPO="1", GITHUB_RUN_ID="8", GITHUB_REPOSITORY="me/zone",
               FAKE_PS="old1 me/zone#7\nmine me/zone#8\nold2 me/zone#6\nother you/zone#7\nlong me/zone#81")
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "an earlier run left behind" in r.stderr
    assert _engine_calls(log, "rm") == ["rm -f -v old1 old2 long", "rm -f -v fake-container"]
    (create,) = _engine_calls(log, "create")
    assert "--label zonewiki-ci-run=me/zone#8 " in create
    # Nothing left: nothing removed, nothing said. Outside CI: no label, no look.
    for change, labelled in (({"FAKE_PS": "mine me/zone#8"}, True), ({"GITHUB_RUN_ID": ""}, False)):
        log.unlink()
        r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env={**env, **change}, capture_output=True, text=True)
        assert r.returncode == 0 and "left behind" not in r.stderr, r.stderr
        assert _engine_calls(log, "rm") == ["rm -f -v fake-container"]
        assert ("--label zonewiki-ci-run" in _engine_calls(log, "create")[0]) == labelled
        assert bool(_engine_calls(log, "ps")) == labelled


def test_build_output_is_hidden_and_a_first_build_says_so(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "debconf" not in r.stdout + r.stderr
    assert "Building the zonewiki-tools image from Containerfile.tools (first time" in r.stderr
    assert "Scanning the git history for secrets" in r.stderr
    (build,) = _engine_calls(log, "build")
    assert "-t zonewiki-tools -f Containerfile.tools" in build
    (run,) = _engine_calls(log, "run")
    assert " fake-image gitleaks " in run


def test_binaries_say_what_they_build_and_where_it_lands(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "binaries"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "Building the release binaries in the tools image" in r.stderr
    assert f"The binaries are in {repo.resolve()}/dist/." in r.stderr
    run = log.read_text()   # the script spans lines; each target is named as it builds
    assert 'echo "==> dist/$name"' in run
    # Copied into the container (CI), nothing comes back, and it says so.
    env["ZONE_COPY_REPO"] = "1"
    r = subprocess.run(["./run.sh", "binaries"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "nothing came back to dist/" in r.stderr and "The binaries are in" not in r.stderr


def test_ask_starts_one_container_and_runs_where_it_is_called(sandbox):
    """The first ask starts zonewiki-ask (the checkout at its own path, the
    two caches as volumes, a process that only waits), and the command
    runs as given, in the caller's folder."""
    repo, env, log = sandbox
    real = repo.resolve()
    (repo / "go").mkdir()
    r = subprocess.run(["../run.sh", "ask", "gopls", "references", "wiki.go:3:6"], cwd=repo / "go", env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "Starting the zonewiki-ask container" in r.stderr
    (build,) = _engine_calls(log, "build")
    assert " -f Containerfile.tools " in build
    (run,) = _engine_calls(log, "run")
    for part in ("-d --rm --init --name zonewiki-ask ", f"-v {real}:{real}:z ",
                 "-v zt-gocache:/root/.cache/go-build -v zt-gopls:/root/.cache/gopls ",
                 " fake-image sleep infinity"):
        assert part in run, part
    assert run.count(" -v ") == 3 and "--privileged" not in run and " -p " not in run
    (exe,) = _engine_calls(log, "exec")
    assert exe == f"exec -i -w {real}/go zonewiki-ask {wrap}{real}/scripts/gocache.sh gopls references wiki.go:3:6"
    # Running already: no second container, only the command.
    log.unlink()
    env["FAKE_STARTED"] = "running"
    r = subprocess.run(["./run.sh", "ask", "ast-grep", "run", "-l", "go", "-p", "f($$$)"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert not _engine_calls(log, "run") and not _engine_calls(log, "build")
    (exe,) = _engine_calls(log, "exec")
    assert exe == f"exec -i -w {real} zonewiki-ask {wrap}{real}/scripts/gocache.sh ast-grep run -l go -p f($$$)"
    log.unlink()
    r = subprocess.run(["./run.sh", "ask-stop"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert _engine_calls(log, "rm") == ["rm -f zonewiki-ask"]
    # Called from outside the checkout, there is nowhere in it to run.
    log.unlink()
    r = subprocess.run([str(repo / "run.sh"), "ask", "pwd"], cwd=repo.parent, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "where it is called from" in r.stderr
    assert not log.exists() or not _engine_calls(log, "exec")


def test_ask_in_a_worktree_mounts_the_main_checkout(worktree):
    # Its .git file names the main checkout's .git by its host path: that
    # checkout is mounted at its own path, and this one, outside it, beside.
    repo, tree, env, log = worktree
    r = subprocess.run(["./run.sh", "ask", "go", "vet", "./..."], cwd=tree, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    real, here = repo.resolve(), tree.resolve()
    assert f"-v {real}:{real}:z -v {here}:{here}:z " in run and f"-w {real} " in run
    (exe,) = _engine_calls(log, "exec")
    assert exe == f"exec -i -w {here} zonewiki-ask {wrap}{here}/scripts/gocache.sh go vet ./..."


def _build_cache(tmp_path):
    """A build cache of eight entries of 64 KB, by the hours they went unused,
    with Go's other files, all older, and the kilobytes it takes on disk."""
    cache, outside = tmp_path / "cache", tmp_path / "outside"
    (cache / "fuzz").mkdir(parents=True)
    outside.mkdir()
    entries, others = {}, []

    def write(path, hours):
        path.parent.mkdir(exist_ok=True)
        path.write_bytes(os.urandom(65536 if re.fullmatch("[0-9a-f]+-.|tool", path.name) else 10))
        os.utime(path, (time.time() - hours * 3600,) * 2)
        return path

    for hours, name in {3: "00/0a-a", 8: "00/0b-d", 1: "00/0c-d", 6: "7f/7a-a", 4: "7f/7b-d", 5: "fe/fa-a"}.items():
        entries[hours] = write(cache / name, hours)
    for hours, name in {7: "fe/fb-d", 2: "fe/fc-d"}.items():  # an executable: a folder, marked used itself
        write(cache / name / "tool", 90)
        os.utime(cache / name, (time.time() - hours * 3600,) * 2)
        entries[hours] = cache / name
    for name in ("README", "trim.txt", "testexpire.txt", "zone.lock", "fuzz/0a-d", "00/0d-x", "00/0d-d.tmp"):
        others.append(write(cache / name, 99))
    others.append(write(outside / "0a-d", 99))
    (cache / "ff").symlink_to(outside)
    size = int(subprocess.run(["du", "-sk", str(cache)], capture_output=True, text=True, check=True).stdout.split()[0])
    return cache, entries, others, size


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
@pytest.mark.parametrize("over, held, gone", [(False, False, set()), (True, False, {6, 7, 8}), (True, True, set())])
def test_gocache_trims_what_went_unused_longest_only_over_its_cap_and_unused(tmp_path, over, held, gone):
    cache, entries, others, size = _build_cache(tmp_path)
    env = dict(os.environ, GOCACHE=str(cache), ZONE_GOCACHE_CAP_KB=str(size - 1 if over else size + 64),
               ZONE_GOCACHE_WAIT_S="1")
    script = str(REPO / "scripts" / "gocache.sh")
    with open(cache / "zone.lock", "a") as lock:
        if held:  # another command builds for longer than the wait
            fcntl.flock(lock, fcntl.LOCK_SH)
        r = subprocess.run(["sh", script, "sh", "-c", "exit 7"], env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 7, r.stderr
    assert {hours for hours, path in entries.items() if not path.exists()} == gone
    assert [path for path in others if not path.exists()] == []
    assert ("over its cap: deleting" in r.stderr) == bool(gone)
    assert ("not trimmed" in r.stderr) == held
    assert "still over" not in r.stderr
    # Measured: not again for an hour, trimmed or not.
    subprocess.run(["sh", script, "true"], env=dict(env, ZONE_GOCACHE_CAP_KB="1"), check=True, timeout=30)
    assert {hours for hours, path in entries.items() if not path.exists()} == gone


@contextlib.contextmanager
def _gocache_waits_to_trim(cache, size):
    """A command that found the cache over its cap and waits for the one
    (the lock given) that builds."""
    env = dict(os.environ, GOCACHE=str(cache), ZONE_GOCACHE_CAP_KB=str(size - 1), ZONE_GOCACHE_WAIT_S="60")
    with open(cache / "zone.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_SH)
        with _gocache(env, "echo trimmer; exit 7") as run:
            try:
                assert "over its cap: waiting" in run.stderr.readline()
                yield run, lock, env
            finally:
                fcntl.flock(lock, fcntl.LOCK_UN)


def _gocache(env, command):
    return subprocess.Popen(["sh", str(REPO / "scripts" / "gocache.sh"), "sh", "-c", command], env=env, text=True,
                            stdout=subprocess.PIPE, stderr=subprocess.PIPE)


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
def test_gocache_trims_once_the_command_that_builds_ends(tmp_path):
    cache, entries, _, size = _build_cache(tmp_path)
    with _gocache_waits_to_trim(cache, size) as (run, lock, _):
        with pytest.raises(subprocess.TimeoutExpired):
            run.wait(0.3)
        assert all(path.exists() for path in entries.values())
        fcntl.flock(lock, fcntl.LOCK_UN)
        out, err = run.communicate(timeout=30)
    assert (run.returncode, out) == (7, "trimmer\n"), err
    assert {hours for hours, path in entries.items() if not path.exists()} == {6, 7, 8}, err


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
def test_gocache_queues_a_command_behind_one_that_waits_to_trim(tmp_path):
    cache, entries, _, size = _build_cache(tmp_path)
    with _gocache_waits_to_trim(cache, size) as (_, lock, env):
        with _gocache(env, f"test -e '{entries[8]}' || echo after the trim") as late:
            assert "Waiting for another command to trim" in late.stderr.readline()
            with pytest.raises(subprocess.TimeoutExpired):
                late.wait(0.3)
            fcntl.flock(lock, fcntl.LOCK_UN)
            out, err = late.communicate(timeout=30)
    assert (late.returncode, out) == (0, "after the trim\n"), err


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
def test_gocache_queues_no_longer_than_the_wait(tmp_path):
    cache, _, _, size = _build_cache(tmp_path)
    with _gocache_waits_to_trim(cache, size) as (run, _, env):
        with _gocache(dict(env, ZONE_GOCACHE_WAIT_S="1"), "echo ran") as late:
            out, err = late.communicate(timeout=30)
        assert (late.returncode, out) == (0, "ran\n"), err
        assert "Waiting for another command to trim" in err
        assert run.poll() is None


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
@pytest.mark.parametrize("over, busy, checked", [(False, "zone.lock", True), (True, "zone.measuring", False)])
def test_gocache_waits_for_nobody_under_its_cap_or_while_another_measures(tmp_path, over, busy, checked):
    cache, entries, _, size = _build_cache(tmp_path)
    env = dict(os.environ, GOCACHE=str(cache), ZONE_GOCACHE_CAP_KB=str(size - 1 if over else size + 64),
               ZONE_GOCACHE_WAIT_S="1")  # a wait would be said
    with open(cache / busy, "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_SH)
        with _gocache(env, "echo ran") as run:
            out, err = run.communicate(timeout=30)
    assert (run.returncode, out, err) == (0, "ran\n", "")
    assert (cache / "zone.checked").exists() == checked
    assert all(path.exists() for path in entries.values())


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
def test_gocache_measures_again_after_a_clock_set_back(tmp_path):
    cache, entries, _, size = _build_cache(tmp_path)
    (cache / "zone.checked").touch()
    os.utime(cache / "zone.checked", (time.time() + 86400,) * 2)
    env = dict(os.environ, GOCACHE=str(cache), ZONE_GOCACHE_CAP_KB=str(size - 1))
    with _gocache(env, "echo ran") as run:
        out, err = run.communicate(timeout=30)
    assert (run.returncode, out) == (0, "ran\n"), err
    assert {hours for hours, path in entries.items() if not path.exists()} == {6, 7, 8}, err
    assert (cache / "zone.checked").stat().st_mtime <= time.time()


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
def test_gocache_runs_nothing_after_a_sigterm_while_it_waits(tmp_path):
    """The script is process 1 in quick's and crash's containers, where the
    kernel drops a signal that has no handler: 143, not -15, shows it has one."""
    with open(tmp_path / "zone.gate", "a") as gate:
        fcntl.flock(gate, fcntl.LOCK_EX)
        with _gocache(dict(os.environ, GOCACHE=str(tmp_path), ZONE_GOCACHE_WAIT_S="60"), "echo ran") as run:
            try:
                assert "Waiting for another command to trim" in run.stderr.readline()
                run.terminate()
            finally:
                fcntl.flock(gate, fcntl.LOCK_UN)
            out, err = run.communicate(timeout=30)
    assert (run.returncode, out) == (143, ""), err


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
@pytest.mark.parametrize("named", ["link", "cache"])
def test_gocache_trims_the_cache_it_measured_however_it_is_named(tmp_path, named):
    cache, entries, _, size = _build_cache(tmp_path)
    (tmp_path / "link").symlink_to(cache)
    (tmp_path / "elsewhere" / "cache").mkdir(parents=True)  # where CDPATH would lead a relative name
    env = dict(os.environ, GOCACHE=named, CDPATH=str(tmp_path / "elsewhere"), ZONE_GOCACHE_CAP_KB=str(size - 1))
    r = subprocess.run(["sh", str(REPO / "scripts" / "gocache.sh"), "echo", "ran"], env=env, cwd=tmp_path,
                       capture_output=True, text=True, timeout=30)
    assert (r.returncode, r.stdout) == (0, "ran\n"), r.stderr
    assert {hours for hours, path in entries.items() if not path.exists()} == {6, 7, 8}, r.stderr


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
def test_gocache_runs_the_command_once_another_ones_trim_is_done(tmp_path):
    with open(tmp_path / "zone.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        with subprocess.Popen(["sh", str(REPO / "scripts" / "gocache.sh"), "sh", "-c", "echo ran; exit 7"],
                              env=dict(os.environ, GOCACHE=str(tmp_path)), text=True,
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE) as run:
            try:
                assert "Waiting for another command's trim" in run.stderr.readline()
                with pytest.raises(subprocess.TimeoutExpired):
                    run.wait(0.3)
            finally:    # it waits without end, and the test for it
                fcntl.flock(lock, fcntl.LOCK_UN)
            out, err = run.communicate(timeout=30)
    assert (run.returncode, out) == (7, "ran\n"), err


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
@pytest.mark.parametrize("broken", ["sort", "rm"])
def test_gocache_runs_the_command_when_the_trim_fails(tmp_path, broken):
    cache, entries, _, size = _build_cache(tmp_path)
    bin_ = tmp_path / "bin"
    bin_.mkdir()
    (bin_ / broken).write_text("#!/bin/sh\nexit 1\n")
    (bin_ / broken).chmod(0o755)
    env = dict(os.environ, PATH=f"{bin_}:{os.environ['PATH']}", GOCACHE=str(cache), ZONE_GOCACHE_CAP_KB=str(size - 1))
    r = subprocess.run(["sh", str(REPO / "scripts" / "gocache.sh"), "sh", "-c", "echo ran; exit 7"], env=env,
                       capture_output=True, text=True, timeout=30)
    assert (r.returncode, r.stdout) == (7, "ran\n"), r.stderr
    assert "still over its cap" in r.stderr
    assert all(path.exists() for path in entries.values())


@pytest.mark.skipif(not shutil.which("flock"), reason="no flock")
@pytest.mark.parametrize("broken", ["lock", "gate", "measuring", "du"])
def test_gocache_runs_the_command_when_it_cannot_check(tmp_path, broken):
    cache, bin_ = tmp_path / "cache", tmp_path / "bin"
    cache.mkdir()
    bin_.mkdir()
    if broken != "du":  # can't be opened for writing
        (cache / f"zone.{broken}").mkdir()
    else:
        (bin_ / "du").write_text("#!/bin/sh\nexit 1\n")
        (bin_ / "du").chmod(0o755)
    env = dict(os.environ, PATH=f"{bin_}:{os.environ['PATH']}", GOCACHE=str(cache), ZONE_GOCACHE_CAP_KB="1")
    r = subprocess.run(["sh", str(REPO / "scripts" / "gocache.sh"), "echo", "ran"], env=env,
                       capture_output=True, text=True, timeout=30)
    assert (r.returncode, r.stdout) == (0, "ran\n"), r.stderr
    assert not (cache / "zone.checked").exists()


def test_each_command_says_what_it_does(sandbox, tmp_path):
    repo, env, log = sandbox
    wiki = tmp_path / "wiki"
    wiki.mkdir()
    (repo / ".env").write_text(f"ZONE_DATA={wiki}\n")
    for args, said in ((["up"], "the binary is compiled inside it, not into this folder"),
                       (["build"], "./run.sh binaries builds binaries into dist/"),
                       (["down"], "Stopping Zonewiki"),
                       (["test"], "gofmt, go vet, then go test -race and pytest at the same time"),
                       (["api"], "./run.sh test is the full check"),
                       (["e2e"], "browser and tasks-core tests"),
                       (["bench"], "tests/bench_tasks.py"),
                       (["retrieval"], "Measuring search on tests/retrieval/"),
                       (["crash"], "Recording a server under strace"),
                       (["screenshots"], "docs/screenshots/"),
                       (["config", "check"], "Building Zonewiki's image")):
        r = subprocess.run(["./run.sh", *args], cwd=repo, env=env, capture_output=True, text=True,
                           stdin=subprocess.DEVNULL)
        assert r.returncode == 0, r.stderr
        assert said in r.stderr, (args, r.stderr)
        # Never on stdout: build_image's is the image ID the commands run.
        assert "==>" not in r.stdout


@pytest.mark.parametrize("ci, threads, together", [
    ({}, 16, True),
    ({}, 8, True),
    ({}, 4, False),
    ({"CI": "true"}, 16, False),
    ({"ZONE_COPY_REPO": "1"}, 16, False),
])
def test_go_tests_and_pytest_run_at_the_same_time_only_on_a_big_machine_outside_ci(sandbox, tmp_path, ci, threads, together):
    repo, env, log = sandbox
    (tmp_path / "bin" / "nproc").write_text(f"#!/bin/sh\necho {threads}\n")
    r = subprocess.run(["./run.sh", "test"], cwd=repo, env={**env, **ci}, capture_output=True, text=True,
                       stdin=subprocess.DEVNULL)
    assert r.returncode == 0, r.stderr
    said = "then go test -race and pytest at the same time" if together else "go test -race, then pytest"
    assert said in r.stderr
    calls = " ".join(_engine_calls(log, "run") + _engine_calls(log, "create"))
    assert ("ZONE_TESTS_TOGETHER=1" in calls) == together, calls


def test_every_build_names_its_containerfile(sandbox):
    # docker, unlike podman, looks only for a Dockerfile when -f is missing.
    repo, env, log = sandbox
    for check, file in (("test", "Containerfile.tools"), ("api", "Containerfile.tools"), ("e2e", "Containerfile.tools"),
                        ("crash", "Containerfile.tools"), ("screenshots", "Containerfile.tools")):
        log.unlink(missing_ok=True)
        r = subprocess.run(["./run.sh", check], cwd=repo, env=env,
                           capture_output=True, text=True)
        assert r.returncode == 0, r.stderr
        (build,) = _engine_calls(log, "build")
        assert f" -f {file} " in build


def test_tests_run_in_parallel(sandbox):
    # pytest-xdist: a worker per CPU for the unit tests, one per two CPUs
    # for the browser tests (each worker runs a Chromium); in both an idle
    # worker takes over tests queued for another.
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "test"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    run = log.read_text()   # the script spans lines
    assert "-n auto --dist worksteal" in run
    log.unlink()
    r = subprocess.run(["./run.sh", "e2e"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    run = log.read_text()
    assert "$(nproc) / 2" in run and '-n "$n" --dist worksteal' in run


def test_test_checks_the_server_then_runs_pytest_against_it(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "test", "tests/test_routes.py", "-k", "Auth"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = [l for l in log.read_text().split("\nrun ") if "go test" in l]
    assert "gofmt -l ." in run and "go vet ./..." in run and "$nodac ../scripts/racetests.sh \"$prof\" $skip" in run and "--ignore=tests/e2e" in run
    # Each package's own coverage, from the race run (scripts/owncoverage.sh).
    assert '../scripts/racetests.sh "$prof" $skip && ../scripts/owncoverage.sh "$prof" &&' in run
    # Every Go test run (race, no-simd, faultpoints', sqlitestore's three) without
    # root's DAC capabilities, so the unreadable-file tests run rather than
    # skip; pytest keeps them.
    assert 'nodac="setpriv --bounding-set=-dac_override,-dac_read_search"' in run
    assert run.count("setpriv") == 1
    assert run.count('gotest="$nodac go test $skip"') == 1 and run.count("$gotest ") == 5
    runs = re.findall(r"(\S+) go test [-.]", run)  # the word before each run not through $gotest: a heading's "==>"
    assert set(runs) == {"\"==>"}, runs
    assert run.rstrip().endswith("tests/test_routes.py -k Auth")


def test_test_vets_and_runs_the_sqlite_tests(sandbox):
    """test's lists for the SQLite store's build: what it vets and where it
    runs the SQLite tests; a package gone from one is a package not tested."""
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "test"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = [l for l in log.read_text().split("\nrun ") if "go test" in l]
    assert ("go vet -tags sqlitestore . ./internal/sqlitestore ./internal/store ./internal/store/storetest "
            "./internal/access ./internal/spaces ./internal/shared ./internal/pages ./internal/tasks "
            "./internal/content ./internal/mcp ./internal/taskfiles ./internal/search ./internal/news "
            "./internal/wiki ./internal/wiki/wikitest ./internal/web && ") in run
    assert ("$gotest -tags sqlitestore -run SQLite . ./internal/store ./internal/store/storetest "
            "./internal/access ./internal/spaces ./internal/shared ./internal/pages ./internal/tasks "
            "./internal/content ./internal/mcp ./internal/wiki ./internal/web && ") in run


# quick's, over _noguards_stubs' two guards, one of go/guards and one of a
# package below; never from the cache (-count=1), which knows no change of a file
# outside go/ (AGENTS.md, docs/).
GUARDS_RUN = "go test -count=1 -run ^(TestHeld|TestHeldBelow)$ ./guards ./internal/below"
GUARDS_LEFT_OUT = "In CI the guards are left out"


def _test_stubs(sandbox, tmp_path, go_files):
    """test's commands run for real on stub tools, over a go/ of go_files."""
    repo, env, _ = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    shutil.copy(REPO / "scripts" / "racetests.sh", repo / "scripts")
    shutil.rmtree(repo / "go" / "guards")
    shutil.rmtree(repo / "go" / "internal")
    for name in ("owncoverage.sh", "released-modules.sh"):
        (repo / "scripts" / name).write_text("#!/bin/sh\nexit 0\n")
        (repo / "scripts" / name).chmod(0o755)
    for name, text in go_files.items():
        (repo / "go" / name).parent.mkdir(parents=True, exist_ok=True)
        (repo / "go" / name).write_text(text)
    return repo, env, stub_log


@pytest.mark.parametrize("ci", [True, False])
def test_test_leaves_the_guards_out_in_ci_alone(sandbox, tmp_path, ci):
    repo, env, stub_log = _test_stubs(sandbox, tmp_path, {
        "guards/a_guard_test.go": "package guards\n\nfunc TestB(t *testing.T) {\n}\n",
        "internal/x/x_guard_test.go": "package x\n\nfunc TestA(t *testing.T) {\n}\n",
        "internal/x/x_faultpoints_test.go": "//go:build faultpoints\n\npackage x\n\nfunc TestCut(t *testing.T) {\n}\n",
        "main_test.go": "package main\n\nfunc TestBoth(t *testing.T) {\n}\n"})
    r = subprocess.run(["./run.sh", "test"], cwd=repo, env={**env, **({"CI": "true"} if ci else {})},
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    assert (GUARDS_LEFT_OUT in r.stderr) == ci, r.stderr
    calls = stub_log.read_text().splitlines()
    tests = [c for c in calls if c.startswith("go test ")]
    assert len(tests) == 7, tests
    # Every package under the race detector but mdimport, which has its own run.
    race, plain = [c.split(" -cover ")[0].split()[-1] + c.split(" -timeout 180m")[1] for c in tests if " -cover " in c]
    assert race == "-race . ./internal/x" and plain.endswith(" ./internal/mdimport") and "-race" not in plain
    assert len([c for c in tests if c.endswith(" -tags faultpoints -run=^(TestCut)$ ./internal/x")]) == 1, tests
    # Every Go run, those with tags too, by the guards' whole names.
    assert [c for c in tests if c.startswith("go test -skip=^(TestA|TestB)$ -")
            or c == "go test -skip=^(TestA|TestB)$ ./internal/encoder"] == (tests if ci else [])
    assert ci or not any("-skip" in c for c in tests), tests
    (pytest_run,) = [c for c in calls if c.startswith("pytest ")]
    assert ("-m not guard" in pytest_run) == ci, pytest_run


@pytest.mark.parametrize("fails", [" -race ", " ./internal/mdimport "])
def test_test_fails_where_the_race_run_or_mdimports_does(sandbox, tmp_path, fails):
    repo, env, stub_log = _test_stubs(sandbox, tmp_path, {})
    r = subprocess.run(["./run.sh", "test"], cwd=repo, env={**env, "GO_FAILS": fails}, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and stub_log.read_text().count(" -cover ") == 2, r.stderr


def test_test_in_ci_stops_where_it_finds_no_guard(sandbox, tmp_path):
    # Never on with an empty pattern: nothing is tested, and the run is red.
    repo, env, stub_log = _test_stubs(sandbox, tmp_path, {"main_test.go": "package main\n\nfunc TestBoth(t *testing.T) {\n}\n"})
    r = subprocess.run(["./run.sh", "test"], cwd=repo, env={**env, "CI": "true"}, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "no test in a *_guard_test.go file" in r.stderr, r.stderr
    assert not [c for c in stub_log.read_text().splitlines() if c.startswith(("go test", "pytest"))]


def _guardnames(*args):
    return subprocess.run([str(REPO / "scripts" / "guardnames.sh"), *map(str, args)], capture_output=True, text=True)


def test_the_guards_names_are_told_from_every_other_test():
    # On the source itself, here rather than first in CI: a guard's name is
    # no other test's.
    r = _guardnames()
    assert r.returncode == 0, r.stderr
    names = re.fullmatch(r"\^\((Test\w+(?:\|Test\w+)*)\)\$\n", r.stdout).group(1).split("|")
    assert "TestNoFunctionGetsMoreComplex" in names and "TestAskersAreMadeInFewPlaces" in names
    # go/guards holds guards alone, each file named so: quick would leave a
    # test in another out.
    held = [f.name for f in (REPO / "go" / "guards").iterdir()]
    assert len(held) > 30 and all(n.endswith("_guard_test.go") for n in held), held
    # A test of package main that reads the source is a guard, and in a file
    # named so, too. Told by a package of go/, a guards' reader, or the ".go"
    # a walk of its own looks for.
    for f in (REPO / "go").glob("*_test.go"):
        assert f.name.endswith("_guard_test.go") or not re.search(r'"go/|\.go"|packagePaths\(|read\w*(Source|GoFile)\(', f.read_text()), f.name
    # So is one below that reads another package's source, its templates or
    # public/. Told by a path written out to a .go file, web/templates or
    # public/, by a package's folder ("../wiki", "..", "wiki") or by the
    # binary's copy of public/; a path made another way isn't seen. Not
    # shared's files_test.go: it holds the binary to public/, what a release
    # is built from.
    internal = REPO / "go" / "internal"
    packages = "|".join(sorted(d.name for d in internal.iterdir() if d.is_dir()))
    reads = re.compile(r'"(\.\./)+[\w/]*[\w*]+\.go"|"(\.\./)+(web/templates|public)\b|fs\.\w+\(BuiltInPublic'
                       rf'|"\.\.(/|", ")({packages})"')
    assert all(reads.search(s) for s in ('ReadDir("../wiki")', 'Join("..", "wiki", "wiki.go")', 'Glob("../wiki/*.go")'))
    below = [str(f.relative_to(internal)) for f in internal.rglob("*_test.go") if reads.search(f.read_text())]
    assert "commitwords/commitwords_guard_test.go" in below
    assert [f for f in below if not f.endswith("_guard_test.go")] == ["shared/files_test.go"], below
    store = "".join(p.read_text() for p in (REPO / "go" / "internal" / "store").glob("formatguard*_test.go"))
    product = re.findall(r"^func (Test\w+)\(", store, re.M)
    assert product and not set(product) & set(names)


def test_a_guards_name_on_another_test_is_refused(tmp_path):
    (tmp_path / "a_guard_test.go").write_text("func TestA(t *testing.T) {\n")
    (tmp_path / "a_test.go").write_text("func TestAB(t *testing.T) {\n")
    assert _guardnames(tmp_path).stdout == "^(TestA)$\n"
    (tmp_path / "x").mkdir()
    (tmp_path / "x" / "x_test.go").write_text("func TestA(t *testing.T) {\n")
    r = _guardnames(tmp_path)
    assert r.returncode == 1 and r.stdout == "" and "x/x_test.go" in r.stderr, r


def test_the_guards_packages_are_found_from_their_files(tmp_path):
    (tmp_path / "a_guard_test.go").write_text("func TestA(t *testing.T) {\n")
    (tmp_path / "x").mkdir()
    (tmp_path / "x" / "x_test.go").write_text("func TestX(t *testing.T) {\n")
    assert _guardnames("--packages", tmp_path).stdout == ".\n"
    for name in ("a", "b"):
        (tmp_path / "x" / f"{name}_guard_test.go").write_text(f"func TestX{name}(t *testing.T) {{\n")
    assert _guardnames("--packages", tmp_path).stdout == ".\n./x\n"


@pytest.mark.parametrize("asked", [(), ("--packages",)])
@pytest.mark.parametrize("fails", ["find", "sed", "grep"])
def test_guards_that_cant_all_be_read_are_no_answer(tmp_path, asked, fails):
    # What was found beside a folder or file that can't be read isn't all:
    # the tool prints it and fails (the image's root reads any file).
    go, stubs = tmp_path / "go", tmp_path / "stubs"
    for name in ("a_guard_test.go", "x/b_guard_test.go", "x/x_test.go"):
        (go / name).parent.mkdir(parents=True, exist_ok=True)
        (go / name).write_text(f"func Test{name[0]}{len(name)}(t *testing.T) {{\n")
    assert _guardnames(*asked, go).returncode == 0
    stubs.mkdir()
    (stubs / fails).write_text(f'#!/bin/sh\n{shutil.which(fails)} "$@"\nexit 2\n')
    (stubs / fails).chmod(0o755)
    r = subprocess.run([str(REPO / "scripts" / "guardnames.sh"), *asked, str(go)], capture_output=True, text=True,
                       env={**os.environ, "PATH": f"{stubs}:{os.environ['PATH']}"})
    assert r.returncode != 0 and r.stdout == "", r


def _faultpointtests(*args):
    return subprocess.run([str(REPO / "scripts" / "faultpointtests.sh"), *map(str, args)], capture_output=True, text=True)


def test_every_fault_point_test_is_run(tmp_path):
    # On the source itself: each package with a file of them is named, as a
    # list kept by hand once left three out.
    r = _faultpointtests()
    assert r.returncode == 0, r.stderr
    names, packages = re.fullmatch(r"-run=\^\((Test\w+(?:\|Test\w+)*)\)\$ (.+)\n", r.stdout).groups()
    files = list((REPO / "go").rglob("*faultpoints_test.go"))
    assert files and set(packages.split()) >= {"./" + str(f.parent.relative_to(REPO / "go")) if f.parent != REPO / "go" else "." for f in files}
    assert set(names.split("|")) >= {n for f in files for n in re.findall(r"^func (Test\w+)\(", f.read_text(), re.M)}
    # By the tag, not the file's name; a file built without it is none.
    (tmp_path / "x").mkdir()
    (tmp_path / "x" / "x_test.go").write_text("//go:build unix && faultpoints\n\nfunc TestX(t *testing.T) {\n")
    (tmp_path / "a_test.go").write_text("func TestA(t *testing.T) {\n")
    assert _faultpointtests(tmp_path).stdout == "-run=^(TestX)$ ./x\n"
    (tmp_path / "x" / "x_test.go").unlink()
    r = _faultpointtests(tmp_path)
    assert r.returncode == 1 and r.stdout == "" and "no test file" in r.stderr, r


@pytest.mark.skipif(not shutil.which("go"), reason="no go")
@pytest.mark.parametrize("changed, packages", [
    ("./internal/store", "./internal/content ./internal/store ./internal/wiki"),
    ("./internal/atomicfile", "./internal/atomicfile ./internal/content ./internal/gitstore ./internal/store"
                              " ./internal/taskfiles ./internal/wiki"),
    (". ./internal/news", "./internal/wiki"),
    # Doesn't import atomicfile itself, though the store's and the wiki's
    # tests among others reach it: a limit (What a narrow run misses,
    # docs/spec/testing.md).
    ("./internal/mdtext", ""), ("./internal/router", ""),
    # Reached by the root's tests alone.
    ("./internal/mcp", ""), ("./internal/web", "")])
def test_the_fault_point_tests_that_cover_a_package(changed, packages):
    # On the source itself: told by who imports whom, no list.
    r = _faultpointtests("--of", changed, "--covering", changed)
    assert r.returncode == 0, r.stderr
    assert r.stdout.partition(")$ ")[2].strip() == packages, r.stdout


@pytest.mark.skipif(not shutil.which("go"), reason="no go")
def test_the_fault_point_tests_are_found_where_git_answers_nothing(tmp_path):
    # Regression: go asked git for the version to stamp on the root's binary,
    # and failed in a checkout whose repository isn't all in the container.
    (tmp_path / ".git").mkdir()
    (tmp_path / ".git" / "HEAD").write_text("no repository\n")
    (tmp_path / "go.mod").write_text("module zonewiki\n")
    (tmp_path / "main.go").write_text("package main\n\nfunc main() {}\n")
    (tmp_path / "x_test.go").write_text("//go:build faultpoints\n\npackage main\n\nfunc TestRoot(t *testing.T) {\n}\n")
    for name, text in {"atomicfile/a.go": "package atomicfile\n",
                       "kept/kept.go": 'package kept\n\nimport _ "zonewiki/internal/atomicfile"\n',
                       "cut/x_test.go": '//go:build faultpoints\n\npackage cut\n\nimport (\n\t"testing"\n\t_ "zonewiki/internal/kept"\n)\n\n'
                                        "func TestCut(t *testing.T) {\n}\n"}.items():
        (tmp_path / "internal" / name).parent.mkdir(parents=True)
        (tmp_path / "internal" / name).write_text(text)
    r = _faultpointtests("--of", "./internal/kept", "--covering", "./internal/kept", tmp_path)
    assert (r.returncode, r.stdout) == (0, "-run=^(TestCut)$ ./internal/cut\n"), r


def test_the_fault_point_tests_of_the_packages_named(tmp_path):
    for name, tests in (("a", "TestOne TestTwo"), ("a/b", "TestTwoMore"), ("c", "TestThree")):
        (tmp_path / name).mkdir()
        (tmp_path / name / "x_test.go").write_text(
            "//go:build faultpoints\n\n" + "".join(f"func {t}(t *testing.T) {{\n}}\n" for t in tests.split()))
    for args, said in [
            (["--of", "./a"], "-run=^(TestOne|TestTwo)$ ./a\n"), (["--of", "./a/..."], "-run=^(TestOne|TestTwo|TestTwoMore)$ ./a ./a/b\n"),
            (["--of", "./..."], "-run=^(TestOne|TestThree|TestTwo|TestTwoMore)$ ./a ./a/b ./c\n"), (["--of", ". ./d"], ""),
            (["--of", "./...", "--run", "Two"], "-run=^(TestTwo|TestTwoMore)$ ./a ./a/b\n"),
            (["--of", "./...", "--run", "(?i)three$"], "-run=^(TestThree)$ ./c\n"), (["--of", "./c", "--run", "Two"], ""),
            # A subtest's pattern is go test's to match: every test of the package.
            (["--of", "./a", "--run", "Two/x"], "-run=^(TestOne|TestTwo)$ ./a\n")]:
        r = _faultpointtests(*args, tmp_path)
        assert (r.returncode, r.stdout) == (0, said), (args, r)
    # A pattern grep can't read is an error, never "no test of that name".
    r = _faultpointtests("--of", "./a", "--run", "Two(", tmp_path)
    assert r.returncode == 1 and r.stdout == "" and "can't read the pattern" in r.stderr, r


def test_owncoverage_raises_the_baseline_from_a_race_run_with_its_args(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "owncoverage", "--lower"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = [l for l in log.read_text().split("\nrun ") if "owncoverage.sh" in l]
    assert 'setpriv --bounding-set=-dac_override,-dac_read_search ../scripts/racetests.sh "$prof" >&2 &&' in run
    assert '../scripts/owncoverage.sh --write "$@" "$prof"' in run and run.rstrip().endswith("-- --lower")


def test_api_runs_pytest_as_test_does_without_the_go_checks(sandbox):
    # For narrowed runs while building: the Go suite is left to ./run.sh test.
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "api", "-k", "Auth"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "gofmt, go vet and go test were skipped (./run.sh test is the full check)" in r.stderr
    (run,) = [l for l in log.read_text().split("\nrun ") if "pytest" in l]
    assert "go test" not in run and "go vet" not in run and "gofmt" not in run
    assert "-n auto" in run and "--ignore=tests/e2e" in run and run.rstrip().endswith("-k Auth")


def _quick_run(log):
    (run,) = [l for l in log.read_text().split("\nrun ") if "QUICK_PKGS=" in l]
    return run


def test_quick_takes_gos_flags_with_an_equals_sign_too(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "go/internal/wiki", "-run=Move", "-shuffle=on", "-count=5"],
                       cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert "-e QUICK_RUN=Move " in run and "-e QUICK_SHUFFLE=on " in run and "-e QUICK_COUNT=5 " in run
    r = subprocess.run(["./run.sh", "quick", "go/internal/wiki", "-count=0"], cwd=repo, env=env,
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "-count takes a number above 0" in r.stderr


def test_quick_passes_on_which_probe_to_ask(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "tests/test_roles.py"], cwd=repo, env={**env, "ZONE_PROBE": "POST /new 4"},
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    assert "-e ZONE_PROBE=POST /new 4 " in _quick_run(log)


def test_quick_checks_what_it_is_named_without_waiting_for_the_lock(sandbox):
    # While building: no -race, Go's cache kept, and not queued behind a
    # full run that holds the machine's test lock.
    repo, env, log = sandbox
    with _held_test_lock(repo, "./run.sh test in /elsewhere"):
        r = subprocess.run(["./run.sh", "quick", "go/internal/wiki/", "go", "tests/test_routes.py", "-run", "Move",
                            "-k", "Auth"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    assert "Another test run" not in r.stderr and "./run.sh test is the full check" in r.stderr
    run = _quick_run(log)
    assert "-v zt-gocache:/root/.cache/go-build " in run
    assert "-e QUICK_PKGS=. ./internal/wiki -e QUICK_TAGGED= -e QUICK_RUN=Move " in run and "-e QUICK_PYTEST=1 " in run
    assert "-e QUICK_TAGSQLITE=. ./internal/wiki -e QUICK_TAGEVERY= " in run
    assert "go test -race" not in run and "go vet $QUICK_PKGS" in run
    assert run.rstrip().endswith("-- tests/test_routes.py -k Auth")


def test_quick_without_names_checks_what_differs_from_main(sandbox):
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "main")
    files = {"go/main.go": "", "go/internal/wiki/wiki.go": "", "go/internal/web/web.go": "",
             "go/internal/fold/fold.go": "", "go/internal/left/a.go": "package left\n",
             "go/internal/left/b.go": "package left\n", "tests/test_old.py": ""}
    for name, text in files.items():
        (repo / name).parent.mkdir(parents=True, exist_ok=True)
        (repo / name).write_text(text)
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "main")
    _git(repo, "switch", "-q", "-c", "piece")
    # Committed on the branch, changed and not, new and not yet added.
    (repo / "go/internal/wiki/wiki.go").write_text("package wiki\n")
    (repo / "go/internal/web/templates").mkdir()
    (repo / "go/internal/web/templates/page.html").write_text("x")
    # Moved out: the package it left is checked too (git sees a rename).
    _git(repo, "mv", "go/internal/left/b.go", "go/internal/fold/b.go")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "piece")
    (repo / "go/internal/fold/testdata").mkdir()
    (repo / "go/internal/fold/testdata/case.go").write_text("x")
    (repo / "tests/test_old.py").write_text("x")
    (repo / "tests/test_new.py").write_text("x")
    (repo / "tests/e2e").mkdir()
    (repo / "tests/e2e/test_browser.py").write_text("x")
    (repo / "public").mkdir()
    (repo / "public/app.js").write_text("x")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert "-e QUICK_PKGS=./internal/fold ./internal/left ./internal/web ./internal/wiki -e QUICK_TAGGED= -e QUICK_RUN= " in run and "-e QUICK_PYTEST=1 " in run
    # Every package's guards by name, not the root whole: no file of it changed.
    assert "-e QUICK_GUARDS=1 " in run
    assert run.rstrip().endswith("-- tests/test_js_guards.py tests/test_new.py tests/test_old.py")


@pytest.mark.parametrize("changed", ["docs/manual/a.md", "docs/spec/a.md", "README.md"])
def test_quick_runs_the_tests_that_read_the_docs(sandbox, changed):
    # A change of documentation alone lands after quick (Tests in AGENTS.md).
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "main")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "--allow-empty", "-m", "main")
    (repo / changed).parent.mkdir(parents=True, exist_ok=True)
    (repo / changed).write_text("changed\n")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert "-e QUICK_PKGS=./internal/web -e " in run and "-e QUICK_GUARDS=1 -e " in run
    picked = run.rstrip().split(" -- ")[-1].split()
    assert len(picked) == 5
    for test in picked:   # each is there: pytest fails on a name that is gone
        file, _, name = test.partition("::")
        text = (REPO / file).read_text(encoding="utf-8")
        assert not name or re.search(rf"^(def|class) {name}\b", text, re.M), test


@pytest.mark.parametrize("changed,packages", [
    ("go/main.go", "."), ("go/testdata/a.txt", "."), ("zonefiles.go", "."),
    ("go/internal/wiki/wiki.go", "./internal/wiki"),
    # A file of go/guards brings the guards; a guard of another package, its package.
    ("go/guards/a_guard_test.go", ""), ("go/a_guard_test.go", "."), ("go/main_test.go", "."), ("go/internal/wiki/a_guard_test.go", "./internal/wiki"),
    # Any other file brings the guards: they read more than go/, docs/ and
    # public/, and no list says what.
    ("docs/spec/a.md", "./internal/web"), ("public/a.css", ""), ("AGENTS.md", ""), ("run.sh", ""), ("Containerfile", ""),
    ("compose.yaml", ""), (".github/workflows/ci.yml", ""), ("tests/e2e/test_a.py", ""), ("a file", "")])
def test_quick_runs_the_root_package_whole_only_for_its_own_files(sandbox, changed, packages):
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "main")
    (repo / changed).parent.mkdir(parents=True, exist_ok=True)
    if changed.endswith(".go"):
        (repo / changed).write_text("package x\n")
    script = (repo / "run.sh").read_text()
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "--allow-empty", "-m", "main")
    (repo / changed).write_text(script + "# changed\n" if changed == "run.sh" else "package x // changed\n")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert f"-e QUICK_PKGS={packages} -e " in run and "-e QUICK_GUARDS=1 -e " in run


def test_quick_runs_the_guards_for_a_new_and_a_renamed_one(sandbox):
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "main")
    (repo / "go/guards").mkdir(parents=True)
    (repo / "go/guards/old_guard_test.go").write_text("package x // a guard, long enough to be told as renamed\n")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "main")
    for change in (lambda: _git(repo, "mv", "go/guards/old_guard_test.go", "go/guards/new_guard_test.go"),
                   lambda: (repo / "go/guards/more_guard_test.go").write_text("package x\n")):
        change()
        log.write_text("")
        r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
        assert r.returncode == 0, r.stderr
        run = _quick_run(log)
        assert "-e QUICK_PKGS= -e " in run and "-e QUICK_GUARDS=1 -e " in run
    # With a file of the root's own, the whole package, and the guards still.
    (repo / "go/main.go").write_text("package x\n")
    log.write_text("")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert "-e QUICK_PKGS=. -e " in run and "-e QUICK_GUARDS=1 -e " in run


def test_quick_fails_where_the_guards_cant_be_named(sandbox, tmp_path):
    # Never on with an empty pattern, which go test takes for every test.
    repo, env, log = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    (repo / "go" / "internal" / "below" / "b_guard_test.go").unlink()
    (repo / "go" / "guards" / "a_guard_test.go").unlink()
    r = subprocess.run(["./run.sh", "quick", "go/internal/wiki"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "==> failed:\n  go test (the guards)\n" in r.stderr, r.stderr
    assert not [c for c in stub_log.read_text().splitlines() if c.startswith("go test -count=1")]


@pytest.mark.parametrize("args", [["go/guards"], ["go/..."], ["go", "-run", "Move"], ["go/internal/below"]])
def test_quick_runs_every_packages_guards_in_one_run(sandbox, tmp_path, args):
    # Beside a package tested whole too, go/guards and ./... as any other: go
    # test may answer for it from its cache, which sees no change outside go/.
    repo, env, log = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    r = subprocess.run(["./run.sh", "quick", *args], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    calls = stub_log.read_text().splitlines()
    assert [c for c in calls if c.startswith("go test -count=1")] == [GUARDS_RUN], calls


@pytest.mark.parametrize("unformatted", ["./guards/a_guard_test.go", "./internal/below/b_guard_test.go"])
def test_quick_checks_the_format_of_every_guards_file(sandbox, tmp_path, unformatted):
    repo, env, log = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    (tmp_path / "stubs" / "gofmt").write_text(f"""#!/bin/sh
case " $* " in *.py*) echo not a Go file; exit 2 ;; *" {unformatted} "*) echo {unformatted} ;; esac
""")
    # The files are the guards' alone: not the test files pytest is to run.
    r = subprocess.run(["./run.sh", "quick", "go/internal/wiki", "tests/test_x.py"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and f"ask gofmt -w go/FILE…): {unformatted}" in r.stderr, r.stderr
    assert GUARDS_RUN not in stub_log.read_text().splitlines()


def test_quick_checks_the_sqlite_store_apart_with_its_tag(sandbox):
    # Its files all carry the tag: a plain go test of it fails to build.
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "go/internal/sqlitestore", "go/internal/wiki"], cwd=repo, env=env,
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert "-e QUICK_PKGS=./internal/wiki -e QUICK_TAGGED=./internal/sqlitestore " in run and "-e QUICK_GUARDS=1 " in run
    assert "go test -tags sqlitestore" in run and "go vet -tags sqlitestore $QUICK_TAGGED" in run


def test_quick_on_a_changed_go_mod_runs_every_sqlite_run_too(sandbox):
    # A changed go.mod checks ./..., which is each of the packages tested
    # on SQLite too: their tagged runs come with it, as ./run.sh test has them.
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "main")
    (repo / "go/go.mod").parent.mkdir(parents=True, exist_ok=True)
    (repo / "go/go.mod").write_text("module zonewiki\n")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "main")
    _git(repo, "switch", "-q", "-c", "piece")
    (repo / "go/go.mod").write_text("module zonewiki\n\ngo 1.25\n")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    assert "-e QUICK_TAGGED=./internal/news ./internal/search ./internal/sqlitestore ./internal/taskfiles ./internal/wiki/wikitest " in run
    assert "-e QUICK_TAGSQLITE=. ./internal/access ./internal/content ./internal/mcp ./internal/pages ./internal/shared ./internal/spaces ./internal/store ./internal/store/storetest ./internal/tasks ./internal/web ./internal/wiki " in run
    assert "-e QUICK_TAGEVERY=./internal/pages ./internal/shared ./internal/spaces ./internal/tasks " in run


# An engine whose run runs the command in the image's place, with its -e
# variables, on stub tools (go fails where its arguments match $GO_FAILS)
# that log each call.
RUNNING_ENGINE = """#!/bin/bash
echo "$*" >> "$FAKE_LOG"
case "$1" in
  build) while [ "$1" != --iidfile ]; do shift; done; echo fake-image > "$2"; exit 0 ;;
  image) exit 1 ;;
  run) ;;
  *) exit 0 ;;
esac
envs=()
while [ "$1" != fake-image ]; do
  if [ "$1" = -e ]; then envs+=("$2"); shift; fi
  shift
done
shift
exec env "${envs[@]}" PATH="$STUBS:$PATH" "$@"
"""

STUB_GO = """#!/bin/sh
echo "go $*" >> "$STUB_LOG"
[ "$1" != list ] || printf '%s\\n' . zonewiki/internal/mdimport ./internal/x
for a; do case $a in -coverprofile=*) echo "mode: atomic" > "${a#*=}" ;; esac; done
case " $* " in *"$GO_FAILS"*) exit 1 ;; esac
exit 0
"""


def _noguards_stubs(repo, env, tmp_path):
    """quick's commands run for real on stub tools, which log each call."""
    stubs = tmp_path / "stubs"
    stubs.mkdir()
    for name, text in {"go": STUB_GO, "gofmt": "#!/bin/sh\nexit 0\n",
                       "setpriv": '#!/bin/sh\necho "$*" >> "$STUB_LOG.setpriv"\nshift\nexec "$@"\n',
                       "python3": '#!/bin/sh\necho "pytest $*" >> "$STUB_LOG"\nexit 0\n'}.items():
        (stubs / name).write_text(text)
        (stubs / name).chmod(0o755)
    (tmp_path / "bin" / "podman").write_text(RUNNING_ENGINE)
    (repo / "go" / "guards").mkdir(parents=True)
    (repo / "scripts").mkdir(exist_ok=True)
    for name in ("gocache.sh", "guardnames.sh", "faultpointtests.sh"):
        shutil.copy(REPO / "scripts" / name, repo / "scripts")
    (repo / "go" / "guards" / "a_guard_test.go").write_text("package guards\n\nfunc TestHeld(t *testing.T) {\n}\n")
    (repo / "go" / "internal" / "below").mkdir(parents=True)
    (repo / "go" / "internal" / "below" / "b_guard_test.go").write_text("package below\n\nfunc TestHeldBelow(t *testing.T) {\n}\n")
    (repo / "go" / "internal" / "cut").mkdir(parents=True)
    (repo / "go" / "internal" / "cut" / "x_faultpoints_test.go").write_text(
        "//go:build faultpoints\n\npackage cut\n\nfunc TestCut(t *testing.T) {\n}\n\nfunc TestKilled(t *testing.T) {\n}\n")
    stub_log = tmp_path / "stub.log"
    return {**env, "STUBS": str(stubs), "STUB_LOG": str(stub_log), "GO_FAILS": "nothing fails",
            "GOCACHE": str(tmp_path / "gocache")}, stub_log


def test_quick_runs_every_planned_run_and_fails_at_the_end(sandbox, tmp_path):
    # A failing run stops none after it: the SQLite runs and the guards
    # still run, and quick ends failed, naming each failed run.
    repo, env, log = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    env["GO_FAILS"] = " test ./internal/pages ./internal/wiki "
    r = subprocess.run(["./run.sh", "quick", "go/internal/pages", "go/internal/wiki", "tests/test_x.py"], cwd=repo,
                       env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1, r.stderr
    tests = [l for l in stub_log.read_text().splitlines() if l.startswith(("go test", "pytest"))]
    assert tests == ["go test ./internal/pages ./internal/wiki",
                     "go test -tags sqlitestore -run SQLite ./internal/pages ./internal/wiki",
                     "go test -tags sqlitestore -run OnEveryStore/^sqlite$ ./internal/pages",
                     GUARDS_RUN, "pytest -m pytest -q -p no:cacheprovider -o tmp_path_retention_policy=failed -n auto --dist worksteal tests/test_x.py"], tests
    assert "==> failed:\n  go test ./internal/pages ./internal/wiki\n" in r.stderr
    assert r.stderr.count("\n  go test") == 1
    # All green: quick passes.
    stub_log.unlink()
    env["GO_FAILS"] = "nothing fails"
    r = subprocess.run(["./run.sh", "quick", "go/internal/pages"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0 and "==> failed" not in r.stderr, r.stderr


def test_quick_runs_a_pattern_on_sqlite_without_the_tests_made_for_git(sandbox, tmp_path):
    # Those may fail on the SQLite build, and the full run leaves them out of
    # it. Each package runs with its own names: the two lists together are
    # longer than one argument may be (128 KiB).
    repo, env, _ = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    long = [f"TestLong{'x' * 90}{i:03}" for i in range(800)]
    for package, own in (("pages", "TestCopy"), ("wiki", "TestDraw")):
        (repo / "go" / "internal" / package).mkdir(parents=True)
        (repo / "go" / "internal" / package / "x_test.go").write_text(f"package {package}\n" + "".join(
            f"\nfunc {n}(t *testing.T) {{\n}}\n" for n in ("TestMove", "TestMoveSQLite", "TestMoveOnEveryStore", own, *long)))
    quick = lambda **more: subprocess.run(
        ["./run.sh", "quick", "go/internal/pages", "go/internal/wiki", "-run", "Move", "-noguards"], cwd=repo,
        env={**env, **more}, capture_output=True, text=True, timeout=30)
    r = quick()
    assert r.returncode == 0, r.stderr[-2000:]
    calls = [f"go test -tags sqlitestore -run Move -skip ^({'|'.join([own, *long, 'TestMove'])})$|OnEveryStore/^git$ ./internal/{package}"
             for package, own in (("pages", "TestCopy"), ("wiki", "TestDraw"))]
    ran = lambda: [l for l in stub_log.read_text().splitlines() if l.startswith("go test") and "sqlitestore" in l]
    assert ran() == calls
    # A package that fails is named, and the next one still runs.
    stub_log.unlink()
    r = quick(GO_FAILS="git$ ./internal/pages ")
    assert r.returncode == 1 and r.stderr.endswith("==> failed:\n  go test -tags sqlitestore -run Move ./internal/pages\n"), r.stderr[-2000:]
    assert ran() == calls


@pytest.mark.parametrize("args, run", [
    ([], "^(TestCut|TestKilled)$"), (["-run", "Cut"], "^(TestCut)$"), (["-run", "Cut", "-noguards"], "^(TestCut)$"),
    (["-run", "Cut/a b"], "Cut/a b"), (["-count", "2"], "^(TestCut|TestKilled)$ -count 2"),
    (["-shuffle", "7"], "^(TestCut|TestKilled)$ -shuffle 7"), (["-run", "Move"], None)])
def test_quick_runs_the_fault_point_tests_of_a_package_it_tests(sandbox, tmp_path, args, run):
    repo, env, _ = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    for package, has in (("cut", run is not None), ("wiki", False)):
        stub_log.unlink(missing_ok=True)
        r = subprocess.run(["./run.sh", "quick", f"go/internal/{package}", *args], cwd=repo, env=env,
                           capture_output=True, text=True, timeout=30)
        assert r.returncode == 0, r.stderr
        calls = [c for c in stub_log.read_text().splitlines() if "faultpoints" in c]
        assert calls == (["go vet -tags faultpoints ./internal/cut", f"go test -tags faultpoints -run {run} ./internal/cut"]
                         if has else []), calls
        # Without root's way past a file's mode: else the tests of a file
        # that can't be read skip.
        dropped = Path(f"{stub_log}.setpriv").read_text().splitlines()
        assert not has or f"--bounding-set=-dac_override,-dac_read_search {calls[1]}" in dropped, dropped


@pytest.mark.parametrize("named, changed, covering", [
    (False, "kept.go", True), (False, "kept_test.go", False), (True, "kept.go", False)])
def test_quick_runs_the_fault_point_tests_that_cover_a_changed_package(sandbox, tmp_path, named, changed, covering):
    # Where nothing is named and more than its tests changed; a package
    # named is tested alone.
    repo, env, _ = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    stub = tmp_path / "stubs" / "go"
    stub.write_text("""#!/bin/sh
echo "go $*" >> "$STUB_LOG"
case "$*" in $GO_LIST_FAILS) exit 1 ;; esac
case "$*" in
  "list -m") echo zonewiki ;;
  "list "*" -test "*) echo "zonewiki/internal/cut.test fmt zonewiki/internal/kept" ;;
  "list "*) echo "zonewiki/internal/kept fmt zonewiki/internal/atomicfile" ;;
  "test "*" ./internal/cut") [ -z "$CUT_FAILS" ] || exit 1 ;;
esac
""")
    _git(repo, "branch", "-M", "main")
    (repo / "go/internal/kept").mkdir()
    for name in ("kept.go", "kept_test.go"):
        (repo / "go/internal/kept" / name).write_text("package kept\n")
    (repo / "go/internal/cut/cut.go").write_text("package cut\n")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "main")
    (repo / "go/internal/kept" / changed).write_text("package kept // changed\n")
    args = ["./run.sh", "quick", *(["go/internal/kept"] if named else [])]
    quick = lambda **more: subprocess.run(args, cwd=repo, env={**env, **more}, capture_output=True, text=True, timeout=30)
    r = quick()
    assert r.returncode == 0, r.stderr
    calls = stub_log.read_text().splitlines()
    assert "go test ./internal/kept" in calls and GUARDS_RUN in calls, calls
    assert ("go test -tags faultpoints -run ^(TestCut|TestKilled)$ ./internal/cut" in calls) == covering, calls
    if covering:
        # Red where one of them is, and where they can't be found: each go
        # list in turn (the module, who imports atomicfile, who is reached).
        unfound = "\n  scripts/faultpointtests.sh "
        for var, value, said in (("CUT_FAILS", "1", "\n  go test -tags faultpoints ./internal/cut\n"),
                                 ("GO_LIST_FAILS", "list -m", unfound), ("GO_LIST_FAILS", "list *.Imports*", unfound),
                                 ("GO_LIST_FAILS", "list * -test *", unfound)):
            r = quick(**{var: value})
            assert r.returncode == 1 and said in r.stderr, (value, r.stderr)


def test_quick_runs_a_changed_test_files_own_fault_point_tests(sandbox, tmp_path):
    repo, env, _ = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    _git(repo, "branch", "-M", "main")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "main")
    with (repo / "go/internal/cut/x_faultpoints_test.go").open("a") as f:
        f.write("// changed\n")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    calls = stub_log.read_text().splitlines()
    assert "go test -tags faultpoints -run ^(TestCut|TestKilled)$ ./internal/cut" in calls, calls


@pytest.mark.parametrize("spelled, package", [
    ("go/internal//store", "./internal/store"), ("go/internal/./store", "./internal/store"),
    ("go//./internal/store//./", "./internal/store"), ("go/internal//store/./store.go", "./internal/store"),
    ("go/internal/store/...", "./internal/store/..."), ("go/./.", "."), ("go/main.go", "."), ("go//...", "./...")])
def test_quick_takes_a_package_however_it_is_spelled(sandbox, spelled, package):
    # The lists of the SQLite runs and scripts/faultpointtests.sh compare
    # it as text: go/internal//store lost both runs, and quick was green.
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", spelled], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    run = _quick_run(log)
    packages = run.partition("QUICK_PKGS=")[2].partition(" -e ")[0].split()
    assert package in packages and (package == "./..." or len(packages) == 1), run
    sqlite = run.partition("QUICK_TAGSQLITE=")[2].partition(" -e ")[0].split()
    assert package.endswith("...") or sqlite == [package], run


@pytest.mark.parametrize("package", ["./internal/wiki", "."])
def test_quick_noguards_leaves_the_guards_out_and_says_so(sandbox, tmp_path, package):
    repo, env, log = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    args = ["./run.sh", "quick", "go/" + package[2:], "-run", "Move"]
    for extra, guards in ((["-noguards"], False), ([], True)):
        stub_log.unlink(missing_ok=True)
        r = subprocess.run(args + extra, cwd=repo, env=env, capture_output=True, text=True, timeout=30)
        assert r.returncode == 0, r.stderr
        calls = stub_log.read_text().splitlines()
        assert f"go vet {package}" in calls and f"go test -run Move {package}" in calls
        assert f"go test -tags sqlitestore -run Move -skip ^()$|OnEveryStore/^git$ {package}" in calls
        assert (GUARDS_RUN in calls) == guards, calls
        # The limit on complexity, quick to check, is heard of while building.
        assert ("go test -run ^TestNoFunctionGetsMoreComplex$ ./guards" in calls) == (not guards), calls
        first = next(l for l in r.stderr.splitlines() if l.startswith("==> A quick check"))
        assert ("without the guards" in first) == (not guards), first
        last = r.stderr.splitlines()[-1]
        assert ("still have to run before a commit" in last) == (not guards), last
    # A red run ends on what failed, with no word of a commit.
    r = subprocess.run(args + ["-noguards"], cwd=repo, env={**env, "GO_FAILS": " test -run "}, capture_output=True,
                       text=True, timeout=30)
    assert r.returncode == 1 and "before a commit" not in r.stderr, r.stderr
    # The limit on complexity red alone fails quick too, by its name.
    r = subprocess.run(args + ["-noguards"], cwd=repo, env={**env, "GO_FAILS": "TestNoFunctionGetsMoreComplex"},
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 1, r.stderr
    assert r.stderr.endswith("==> failed:\n  go test ./guards (the limit on complexity)\n"), r.stderr


@pytest.mark.parametrize("changed,packages", [
    (["go/guards/a_guard_test.go"], "./guards"),
    (["go/guards/a_guard_test.go", "go/internal/wiki/wiki.go"], "./guards ./internal/wiki")])
def test_quick_noguards_runs_a_changed_guard_by_run(sandbox, tmp_path, changed, packages):
    # The guard being tried: never "Nothing to check", nor left out unsaid.
    repo, env, log = sandbox
    env, stub_log = _noguards_stubs(repo, env, tmp_path)
    _git(repo, "branch", "-M", "main")
    (repo / "go/internal/wiki").mkdir()
    (repo / "go/internal/wiki/wiki.go").write_text("package wiki\n")
    _git(repo, "add", ".")
    _git(repo, "commit", "-q", "--no-verify", "-m", "main")
    for f in changed:
        (repo / f).write_text((repo / f).read_text() + "// changed\n")
    r = subprocess.run(["./run.sh", "quick", "-run", "TestHeld", "-noguards"], cwd=repo, env=env, capture_output=True,
                       text=True, timeout=30)
    assert r.returncode == 0 and "Nothing to check" not in r.stderr, r.stderr
    calls = stub_log.read_text().splitlines()
    assert f"go test -run TestHeld {packages}" in calls and GUARDS_RUN not in calls, calls


def test_quick_noguards_is_refused_without_run(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "go/internal/wiki", "-noguards"], cwd=repo, env=env,
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "-noguards needs -run" in r.stderr
    assert not log.exists()


@pytest.mark.parametrize("named", ["go/guards", "go/guards/", "go/guards/.", "go//guards", "go/./guards/./", "go/guards/a_guard_test.go",
                                   "go/guards/...", "go/..."])
def test_quick_noguards_is_refused_with_the_guards_package(sandbox, named):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "go/internal/wiki", named, "-run", "Move", "-noguards"], cwd=repo,
                       env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "they hold the guards" in r.stderr, r.stderr
    assert not log.exists()


@pytest.mark.parametrize("path", ["go/internal/..", "go/..", "go/internal/../internal/wiki", "go/internal/../main.go"])
def test_quick_refuses_a_go_path_with_a_way_up(sandbox, path):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", path, "-run", "Move", "-noguards"], cwd=repo, env=env,
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "has a .. in it" in r.stderr, r.stderr
    assert not log.exists()


def test_quick_noguards_is_refused_with_test_files_alone(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "tests/test_x.py", "-run", "Move", "-noguards"], cwd=repo, env=env,
                       capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "-noguards needs a Go package" in r.stderr, r.stderr
    assert not log.exists()


def test_quick_with_nothing_changed_runs_nothing(sandbox):
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "main")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    assert "Nothing to check" in r.stderr
    assert not log.exists()


def test_quick_without_main_says_so_rather_than_nothing_changed(sandbox):
    repo, env, log = sandbox
    _git(repo, "branch", "-M", "elsewhere")
    r = subprocess.run(["./run.sh", "quick"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == 1 and "no merge base with main" in r.stderr
    assert "Nothing to check" not in r.stderr and not log.exists()


def test_quick_refuses_what_it_doesnt_know(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "quick", "internal/wiki"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "is neither go/PKG" in r.stderr
    assert not log.exists()


@contextlib.contextmanager
def _held_test_lock(repo, who):
    """The test lock of repo's clone, held as another run holds it (flock)."""
    with open(repo / ".git" / "zone-tests.lock", "a+") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        f.truncate(0)
        f.write(who + "\n")
        f.flush()
        yield


def _until(true, err, *runs):
    """Wait until true() holds, while the runs go on."""
    deadline = time.monotonic() + 20
    while not true():
        assert time.monotonic() < deadline and all(p.poll() is None for p in runs), err.read_text()
        time.sleep(0.02)


def _lock_waiter(repo, cwd, env, name):
    """A run (api -k NAME) that waits for the held test lock, in a session of
    its own and saying so each half second, not each minute; and its stderr."""
    script = (REPO / "run.sh").read_text()
    assert script.count("read -r -t 60 ") == 1
    (cwd / "run.sh").write_text(script.replace("read -r -t 60 ", "read -r -t 0.5 "))
    err = repo.parent / f"{name}.txt"
    with open(err, "w") as out:
        # Ctrl+C works in it also where this test's own run ignores it.
        p = subprocess.Popen(["./run.sh", "api", "-k", name], cwd=cwd, env=env, stdout=subprocess.DEVNULL,
                             stderr=out, start_new_session=True,
                             preexec_fn=lambda: signal.signal(signal.SIGINT, signal.SIG_DFL))
    _until(lambda: "waiting for it to end" in err.read_text(), err, p)
    return p, err


def _session(sid):
    """The live processes of a session: {pid: the files it has open}."""
    found = {}
    for proc in Path("/proc").glob("[0-9]*"):
        with contextlib.suppress(OSError):
            state, _, _, session = (proc / "stat").read_text().rsplit(")", 1)[1].split()[:4]
            if int(session) == sid and state != "Z":
                found[int(proc.name)] = {os.readlink(fd) for fd in (proc / "fd").iterdir()}
    return found


def test_a_test_run_in_a_worktree_waits_for_the_clones_other_run(worktree):
    # Two sessions that don't see each other's containers: the second run
    # waits, says whose run it waits for, and starts once that one ends.
    repo, tree, env, log = worktree
    lock = repo / ".git" / "zone-tests.lock"
    with _held_test_lock(repo, "./run.sh e2e in /elsewhere, since 2026-12-15 10:00:00"):
        first, err = _lock_waiter(repo, tree, {**env, "FAKE_RUN_SECONDS": "1.5"}, "first")

        def notes():
            return err.read_text().count("Still waiting for ")

        _until(lambda: notes() >= 2, err, first)
        assert "Still waiting for ./run.sh e2e in /elsewhere, since 2026-12-15 10:00:00…" in err.read_text()
        # A run that asks later stays behind it, however often the first has
        # said that it waits; what it says names the lock's holder of now.
        second, err2 = _lock_waiter(repo, repo, env, "second")
        lock.write_text("./run.sh bench in /elsewhere\n")
        said = notes()
        _until(lambda: notes() >= said + 2, err, first, second)
        assert "Still waiting for ./run.sh bench in /elsewhere…" in err.read_text()
        # Nothing built or run while they wait.
        assert not log.exists()
    assert first.wait(timeout=30) == 0, err.read_text()
    assert second.wait(timeout=30) == 0, err2.read_text()
    assert "Another test run has the machine (./run.sh e2e in /elsewhere, since 2026-12-15 10:00:00)" in err.read_text()
    # Not said once it has the lock itself, while its tests run.
    assert "Still waiting for ./run.sh api" not in err.read_text()
    runs = _engine_calls(log, "run")
    assert len(runs) == 2 and f"-v {tree}:/repo" in runs[0] and f"-v {repo}:/repo" in runs[1], runs
    assert lock.read_text().startswith(f"./run.sh api in {repo.resolve()}, since ")
    # Ended, the runs hold the lock no longer.
    with open(lock) as f:
        fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)


@pytest.mark.skipif(not Path("/proc/self/stat").exists(), reason="finds the processes in /proc")
@pytest.mark.parametrize("sig, to", [("SIGINT", os.killpg), ("SIGTERM", os.kill), ("SIGKILL", os.kill)])
def test_a_test_run_killed_while_it_waits_leaves_nothing_behind(worktree, sig, to):
    # Ctrl+C goes to all of the terminal's processes, a kill to the shell alone.
    repo, tree, env, log = worktree
    lock = str((repo / ".git" / "zone-tests.lock").resolve())
    with _held_test_lock(repo, "./run.sh test in /elsewhere"):
        killed, err = _lock_waiter(repo, tree, env, "killed")
        _until(lambda: "Still waiting" in err.read_text(), err, killed)
        # The shell and its flock have the lock's file open, not what prints.
        _until(lambda: sum(lock in files for files in _session(killed.pid).values()) == 2, err, killed)
        after, err2 = _lock_waiter(repo, repo, env, "after")
        to(killed.pid, getattr(signal, sig))
        assert killed.wait(timeout=30) == -getattr(signal, sig)
        _until(lambda: not _session(killed.pid), err)
    assert after.wait(timeout=30) == 0, err2.read_text()
    runs = _engine_calls(log, "run")
    assert len(runs) == 1 and f"-v {repo}:/repo" in runs[0], runs


@pytest.mark.parametrize("var", ["CI", "ZONE_NO_TEST_LOCK"])
def test_ci_and_no_test_lock_dont_wait(sandbox, var):
    repo, env, log = sandbox
    with _held_test_lock(repo, "./run.sh test in /elsewhere"):
        r = subprocess.run(["./run.sh", "api"], cwd=repo, env={**env, var: "1"},
                           capture_output=True, text=True, timeout=30)
    assert r.returncode == 0, r.stderr
    assert "Another test run" not in r.stderr
    assert len(_engine_calls(log, "run")) == 1


def _stub(bin_dir, name, script):
    path = bin_dir / name
    path.write_text("#!/bin/sh\n" + script)
    path.chmod(0o755)


@pytest.mark.parametrize("stub, said, code", [
    # git can't name the clone's folder (a clone another user owns, its
    # .git not mounted): the other commands' git still works.
    ("git", "Not queued behind other test runs: git can't name this clone's folder", 0),
    # flock fails (a filesystem without locks):
    # said once, not a loop of "Still waiting".
    ("exit 71", "Not queued behind other test runs: flock failed on", 0),
    # Its flock killed while another run has the lock: this one ends, rather
    # than run beside it.
    ("kill -9 $$", "Not run: the wait for the other test run was killed", 137),
])
def test_a_lock_that_cant_be_taken_is_said_and_only_a_killed_wait_ends_the_run(sandbox, tmp_path, stub, said, code):
    repo, env, log = sandbox
    stubs = tmp_path / "stubs"
    stubs.mkdir()
    if stub == "git":
        _stub(stubs, "git", f'[ "$1 $2" = "rev-parse --git-common-dir" ] && exit 128\nexec {shutil.which("git")} "$@"\n')
    else:
        _stub(stubs, "flock", '[ "$1" = -n ] && exit 1\n' + stub + "\n")
    env = {**env, "PATH": f"{stubs}{os.pathsep}{env['PATH']}"}
    with _held_test_lock(repo, "./run.sh test in /elsewhere"):
        r = subprocess.run(["./run.sh", "api"], cwd=repo, env=env, capture_output=True, text=True, timeout=30)
    assert r.returncode == code, r.stderr
    assert r.stderr.count(said) == 1, r.stderr
    assert "Still waiting" not in r.stderr
    assert (len(_engine_calls(log, "run")) if log.exists() else 0) == (0 if code else 1)


@pytest.mark.skipif(os.geteuid() == 0 and not shutil.which("setpriv"), reason="root reads past a file's mode")
def test_a_lock_file_another_user_made_still_queues(sandbox, tmp_path):
    # Made by another user (a sudo run, a sandbox of another uid): not
    # writable here, still locked through a descriptor for reading.
    repo, env, log = sandbox
    lock = repo / ".git" / "zone-tests.lock"
    lock.write_text("./run.sh e2e in /elsewhere\n")
    lock.chmod(0o444)
    cmd = ["./run.sh", "api"]
    if os.geteuid() == 0:
        cmd = ["setpriv", "--bounding-set=-dac_override,-dac_read_search", *cmd]
    err = tmp_path / "stderr.txt"
    with open(lock) as held:
        fcntl.flock(held, fcntl.LOCK_EX)
        with open(err, "w") as out:
            p = subprocess.Popen(cmd, cwd=repo, env=env, stdout=subprocess.DEVNULL, stderr=out)
        deadline = time.monotonic() + 20
        while "waiting for it to end" not in err.read_text():
            assert time.monotonic() < deadline and p.poll() is None, err.read_text()
            time.sleep(0.1)
        assert not log.exists()
    assert p.wait(timeout=30) == 0, err.read_text()
    assert "Another test run has the machine (./run.sh e2e in /elsewhere)" in err.read_text()
    assert "Permission denied" not in err.read_text()
    assert len(_engine_calls(log, "run")) == 1


def test_flaky_repeats_the_chosen_browser_tests_on_a_busy_machine(sandbox):
    """./run.sh flaky [N] [pytest args]: the browser tests N times each (20
    without a number), a worker per CPU and busy loops beside them."""
    repo, env, log = sandbox
    for args, repeat in ((["flaky", "50", "-k", "one_line"], "50"), (["flaky", "-k", "one_line"], "20")):
        log.unlink(missing_ok=True)
        r = subprocess.run(["./run.sh", *args], cwd=repo, env=env, capture_output=True, text=True)
        assert r.returncode == 0, r.stderr
        assert f"{repeat} times each on a busy machine" in r.stderr
        (run,) = [l for l in log.read_text().split("\nrun ") if "pytest tests/e2e" in l]
        assert f"-e ZONE_E2E_REPEAT={repeat}" in run and '-n "$cpus"' in run and "while :; do :; done" in run
        assert "tests/test_tasks_core.py" not in run and run.rstrip().endswith("-k one_line")


def test_bench_measures_then_runs_under_the_race_detector(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "bench"], cwd=repo, env={**env, "ZONE_BENCH_SLACK": "3"}, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (run,) = [l for l in log.read_text().split("\nrun ") if "bench_tasks.py" in l]
    assert "-e ZONE_BENCH_SLACK=3" in run and run.count("tests/bench_tasks.py") == 2
    assert "-v /bench -e TMPDIR=/bench " in run   # the wikis where an fsync is real
    assert "ZONE_TEST_RACE=1 python3 -m pytest" in run and "-n 0 -s tests/bench_tasks.py" in run


def test_retrieval_measures_the_sample_wiki_in_the_apps_image_with_the_model(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "retrieval", "--k", "5"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    logged = log.read_text()
    (build,) = [l for l in logged.split("\n") if l.startswith("build ") and "zonewiki-retrieval" in l]
    assert "-f Containerfile " in build and "--build-arg ZONE_SEMANTIC_SEARCH=on" in build
    (run,) = [l for l in logged.split("\nrun ") if "zonewiki eval" in l]
    assert "-e ZONE_SEMANTIC_SEARCH=on" in run
    assert run.rstrip().endswith("/app/zonewiki eval --sample /repo/tests/retrieval/wiki --floor /repo/tests/retrieval/floors.json /repo/tests/retrieval/questions.json --k 5")


@pytest.mark.parametrize("limits", [True, False])
def test_crash_records_with_limits_where_the_engine_can_set_them(sandbox, limits):
    """podman in a pod can't limit CPUs and memory (no cgroups): the command
    says so and runs without."""
    repo, env, log = sandbox
    if not limits:
        env["FAKE_NO_LIMITS"] = "1"
    r = subprocess.run(["./run.sh", "crash", "more"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    tried, run = _engine_calls(log, "run")
    assert tried == "run --rm --cpus=4 --memory=6g fake-image true"
    assert (" --cpus=4 --memory=6g " in run) == limits
    assert ("running without limits" in r.stderr) != limits
    # In memory, not in the wiki's or the host's folders; its exit code is the command's.
    assert " --tmpfs /work:rw,exec,size=3g " in run and " -e ZONE_CRASH_DIR=/work " in run
    assert run.endswith(" fake-image sh scripts/gocache.sh nice -n 10 python3 -m tests.crash more")
    env["FAKE_EXIT"] = "2"
    assert subprocess.run(["./run.sh", "crash"], cwd=repo, env=env, capture_output=True).returncode == 2


def test_crash_passes_sigterm_on_to_its_container_and_waits_for_it(sandbox, tmp_path):
    repo, env, log = sandbox
    engine = tmp_path / "bin" / "podman"
    # A run goes on until its container is sent the signal, then ends as the harness does.
    engine.write_text(FAKE_ENGINE.replace("  run|start)\n", """  kill) touch "$FAKE_LOG.told" ;;
  run)
    case "$*" in *tests.crash*) ;; *) exit 0 ;; esac
    i=0; while [ ! -e "$FAKE_LOG.told" ] && [ $i -lt 100 ]; do sleep 0.1; i=$((i + 1)); done
    [ $i -lt 100 ] || exit 0
    echo cleaned >> "$FAKE_LOG"; exit 143 ;;
  start)
"""))
    p = subprocess.Popen(["./run.sh", "crash"], cwd=repo, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    for _ in range(100):
        if log.exists() and "tests.crash" in log.read_text():
            break
        time.sleep(0.1)
    p.terminate()
    assert p.wait(20) == 143
    (killed,) = _engine_calls(log, "kill")
    (_, run) = _engine_calls(log, "run")
    assert re.fullmatch(r"kill -s TERM zonewiki-crash-\d+", killed) and f" --name {killed.split()[-1]} " in run
    assert log.read_text().endswith("cleaned\n")


def test_a_failed_build_shows_its_output_and_runs_nothing(sandbox):
    repo, env, log = sandbox
    env["FAKE_BUILD_FAILS"] = "1"
    r = subprocess.run(["./run.sh", "leaks"], cwd=repo, env=env,
                       capture_output=True, text=True)
    assert r.returncode != 0
    assert "debconf: noise a RUN step prints" in r.stderr
    assert not _engine_calls(log, "run")


def _no_local_gitleaks(env):
    return shutil.which("gitleaks", path=env["PATH"]) is None


@pytest.mark.parametrize("commit_args", [["-a"], ["notes.txt"]])
def test_hook_scans_the_temporary_index_of_commit_a_and_commit_path(sandbox, commit_args):
    """The regression: commit -a / commit <path> stage into a temporary index,
    which the scan in the container must get, or it sees nothing."""
    repo, env, log = sandbox
    if not _no_local_gitleaks(env):
        pytest.skip("a local gitleaks takes the hook's other path")
    (repo / "notes.txt").write_text("two\n")
    r = _git(repo, "commit", "-q", "-m", "change", *commit_args, env=env)
    assert r.returncode == 0, r.stderr
    (run,) = _engine_calls(log, "run")
    assert "-e GIT_INDEX_FILE=/repo/.git/" in run
    assert "--pre-commit --staged" in run


def test_hook_refuses_a_leak_and_only_warns_when_the_scan_fails(sandbox):
    repo, env, log = sandbox
    if not _no_local_gitleaks(env):
        pytest.skip("a local gitleaks takes the hook's other path")
    (repo / "notes.txt").write_text("two\n")
    _git(repo, "add", "notes.txt")
    env["FAKE_EXIT"] = "3"
    r = _git(repo, "commit", "-q", "-m", "leak", env=env)
    assert r.returncode != 0
    assert "commit refused" in r.stderr
    env["FAKE_EXIT"] = "125"
    r = _git(repo, "commit", "-q", "-m", "engine broken", env=env)
    assert r.returncode == 0, r.stderr
    assert "didn't run (exit 125)" in r.stderr


def test_eval_mounts_the_wiki_read_only_and_builds_with_the_model(sandbox, tmp_path):
    repo, env, log = sandbox
    wiki = tmp_path / "wiki"
    (wiki / "_eval").mkdir(parents=True)
    (repo / ".env").write_text(f"ZONE_DATA={wiki}\nZONE_SEMANTIC_SEARCH=on\n")
    r = subprocess.run(["./run.sh", "eval"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "No questions at" in r.stderr
    (wiki / "_eval" / "retrieval.json").write_text("[]")
    r = subprocess.run(["./run.sh", "eval", "_eval/retrieval.json", "--k", "5"],
                       cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    (build,) = _engine_calls(log, "build")
    assert "--build-arg ZONE_SEMANTIC_SEARCH=on" in build
    (run,) = _engine_calls(log, "run")
    assert f"-v {wiki}:/wiki-data:ro,z -e ZONE_DATA=/wiki-data" in run
    assert "-e ZONE_SEMANTIC_SEARCH=on " in run
    assert run.endswith("/app/zonewiki eval /wiki-data/_eval/retrieval.json --k 5")


def test_user_and_config_run_zonewiki_in_a_one_off_container(sandbox, tmp_path):
    """./run.sh user …/group …/config … run the binary through compose, with .env
    and the wiki as up has them; -T when stdin isn't a terminal."""
    repo, env, log = sandbox
    wiki = tmp_path / "wiki"
    wiki.mkdir()
    (repo / ".env").write_text(f"ZONE_DATA={wiki}\n")
    for args in (["user", "add", "alice", "--mcp-token"], ["group", "list"], ["config", "check"]):
        r = subprocess.run(["./run.sh", *args], cwd=repo, env=env, capture_output=True, text=True,
                           stdin=subprocess.DEVNULL)
        assert r.returncode == 0, r.stderr
        call = [l for l in _engine_calls(log, "compose") if " run " in l][-1]
        assert call.endswith("run --rm --no-deps -T zonewiki /app/zonewiki " + " ".join(args))
        assert [l for l in _engine_calls(log, "compose") if " build -q zonewiki" in l]
    (repo / ".env").write_text(f"ZONE_DATA={wiki}-missing\n")
    r = subprocess.run(["./run.sh", "user", "list"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "No wiki at" in r.stderr
    # A folder that can't be looked at isn't said to be missing.
    (tmp_path / "loop").symlink_to("loop")
    (repo / ".env").write_text(f"ZONE_DATA={tmp_path}/loop\n")
    r = subprocess.run(["./run.sh", "user", "list"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "can't be looked at" in r.stderr and "symbolic links" in r.stderr, r.stderr
    assert "Create the folder" not in r.stderr


def test_export_and_import_pass_the_archive_through_stdout_and_stdin(sandbox, tmp_path):
    """./run.sh export > FILE and ./run.sh import < FILE: the container sees
    the wiki's folder alone, so the archive goes through the pipes, never
    through a terminal, and an import's options come before the -."""
    repo, env, log = sandbox
    wiki = tmp_path / "wiki"
    wiki.mkdir()
    (repo / ".env").write_text(f"ZONE_DATA={wiki}\n")
    for args, sent in ((["export"], "export --output -"),
                       (["import"], "import -"),
                       (["import", "--users-only", "--max-size", "1GB"], "import --users-only --max-size 1GB -")):
        r = subprocess.run(["./run.sh", *args], cwd=repo, env=env, capture_output=True, text=True,
                           stdin=subprocess.DEVNULL)
        assert r.returncode == 0, r.stderr
        call = [l for l in _engine_calls(log, "compose") if " run " in l][-1]
        assert call.endswith("run --rm --no-deps -T zonewiki /app/zonewiki " + sent)
        assert r.stdout == ""   # nothing of run.sh's own in the archive
    # The export's own exit codes (3 and 4: written, but without something) come through.
    for code in (3, 4):
        r = subprocess.run(["./run.sh", "export"], cwd=repo, env={**env, "FAKE_EXIT": str(code)}, capture_output=True,
                           text=True, stdin=subprocess.DEVNULL)
        assert r.returncode == code, r.stderr


def test_the_default_wiki_is_zonewiki_in_the_home_folder(sandbox, tmp_path):
    repo, env, log = sandbox
    env["HOME"] = str(tmp_path / "home")
    (tmp_path / "home" / "zonewiki").mkdir(parents=True)
    (repo / ".env").write_text("TZ=UTC\n")
    r = subprocess.run(["./run.sh", "up"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0 and f"Zonewiki data: {tmp_path / 'home' / 'zonewiki'}" in r.stdout, r.stderr


def test_pre_push_runs_the_clones_own_hook(worktree):
    """core.hooksPath has git look only in .githooks/: the pre-push hook
    there runs .git/hooks/pre-push, from a worktree too, with its arguments
    and input, and its refusal refuses the push."""
    repo, tree, env, log = worktree
    shutil.copy(REPO / ".githooks" / "pre-push", tree / ".githooks" / "pre-push")
    remote = repo.parent / "remote.git"
    assert _git(repo, "init", "-q", "--bare", str(remote)).returncode == 0
    _git(tree, "remote", "add", "out", str(remote))
    # Without a hook of its own the push goes through.
    assert _git(tree, "push", "-q", "out", "feature", env=env).returncode == 0
    seen = repo.parent / "seen.txt"
    own = repo / ".git" / "hooks" / "pre-push"
    own.write_text(f'#!/bin/sh\n{{ echo "$1 $2"; cat; }} > "{seen}"\nexit "${{REFUSE:-0}}"\n')
    own.chmod(0o755)
    (tree / "notes.txt").write_text("pushed\n")
    _git(tree, "commit", "-q", "--no-verify", "-am", "more")
    head = _git(tree, "rev-parse", "HEAD").stdout.strip()
    r = _git(tree, "push", "-q", "out", "feature", env={**env, "REFUSE": "1"})
    assert r.returncode != 0
    assert _git(remote, "rev-parse", "feature").stdout.strip() != head
    first, refs = seen.read_text().split("\n", 1)
    assert first == f"out {remote}" and f"refs/heads/feature {head} refs/heads/feature" in refs
    assert _git(tree, "push", "-q", "out", "feature", env=env).returncode == 0
    assert _git(remote, "rev-parse", "feature").stdout.strip() == head


def test_the_other_own_hooks_run_too(worktree):
    """post-commit and post-rewrite are delegated the same way: a commit runs
    the clone's own post-commit, an amend its post-rewrite (the kind as its
    argument); a hook of the clone that isn't executable is skipped."""
    repo, tree, env, log = worktree
    for name in ("pre-push", "post-commit", "post-rewrite"):
        assert (REPO / ".githooks" / name).read_bytes() == (REPO / ".githooks" / "pre-push").read_bytes()
        shutil.copy(REPO / ".githooks" / name, tree / ".githooks" / name)
        (tree / ".githooks" / name).chmod(0o755)
    seen = repo.parent / "seen"
    for name in ("post-commit", "post-rewrite"):
        own = repo / ".git" / "hooks" / name
        own.write_text(f'#!/bin/sh\n{{ echo "$@"; cat; }} >> "{seen}-{name}"\n')
    (repo / ".git" / "hooks" / "post-commit").chmod(0o755)   # post-rewrite stays unexecutable
    (tree / "notes.txt").write_text("changed\n")
    assert _git(tree, "commit", "-q", "--no-verify", "-am", "more", env=env).returncode == 0
    assert (repo.parent / "seen-post-commit").exists() and not (repo.parent / "seen-post-rewrite").exists()
    (repo / ".git" / "hooks" / "post-rewrite").chmod(0o755)
    assert _git(tree, "commit", "-q", "--no-verify", "--amend", "-m", "again", env=env).returncode == 0
    assert (repo.parent / "seen-post-rewrite").read_text().split("\n")[0] == "amend"


@pytest.fixture
def beside_compose(sandbox, tmp_path):
    """run.sh downloaded on its own, next to compose.yaml (the prebuilt image),
    with a wiki and its .env: no checkout, no git."""
    _, env, log = sandbox
    folder = tmp_path / "zone"
    folder.mkdir()
    for name in ("run.sh", "compose.yaml", "compose.podman.yaml"):
        shutil.copy(REPO / name, folder / name)
    wiki = tmp_path / "wiki"
    wiki.mkdir()
    (folder / ".env").write_text(f"ZONE_DATA={wiki}\n")
    return folder, env, log


def _compose_calls(log, what):
    return [l for l in _engine_calls(log, "compose") if " version" not in l and what in l]


def test_beside_compose_yaml_up_runs_the_prebuilt_image(beside_compose):
    folder, env, log = beside_compose
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "from the prebuilt image" in r.stderr
    (up,) = _compose_calls(log, " up ")
    assert up.startswith("compose -f compose.yaml ") and up.endswith(" up -d")
    assert "compose.build.yaml" not in log.read_text() and not _engine_calls(log, "build")


@pytest.mark.parametrize("where", ["sandbox", "beside_compose"])
def test_init_makes_the_wiki_once_before_the_start(request, tmp_path, where):
    # zonewiki init in a container of its own, the service stopped; the
    # service itself gets no flag, which each restart would repeat.
    folder, env, log = request.getfixturevalue(where)
    (tmp_path / "wiki").mkdir(exist_ok=True)
    (folder / ".env").write_text(f"ZONE_DATA={tmp_path / 'wiki'}\n")
    up = " up -d --build" if where == "sandbox" else " up -d"
    init = [" stop zonewiki", " run --rm --no-deps -T zonewiki /app/zonewiki init"]
    if where == "sandbox":
        init.insert(0, " build")
    # An INIT or ZONE_INIT in the shell is no --init.
    for args, more, code, want in (
            (["up"], {"INIT": "1", "ZONE_INIT": "1"}, 0, [up]),
            (["up", "--init"], {}, 0, [*init, up]),
            (["up", "--init"], {"FAKE_EXIT": "2"}, 2, init)):
        log.write_text("")
        r = subprocess.run(["./run.sh", *args], cwd=folder, env={**env, **more}, capture_output=True, text=True)
        assert r.returncode == code, r.stderr
        calls = _compose_calls(log, "")
        assert len(calls) == len(want) and all(c.endswith(w) for c, w in zip(calls, want)), (args, calls)
    if where == "beside_compose":
        log.write_text("")
        r = subprocess.run(["./run.sh", "update", "--init"], cwd=folder, env=env, capture_output=True, text=True)
        assert r.returncode == 0, r.stderr
        calls = _compose_calls(log, "")
        assert [c.split("compose.yaml ")[1].split()[0] for c in calls] == ["pull", "stop", "run", "up"], calls


def test_up_refuses_an_option_it_doesnt_know_and_starts_nothing(beside_compose):
    folder, env, log = beside_compose
    r = subprocess.run(["./run.sh", "up", "--int"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "Unknown option for ./run.sh up: --int" in r.stderr
    assert not log.exists() or not _compose_calls(log, " up ")


def test_help_lists_every_command_in_80_columns(sandbox):
    repo, env, _ = sandbox
    commands = set()
    for label in re.findall(r"^  ([a-z|-]+)\)$", (REPO / "run.sh").read_text(), re.M):
        commands.update(label.split("|"))
    commands -= {"help", "-h", "--help"}
    for flag in ("--help", "-h", "help"):
        r = subprocess.run(["./run.sh", flag], cwd=repo, env=env, capture_output=True, text=True)
        assert r.returncode == 0 and r.stdout.startswith("Usage: ./run.sh"), (flag, r.stderr)
    listed = {line.split()[0] for line in r.stdout.splitlines() if line.startswith("  ") and line[2] != " "}
    assert commands <= listed, commands - listed
    assert "up [--init]" in r.stdout and "update [--init]" in r.stdout
    assert all(len(line) <= 80 for line in r.stdout.splitlines()), [l for l in r.stdout.splitlines() if len(l) > 80]


def test_help_needs_no_engine_and_no_compose_file(tmp_path):
    """Only cat and dirname on PATH: no podman, docker or git."""
    shutil.copy(REPO / "run.sh", tmp_path / "run.sh")
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    for tool in ("cat", "dirname"):
        (bin_dir / tool).symlink_to(shutil.which(tool))
    env = {"PATH": str(bin_dir), "HOME": str(tmp_path)}
    r = subprocess.run([shutil.which("bash"), "./run.sh", "--help"], cwd=tmp_path, env=env,
                       capture_output=True, text=True)
    assert r.returncode == 0 and r.stdout.startswith("Usage: ./run.sh"), r.stderr


def test_an_unknown_command_says_so_in_one_line(sandbox):
    repo, env, log = sandbox
    r = subprocess.run(["./run.sh", "bogus"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and r.stdout == ""
    assert r.stderr == "Unknown command: ./run.sh bogus (./run.sh --help lists the commands)\n"


def test_in_a_checkout_up_builds_from_it(sandbox, tmp_path):
    repo, env, log = sandbox
    wiki = tmp_path / "wiki"
    wiki.mkdir()
    (repo / ".env").write_text(f"ZONE_DATA={wiki}\n")
    r = subprocess.run(["./run.sh", "up"], cwd=repo, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "from this checkout" in r.stderr
    (up,) = _compose_calls(log, " up ")
    assert up.startswith("compose -f compose.build.yaml ") and up.endswith(" up -d --build")


def test_beside_compose_yaml_the_checkouts_commands_say_they_need_one(beside_compose):
    folder, env, log = beside_compose
    for cmd in ("build", "test", "api", "quick", "e2e", "flaky", "bench", "bench-together", "retrieval", "crash", "binaries", "leaks", "ask", "ask-stop",
                "screenshots", "eval"):
        r = subprocess.run(["./run.sh", cmd], cwd=folder, env=env, capture_output=True, text=True)
        assert r.returncode == 1 and "needs a checkout of Zonewiki" in r.stderr, (cmd, r.stderr)
    assert not log.exists() or not [l for l in log.read_text().splitlines()
                                    if not l.startswith(("compose version", "info ", "env "))]


def test_beside_compose_yaml_the_settings_commands_build_nothing(beside_compose):
    folder, env, log = beside_compose
    r = subprocess.run(["./run.sh", "user", "add", "alice"], cwd=folder, env=env, capture_output=True,
                       text=True, stdin=subprocess.DEVNULL)
    assert r.returncode == 0, r.stderr
    assert not _compose_calls(log, " build ")
    (run,) = _compose_calls(log, " run ")
    assert run.startswith("compose -f compose.yaml ") and run.endswith("zonewiki /app/zonewiki user add alice")


def test_update_pulls_the_image_or_the_code_then_starts_again(beside_compose, sandbox, tmp_path):
    folder, env, log = beside_compose
    r = subprocess.run(["./run.sh", "update"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    calls = [l for l in _compose_calls(log, "") if l.endswith((" pull", " up -d"))]
    assert len(calls) == 2 and calls[0].endswith(" pull") and calls[1].endswith(" up -d"), calls
    assert calls[0].startswith("compose -f compose.yaml ")
    # A clone of the checkout: git pull, then the image built again.
    repo, _, _ = sandbox
    clone = tmp_path / "clone"
    assert _git(tmp_path, "clone", "-q", str(repo), str(clone)).returncode == 0
    (clone / ".env").write_text(f"ZONE_DATA={tmp_path / 'wiki'}\n")
    log.unlink()
    r = subprocess.run(["./run.sh", "update"], cwd=clone, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "git pull" in r.stderr
    (up,) = _compose_calls(log, " up ")
    assert up.endswith(" up -d --build") and not _compose_calls(log, " pull")


def test_env_names_the_address_and_the_user_unless_remote_is_allowed(beside_compose, tmp_path):
    # compose without run.sh takes ZONE_BIND/ZONE_UID from .env; run.sh's
    # exports would win over them, so it reads them itself.
    folder, env, log = beside_compose
    wiki = tmp_path / "wiki"
    (folder / ".env").write_text(f"ZONE_DATA={wiki}\nZONE_BIND=0.0.0.0\nZONE_UID=1026\nZONE_GID=100\nZONE_PORT=5080\n")
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "ZONE_BIND=0.0.0.0 ZONE_UID=1026 ZONE_GID=100 " in log.read_text()
    assert "Zonewiki running at http://localhost:5080" in r.stdout
    log.unlink()
    (folder / ".env").write_text(f"ZONE_DATA={wiki}\n")
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert f"ZONE_BIND=127.0.0.1 ZONE_UID={os.getuid()} " in log.read_text()
    log.unlink()
    (folder / ".env").write_text(f"ZONE_DATA={wiki}\nZONE_ALLOW_REMOTE=1\n")
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "ZONE_BIND=0.0.0.0 " in log.read_text()
    # A value is read as compose reads it for the container: without the
    # comment after it, its quotes or a CR, the last line of a name winning;
    # "NAME: value", a BOM and a byte that isn't UTF-8 stop nothing.
    log.unlink()
    (tmp_path / "my #1 wiki").mkdir()
    (folder / ".env").write_bytes(
        b"\xef\xbb\xbfZONE_DATA: \"~/my #1 wiki\" # m\xfcine\n# ZONE_PORT=1\nZONE_ALLOW_REMOTE=1   # the phone\n"
        b"ZONE_UID=7\nexport ZONE_UID='1026'\r\n ZONE_GID = 100 \nZONE_PORT=5081#x # y")
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env={**env, "HOME": str(tmp_path)}, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "ZONE_BIND=0.0.0.0 ZONE_UID=1026 ZONE_GID=100 " in log.read_text()
    assert r.stdout == f"Zonewiki running at http://localhost:5081#x\nZonewiki data: {tmp_path}/my #1 wiki\n"


def test_up_says_running_only_once_zonewiki_listens(beside_compose):
    # compose up -d is content with a container that exits and is restarted:
    # up waits for Zonewiki's "listening on" line and, when the container
    # isn't running, fails with the end of its log instead.
    folder, env, log = beside_compose
    refused = "Zonewiki: /wiki-data holds files (a.md) but isn't a wiki yet."
    env["FAKE_LOGS"] = refused
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 1
    assert "Zonewiki running at" not in r.stdout
    assert "Zonewiki didn't start" in r.stderr and refused in r.stderr and "./run.sh logs" in r.stderr
    # A container compose left running as it was (nothing new in its log,
    # the same run before and after up) is up already.
    env["FAKE_LOGS"] = ""
    env["FAKE_STARTED"] = "2026-11-23T20:00:00Z"
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert "Zonewiki running at http://localhost:5080" in r.stdout


# A podman whose compose fails as docker-compose does without Podman's
# socket (FAKE_PROVIDER: what `compose version` names), and whose socket
# answers only where FAKE_SOCKET is up. FAKE_REMOTE: Podman runs in a
# machine, which run.sh's template asks. FAKE_HANGS: the call that never ends.
SOCKET_ENGINE = """#!/bin/sh
echo "$*" >> "$FAKE_LOG"
case "$*" in
  "compose version") echo "$FAKE_PROVIDER" ;;
  compose*) echo "failed to connect to the docker API" >&2; exit 17 ;;
  "$FAKE_HANGS"*) exec sleep 30 ;;
  info*"{{if not .Host.ServiceIsRemote}}"*) [ -n "$FAKE_REMOTE" ] || echo "$FAKE_SOCKET_PATH" ;;
  info*) echo "$FAKE_SOCKET_PATH" ;;
  "--url unix:///run/fake.sock version") [ "$FAKE_SOCKET" = up ] || exit 125 ;;
  --url*) exit 125 ;;
esac
"""


def _socket_engine(env, tmp_path, **fakes):
    """SOCKET_ENGINE as podman: docker-compose without the socket, unless fakes say else."""
    (tmp_path / "bin" / "podman").write_text(SOCKET_ENGINE)
    env.pop("DOCKER_HOST", None)
    env.update({"FAKE_PROVIDER": "Docker Compose version 5.8.1", "FAKE_SOCKET_PATH": "/run/fake.sock",
                "FAKE_SOCKET": "down", "FAKE_HANGS": "nothing", **fakes})


@pytest.mark.parametrize("provider, path, socket, more_env, said", [
    ("Docker Compose version 5.8.1", "/run/fake.sock", "down", {}, True),
    ("Docker Compose version 5.8.1", "unix:///run/fake.sock", "down", {}, True),
    ("Docker Compose version 5.8.1", "/run/fake.sock", "up", {}, False),    # compose failed for another reason
    ("Docker Compose version 5.8.1", "", "down", {}, False),                # podman names no socket
    ("Docker Compose version 5.8.1", "/run/fake.sock", "down", {"FAKE_REMOTE": "1"}, False),  # a Mac's
    ("Docker Compose version 5.8.1", "/run/fake.sock", "down", {"DOCKER_HOST": "tcp://box:2375"}, False),
    ("podman-compose version 1.5.0", "/run/fake.sock", "down", {}, False),  # needs none
])
def test_a_compose_without_podmans_socket_says_the_way_out(beside_compose, tmp_path, provider, path, socket, more_env, said):
    folder, env, log = beside_compose
    _socket_engine(env, tmp_path, FAKE_PROVIDER=provider, FAKE_SOCKET_PATH=path, FAKE_SOCKET=socket, **more_env)
    for args in (["up"], ["down"], ["user", "list"]):
        r = subprocess.run(["./run.sh", *args], cwd=folder, env=env, capture_output=True, text=True,
                           stdin=subprocess.DEVNULL)
        assert r.returncode == 17, (args, r.stderr)     # compose's own
        assert "failed to connect to the docker API" in r.stderr, (args, r.stderr)
        hint = [l for l in r.stderr.splitlines() if "podman.socket" in l]
        assert len(hint) == said, (args, r.stderr)
        # Podman takes docker-compose where both are there, unless told.
        assert all("start podman.socket" in l and "install podman-compose and set "
                   "PODMAN_COMPOSE_PROVIDER=podman-compose" in l for l in hint), hint


@pytest.mark.parametrize("uid, start", [("1000", "(systemctl --user start podman.socket)"),
                                        ("0", "(systemctl start podman.socket)")])
def test_the_way_to_podmans_socket_is_roots_own_for_root(beside_compose, tmp_path, uid, start):
    folder, env, _ = beside_compose
    _socket_engine(env, tmp_path)
    _stub(tmp_path / "bin", "id", f"echo {uid}\n")
    r = subprocess.run(["./run.sh", "down"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 17 and start in r.stderr, r.stderr


@pytest.mark.parametrize("hangs, said", [("info", False), ("--url", True)])
def test_a_podman_that_hangs_holds_run_sh_for_seconds_only(beside_compose, tmp_path, hangs, said):
    # A timeout of its own on PATH: it notes run.sh's limit and waits less.
    folder, env, log = beside_compose
    _socket_engine(env, tmp_path, FAKE_HANGS=hangs)
    real = shutil.which("timeout", path=env["PATH"])
    _stub(tmp_path / "bin", "timeout", f'echo "limit $1" >> "$FAKE_LOG"\nshift\nexec {real} 0.3 "$@"\n')
    r = subprocess.run(["./run.sh", "down"], cwd=folder, env=env, capture_output=True, text=True, timeout=20)
    assert r.returncode == 17 and ("podman.socket" in r.stderr) == said, r.stderr
    assert set(_engine_calls(log, "limit")) == {"limit 5"}


def test_podmans_socket_is_asked_where_there_is_no_timeout(beside_compose, tmp_path):
    # macOS has none: the commands of PATH without it.
    folder, env, _ = beside_compose
    _socket_engine(env, tmp_path)
    few = tmp_path / "few"
    few.mkdir()
    for d in env["PATH"].split(os.pathsep):
        for f in Path(d).glob("*"):
            if f.name != "timeout" and not os.path.lexists(few / f.name):
                (few / f.name).symlink_to(f)
    env["PATH"] = str(few)
    r = subprocess.run(["./run.sh", "down"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 17 and "podman.socket" in r.stderr and "timeout" not in r.stderr, r.stderr


def test_a_compose_that_works_asks_nothing_of_podmans_socket(beside_compose):
    folder, env, log = beside_compose
    r = subprocess.run(["./run.sh", "up"], cwd=folder, env=env, capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert not _engine_calls(log, "info") and "--url" not in log.read_text()


def test_run_sh_alone_says_what_it_needs(tmp_path, sandbox):
    _, env, _ = sandbox
    shutil.copy(REPO / "run.sh", tmp_path / "run.sh")
    r = subprocess.run(["./run.sh", "up"], cwd=tmp_path, env=env, capture_output=True, text=True)
    assert r.returncode == 1 and "needs compose.yaml beside it" in r.stderr


def test_the_build_label_is_the_commits_time_in_utc_and_says_so(sandbox, tmp_path):
    """ZONE_BUILD names its time zone: a commit made at 20:32 in Vienna (+0100)
    is labelled 19:32 UTC, whatever zone the commit or the machine is in."""
    repo, env, log = sandbox
    wiki = tmp_path / "wiki"
    wiki.mkdir()
    (repo / ".env").write_text(f"ZONE_DATA={wiki}\n")
    when = {**env, "GIT_COMMITTER_DATE": "2026-12-16T20:32:00+01:00", "TZ": "Europe/Vienna"}
    _git(repo, "commit", "-q", "--no-verify", "--allow-empty", "-m", "dated", env=when)
    head = _git(repo, "log", "-1", "--format=%h").stdout.strip()
    r = subprocess.run(["./run.sh", "up"], cwd=repo, env={**env, "TZ": "Europe/Vienna"},
                       capture_output=True, text=True)
    assert r.returncode == 0, r.stderr
    assert f"ZONE_BUILD={head} 2026-12-16 19:32 UTC" in log.read_text()
