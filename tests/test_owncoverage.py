"""scripts/owncoverage.sh: a package's own coverage doesn't drop below
go/owncoverage.txt (Where tests live in docs/spec/testing.md). A script of
run.sh, tested here as the other scripts are (test_tag_message.py)."""

import subprocess
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parent.parent
SCRIPT = REPO / "scripts" / "owncoverage.sh"


def owncoverage_profile(path, blocks):
    """A go test -coverprofile: blocks are (file, statements, count)."""
    lines = ["mode: atomic"]
    for i, (file, stmts, count) in enumerate(blocks):
        lines.append(f"zonewiki/{file}:{i + 1}.2,{i + 1}.9 {stmts} {count}")
    path.write_text("\n".join(lines) + "\n")
    return path


def owncoverage_run(tmp_path, profile, baseline_text, *flags):
    baseline = tmp_path / "owncoverage.txt"
    if baseline_text is not None:
        baseline.write_text(baseline_text)
    result = subprocess.run(["sh", str(SCRIPT), *flags, "--baseline", str(baseline), str(profile)],
                            capture_output=True, text=True, cwd=tmp_path)
    return result, baseline


# internal/wiki: 750 of 1000 statements; the root package: 3 of 4.
WIKI_750 = [("internal/wiki/a.go", 700, 1), ("internal/wiki/b.go", 50, 3), ("internal/wiki/b.go", 250, 0),
            ("main.go", 3, 1), ("main.go", 1, 0)]
BASELINE = "# a comment\n. 3/4 75.0%\ninternal/wiki 750/1000 75.0%\n"


def test_the_same_coverage_passes(tmp_path):
    result, _ = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", WIKI_750), BASELINE)
    assert result.returncode == 0, result.stderr


def test_a_drop_beyond_the_tolerance_fails_naming_the_package(tmp_path):
    blocks = WIKI_750[:1] + [("internal/wiki/b.go", 48, 3), ("internal/wiki/b.go", 252, 0)] + WIKI_750[3:]
    result, _ = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", blocks), BASELINE)
    assert result.returncode == 1
    assert "internal/wiki: own coverage 75.0% -> 74.8% (was 750/1000, now 748/1000)" in result.stderr


def test_a_drop_within_the_tolerance_passes(tmp_path):
    # 750/1000 -> 750/1001: 74.93%, 0.07 points down.
    blocks = WIKI_750 + [("internal/wiki/c.go", 1, 0)]
    result, _ = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", blocks), BASELINE)
    assert result.returncode == 0, result.stderr


def test_a_new_package_is_reported_not_failed(tmp_path):
    blocks = WIKI_750 + [("internal/fresh/f.go", 10, 0)]
    result, _ = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", blocks), BASELINE)
    assert result.returncode == 0, result.stderr
    assert "internal/fresh is new, at 0/10 0.0%" in result.stderr


def test_a_profile_with_none_of_the_baselines_packages_fails(tmp_path):
    # Another module name, or a run of other packages: nothing compared isn't a pass.
    blocks = [("other/pkg/a.go", 10, 1)]
    result, _ = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", blocks), BASELINE)
    assert result.returncode == 1
    assert "none of the baseline's packages" in result.stderr


def test_a_missing_empty_or_unreadable_profile_fails(tmp_path):
    for name, text in [("missing.out", None), ("empty.out", ""), ("modeonly.out", "mode: atomic\n"),
                       ("garbage.out", "mode: atomic\nnot a block\n"), ("nomode.out", "hello\n")]:
        if text is not None:
            (tmp_path / name).write_text(text)
        result, _ = owncoverage_run(tmp_path, tmp_path / name, BASELINE)
        assert result.returncode == 1, name
        assert "Own coverage: the profile" in result.stderr, name


def test_a_missing_or_empty_baseline_fails(tmp_path):
    profile = owncoverage_profile(tmp_path / "c.out", WIKI_750)
    for text in [None, "", "# only a comment\n", "internal/wiki 75%\n"]:
        (tmp_path / "owncoverage.txt").unlink(missing_ok=True)
        result, _ = owncoverage_run(tmp_path, profile, text)
        assert result.returncode == 1, text
        assert "the baseline" in result.stderr, text


def test_write_raises_only_upward(tmp_path):
    # The root package up to 4/4, the wiki down to 700/1000.
    blocks = [("internal/wiki/a.go", 700, 1), ("internal/wiki/b.go", 300, 0), ("main.go", 4, 1),
              ("internal/fresh/f.go", 2, 1)]
    profile = owncoverage_profile(tmp_path / "c.out", blocks)
    result, baseline = owncoverage_run(tmp_path, profile, BASELINE, "--write")
    assert result.returncode == 0, result.stderr
    lines = [line for line in baseline.read_text().splitlines() if not line.startswith("#")]
    assert lines == [". 4/4 100.0%", "internal/fresh 2/2 100.0%", "internal/wiki 750/1000 75.0%"]
    assert "internal/wiki went down, 75.0% -> 70.0% (was 750/1000, now 700/1000); its line stays (--lower lowers it)." \
        in result.stderr
    assert result.stderr.count("went down") == 1

    result, baseline = owncoverage_run(tmp_path, profile, BASELINE, "--write", "--lower")
    assert result.returncode == 0, result.stderr
    assert "internal/wiki 700/1000 70.0%" in baseline.read_text().splitlines()
    assert "internal/wiki went down, 75.0% -> 70.0% (was 750/1000, now 700/1000); its line is lowered." in result.stderr
    assert "say why in the commit message" in result.stderr


def test_write_names_a_lower_percent_of_more_statements(tmp_path):
    # More covered than before, of still more statements: a drop too, one
    # within the check's tolerance (750/1000 -> 751/1002) as well.
    for more, said in [([("internal/wiki/c.go", 50, 1), ("internal/wiki/c.go", 100, 0)],
                        "75.0% -> 69.6% (was 750/1000, now 800/1150)"),
                       ([("internal/wiki/c.go", 1, 1), ("internal/wiki/c.go", 1, 0)],
                        "75.0% -> 75.0% (was 750/1000, now 751/1002)")]:
        profile = owncoverage_profile(tmp_path / "c.out", WIKI_750 + more)
        result, _ = owncoverage_run(tmp_path, profile, BASELINE, "--write")
        assert result.returncode == 0, result.stderr
        assert f"internal/wiki went down, {said}; its line stays" in result.stderr


def test_a_package_missing_from_the_profile_fails(tmp_path):
    # A rename would otherwise start the package over at whatever it has.
    profile = owncoverage_profile(tmp_path / "c.out", WIKI_750[:3])
    result, _ = owncoverage_run(tmp_path, profile, BASELINE)
    assert result.returncode == 1
    assert "Own coverage: . is in the baseline but not in the profile (./run.sh owncoverage --lower drops it)." \
        in result.stderr


def test_write_drops_a_missing_package_only_with_lower(tmp_path):
    profile = owncoverage_profile(tmp_path / "c.out", WIKI_750[:3])
    result, baseline = owncoverage_run(tmp_path, profile, BASELINE, "--write")
    assert result.returncode == 0, result.stderr
    assert [line for line in baseline.read_text().splitlines() if not line.startswith("#")] == \
        [". 3/4 75.0%", "internal/wiki 750/1000 75.0%"]
    assert ". is not in the profile; its line stays (--lower drops it)" in result.stderr

    result, baseline = owncoverage_run(tmp_path, profile, BASELINE, "--write", "--lower")
    assert result.returncode == 0, result.stderr
    assert [line for line in baseline.read_text().splitlines() if not line.startswith("#")] == \
        ["internal/wiki 750/1000 75.0%"]
    assert "say why in the commit message" in result.stderr


def test_write_refuses_a_missing_profile_and_keeps_the_baseline(tmp_path):
    result, baseline = owncoverage_run(tmp_path, tmp_path / "missing.out", BASELINE, "--write")
    assert result.returncode == 1
    assert baseline.read_text() == BASELINE


def test_write_starts_a_missing_baseline(tmp_path):
    result, baseline = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", WIKI_750), None, "--write")
    assert result.returncode == 0, result.stderr
    assert [line for line in baseline.read_text().splitlines() if not line.startswith("#")] == \
        [". 3/4 75.0%", "internal/wiki 750/1000 75.0%"]


@pytest.mark.parametrize("package", ["internal/news", "internal/semantic"])
def test_write_leaves_the_line_of_an_unsteady_package(tmp_path, package):
    # Each reaches a statement more or less from run to run: neither moves
    # its line, with --lower either; a real drop is lowered as any other's.
    was = f"{package} 6120/7770 78.8%"
    for covered, flags, line, said in [
            (6130, [], was, "varies from run to run"), (6130, ["--lower"], was, "varies from run to run"),
            (6119, ["--lower"], was, "varies from run to run"), (6000, [], was, "its line stays (--lower lowers it)"),
            (6000, ["--lower"], f"{package} 6000/7770 77.2%", "its line is lowered")]:
        blocks = [(f"{package}/a.go", covered, 1), (f"{package}/a.go", 7770 - covered, 0), ("main.go", 4, 1)]
        profile = owncoverage_profile(tmp_path / "c.out", blocks)
        result, baseline = owncoverage_run(tmp_path, profile, f". 3/4 75.0%\n{was}\n", "--write", *flags)
        assert result.returncode == 0, result.stderr
        lines = [text for text in baseline.read_text().splitlines() if not text.startswith("#")]
        assert lines == [". 4/4 100.0%", line], (covered, flags)
        assert f"{package} " in result.stderr and said in result.stderr, (covered, flags)


def test_the_check_holds_an_unsteady_package_as_any_other(tmp_path):
    blocks = [("internal/news/a.go", 6000, 1), ("internal/news/a.go", 1770, 0)]
    result, _ = owncoverage_run(tmp_path, owncoverage_profile(tmp_path / "c.out", blocks),
                                "internal/news 6120/7770 78.8%\n")
    assert result.returncode == 1
    assert "internal/news: own coverage 78.8% -> 77.2%" in result.stderr
