"""The Containerfiles: pins that must agree with each other and with the
code, and the layering that keeps a code change from refetching the model."""

import gzip
import hashlib
import json
import re
import shutil
import subprocess

import pytest

from tests.goserver import binary
from tests.settings import REPO
from tests.test_js_guards import IMAGE_ESLINT, IMAGE_TSC

CONTAINERFILE = (REPO / "Containerfile").read_text(encoding="utf-8")
TOOLS = (REPO / "Containerfile.tools").read_text(encoding="utf-8")


def args(text: str) -> dict[str, str]:
    return dict(re.findall(r"^ARG (\w+)=(\S*)", text, re.M))


def stage(name: str) -> str:
    start = CONTAINERFILE.index(f" AS {name}\n")
    end = CONTAINERFILE.find("\nFROM ", start)
    return CONTAINERFILE[start:end]


def test_the_model_is_the_one_the_server_checks():
    embed = (REPO / "go" / "internal" / "semantic" / "embed.go").read_text(encoding="utf-8")
    a = args(stage("semantic"))
    assert f'defaultModel  = "{a["MODEL"]}"' in embed
    assert f'modelRevision = "{a["MODEL_REVISION"]}"' in embed
    assert f'{{"model.safetensors", "{a["MODEL_WEIGHTS_SHA256"]}"}}' in embed
    # The weights as the model's authors publish them (float16), not the
    # ONNX export of them, twice the size for the same numbers.
    assert f'"$base/model.safetensors"' in stage("semantic") and "onnx" not in stage("semantic")
    assert f'{{"tokenizer.json", "{a["MODEL_VOCAB_SHA256"]}"}}' in embed


def test_the_semantic_layer_takes_nothing_from_the_repo():
    # Else every change to the code would download the model again.
    assert "COPY" not in stage("semantic")


def test_base_images_and_ci_actions_are_pinned_by_hash():
    # A tag can be moved to other content: what builds and publishes Zonewiki
    # names the exact image (its digest) and the exact commit of an action.
    bases = dict(re.findall(r"^ARG (UBUNTU)=(\S+)", CONTAINERFILE, re.M))
    froms = re.findall(r"^FROM (\S+)", CONTAINERFILE + TOOLS, re.M)
    assert froms.count("${UBUNTU}") == 3 and len(froms) == 4
    for image in [bases["UBUNTU"]] + [f for f in froms if f != "${UBUNTU}"]:
        assert re.fullmatch(r"[\w./-]+:[\w.-]+@sha256:[0-9a-f]{64}", image), image
    # Every workflow, whatever it is called: a new one is held to the same.
    workflows = [p for d in (".github", ".forgejo") for p in sorted((REPO / d / "workflows").glob("*.yml"))]
    assert {p.name for p in workflows} >= {"ci.yml", "codeql.yml"}
    ci = "".join(p.read_text(encoding="utf-8") for p in workflows)
    for image in re.findall(r"^\s+image: (\S+)$", ci, re.M):   # a job's container (Forgejo)
        assert re.fullmatch(r"[\w./-]+:[\w.-]+@sha256:[0-9a-f]{64}", image), image
    uses = re.findall(r"uses: (\S+)(.*)", ci)
    assert len(uses) > 10
    for action, comment in uses:
        # owner/repo, maybe a folder of it (github/codeql-action/init).
        assert re.fullmatch(r"[\w-]+/[\w-]+(/[\w-]+)*@[0-9a-f]{40}", action), action
        assert re.fullmatch(r" # v\d+\.\d+\.\d+", comment), action   # the release it is


def test_codeql_is_told_of_checks_that_exist():
    """The functions .github/codeql/extensions/ calls Zonewiki's checks are in
    the code under those names: CodeQL says nothing of a row that matches
    no function, it only reports again what the check had settled. And the
    workflow reads the config that leaves the tests out."""
    ext = REPO / ".github" / "codeql" / "extensions" / "zone-go"
    pack = (ext / "codeql-pack.yml").read_text(encoding="utf-8")
    assert "codeql/go-all" in pack and "- models.yml" in pack
    models = (ext / "models.yml").read_text(encoding="utf-8")
    rows = re.findall(r'^\s+- \["([\w/]+)", "(\w*)", False, "(\w+)", "", "", "[\w\[\]]+", (?:"true", )?"([\w-]+)", "manual"\]$',
                      models, re.M)
    # Every row is read: one the pattern doesn't match would go unchecked.
    # Each line under a data: key but blanks and comments counts as one,
    # however it is spelled.
    assert rows and len(rows) == len(model_data_lines(models))
    for package, typ, func, kind in rows:
        assert kind in ("path-injection", "html-injection", "url-redirection"), func
        assert package == "zonewiki" or package.startswith("zonewiki/internal/"), package
        assert go_declares(package, typ, func), \
            f"{package}: no {typ + '.' if typ else ''}{func}, or one of its own beside an embedded type's"
    workflow = (REPO / ".github" / "workflows" / "codeql.yml").read_text(encoding="utf-8")
    assert "config-file: ./.github/codeql/codeql-config.yml" in workflow
    config = (REPO / ".github" / "codeql" / "codeql-config.yml").read_text(encoding="utf-8")
    assert "\npaths-ignore:\n  - tests\n" in config


def go_declares(package: str, typ: str, func: str) -> bool:
    """The Go package declares the function, or the method on the type, or
    the type embeds one of the package's types (*content.Content, and
    Content's *shared.Shared) that has
    it, as Wiki has Shared's UploadPath; not both: a method of the type's
    own would shadow the promoted one, and a row standing for the check it
    embeds would trust it unread."""
    own, promoted = go_declares_where(package, typ, func)
    return own != promoted


def go_declares_where(package: str, typ: str, func: str) -> tuple[bool, bool]:
    """Whether the type (the package, for typ "") declares the function
    itself, and whether a type it embeds has it."""
    folder = REPO / "go" / package.removeprefix("zonewiki").lstrip("/")
    source = "".join(p.read_text(encoding="utf-8") for p in sorted(folder.glob("*.go")) if not p.name.endswith("_test.go"))
    decl = rf"^func \(\w+ \*?{typ}\) {func}\(" if typ else rf"^func {func}\("
    struct = re.search(rf"^type {typ} struct {{\n(.*?)^}}", source, re.M | re.S) if typ else None
    embedded = re.findall(r"^\t\*?(?:(\w+)\.)?(\w+)$", struct.group(1), re.M) if struct else []
    return (bool(re.search(decl, source, re.M)),
            any(any(go_declares_where(f"zonewiki/internal/{pkg}" if pkg else package, inner, func)) for pkg, inner in embedded))


def model_data_lines(models: str) -> list[str]:
    """The lines of models.yml under a data: key (indented deeper than it),
    blank lines and comments aside."""
    lines, under = [], None
    for line in models.splitlines():
        text = line.strip()
        if not text or text.startswith("#"):
            continue
        indent = len(line) - len(line.lstrip())
        if under is not None and indent > under:
            lines.append(line)
            continue
        under = indent if text == "data:" else None
    return lines


def test_both_images_build_with_the_same_go():
    for key in ("GO_VERSION", "GO_SHA256_AMD64", "GO_SHA256_ARM64"):
        assert args(stage("build"))[key] == args(TOOLS)[key], key
    for gomod in (REPO / "go" / "go.mod", REPO / "go.mod"):
        assert f"\ngo {args(TOOLS)['GO_VERSION']}\n" in gomod.read_text(encoding="utf-8"), gomod


def test_the_binary_is_built_with_zones_own_files():
    # zonefiles.go builds the browser code, the docs (Help, zone_help) and the
    # licenses into the binary: the build stage copies what its go:embed line
    # names, and the image serves the binary's copies, with none beside it.
    embed = re.search(r"^//go:embed (.+)$", (REPO / "zonefiles.go").read_text(encoding="utf-8"), re.M).group(1).split()
    assert embed == ["public", "README.md", "docs/manual/*.md", "docs/spec/*.md", "docs/screenshots/*.png",
                     "LICENSE", "THIRD_PARTY_LICENSES"]
    build = stage("build")
    for line in ("COPY zonefiles.go README.md LICENSE THIRD_PARTY_LICENSES /src/", "COPY public/ /src/public/",
                 "COPY docs/manual/ /src/docs/manual/", "COPY docs/spec/ /src/docs/spec/",
                 "COPY docs/screenshots/*.png /src/docs/screenshots/"):
        assert line in build, line
    final = CONTAINERFILE[CONTAINERFILE.rindex("\nFROM "):]
    assert "COPY public/" not in final and "COPY docs/" not in final


def test_the_ordinary_build_has_no_fault_point():
    """The program the tests run, built without a tag as a release is, holds
    no ZONE_FAULT, the variable of the fault matrix's build that makes a
    write fail (go/internal/atomicfile/faultpoints.go). The compiler has put
    together a name written in parts. The first eight letters are looked for:
    a comparison (k == "ZONE_FAULT") has the name in its instructions, cut
    there on amd64, and smaller on arm64, where it isn't found. The spec it
    carries names it: that file's text is taken out first."""
    built = binary().read_bytes()
    assert b"ZONE_DATA" in built   # its strings are read: an empty search finds nothing
    for spec in (REPO / "docs" / "spec").glob("*.md"):
        if b"ZONE_FAULT" in (text := spec.read_bytes()):
            assert text in built, spec
            built = built.replace(text, b"")
    assert b"ZONE_FAU" not in built


def test_the_builds_are_sent_only_what_they_copy():
    # Without .dockerignore every build sent the whole checkout to the engine,
    # its history and worktrees too. It leaves out all but what a COPY names.
    ignore = [line for line in (REPO / ".dockerignore").read_text(encoding="utf-8").splitlines()
              if line and not line.startswith("#")]
    copied = {source for line in re.findall(r"^COPY (?!--from)(.+)$", CONTAINERFILE + TOOLS, re.M)
              for source in line.split()[:-1]}
    assert ignore[0] == "*"
    sent = {line[1:] for line in ignore if line.startswith("!")}
    folders = tuple(entry for entry in sent if entry.endswith("/"))
    assert [source for source in copied if source not in sent and not source.startswith(folders)] == []
    assert sent <= copied


def test_the_root_module_is_there_for_go_mod_download():
    # go/go.mod takes the module of Zonewiki's own files from ../ (replace): both
    # images fetch the modules with the root's go.mod beside go/.
    assert "require zonefiles v0.0.0\n\nreplace zonefiles => ../\n" in (REPO / "go" / "go.mod").read_text(encoding="utf-8")
    assert re.search(r"^module zonefiles$", (REPO / "go.mod").read_text(encoding="utf-8"), re.M)
    build = stage("build")
    assert build.index("COPY go.mod /src/") < build.index("RUN go mod download") < build.index("COPY go/ ./")
    assert "COPY go.mod /tmp/gomod/\nCOPY go/go.mod go/go.sum /tmp/gomod/go/\nRUN cd /tmp/gomod/go && go mod download" in TOOLS


def test_the_image_ships_the_licenses():
    final = CONTAINERFILE[CONTAINERFILE.rindex("\nFROM "):]
    assert "COPY LICENSE THIRD_PARTY_LICENSES ./" in final


def test_zones_license_is_the_agpl():
    assert (REPO / "LICENSE").read_text(encoding="utf-8").lstrip().startswith("GNU AFFERO GENERAL PUBLIC LICENSE")
    assert "org.opencontainers.image.licenses=AGPL-3.0-or-later" in (REPO / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8")


def test_the_notices_name_what_is_pinned():
    # Raising a pin without its license fails here. The notices are for what a
    # release links (scripts/released-modules.sh's ALLOWED, which run.sh
    # binaries holds each binary to); go.mod's other modules are the SQLite
    # store's driver and its own, linked only with the tag sqlitestore.
    notices = (REPO / "THIRD_PARTY_LICENSES").read_text(encoding="utf-8")
    gomod = (REPO / "go" / "go.mod").read_text(encoding="utf-8")
    script = (REPO / "scripts" / "released-modules.sh").read_text(encoding="utf-8")
    released = set(re.search(r'^ALLOWED="([^"]+)"$', script, re.M).group(1).split()) - {"zonefiles"}
    modules = dict(re.findall(r"^\t(\S+) (v\S+)", gomod, re.M))
    assert released and released <= modules.keys()
    for module in released:
        assert f"{module} {modules[module]}\n" in notices
    assert f"Go {args(TOOLS)['GO_VERSION']} " in notices
    assert args(stage("semantic"))["MODEL_REVISION"] in notices


def test_every_vendored_library_has_its_license():
    folders = [p for p in (REPO / "public" / "vendor").iterdir() if p.is_dir()]
    assert folders
    for folder in folders:
        assert (folder / "LICENSE").is_file(), folder.name


def test_mermaids_notices_are_for_the_vendored_bundle():
    # Updating mermaid.min.js without docs/licenses/mermaid_notices.py fails here.
    folder = REPO / "public" / "vendor" / "mermaid"
    notices = (folder / "THIRD_PARTY_LICENSES").read_text(encoding="utf-8")
    assert hashlib.sha256((folder / "mermaid.min.js").read_bytes()).hexdigest() in notices
    # elkjs is the one copyleft package in the bundle: its GPL option is what lets
    # Zonewiki ship it under the AGPL, and both licenses ask for a way to get the source.
    assert "License: EPL-2.0 OR GPL-3.0-or-later" in notices
    assert "https://github.com/kieler/elkjs" in notices
    assert "GNU GENERAL PUBLIC LICENSE" in (folder / "COPYING.GPL-3.0").read_text(encoding="utf-8")


def test_the_tiptap_bundle_is_built_from_its_lock():
    # Tiptap is the one vendored library bundled, not downloaded: build.sh
    # installs the lock's packages (each by its hash, no install script run)
    # outside the repo, patches one line and bundles them, naming in the
    # banner what it was built from. Raising a version without rebuilding,
    # or a lock entry without a hash, fails here.
    script = REPO / "scripts" / "tiptap-bundle"
    package = json.loads((script / "package.json").read_text(encoding="utf-8"))
    assert package["private"] is True
    wanted = package["dependencies"]
    assert {"@tiptap/core", "@tiptap/markdown", "@tiptap/suggestion"} <= wanted.keys()
    for name, version in wanted.items():
        assert re.fullmatch(r"\d+\.\d+\.\d+", version), name
    lock = json.loads((script / "package-lock.json").read_text(encoding="utf-8"))
    packages = lock["packages"]
    assert packages[""]["dependencies"] == wanted
    for name, version in wanted.items():
        assert packages[f"node_modules/{name}"]["version"] == version
    for name, entry in packages.items():
        if name:   # "" is this folder itself
            assert re.fullmatch(r"\d+\.\d+\.\d+", entry["version"]), name
            assert entry["integrity"].startswith("sha512-"), name
            assert entry["resolved"].startswith("https://registry.npmjs.org/"), name
    build = (script / "build.sh").read_text(encoding="utf-8")
    assert "npm ci --ignore-scripts" in build
    assert 'grep -qF "$old" "$f" || {' in build   # the patch no longer applying stops the build
    folder = REPO / "public" / "vendor" / "tiptap"
    banner = (folder / "tiptap.js").read_text(encoding="utf-8").split("\n", 1)[0]
    versions = " ".join(f"{name}@{version}" for name, version in wanted.items())
    assert banner == ("/*! Tiptap for Zonewiki, made by scripts/tiptap-bundle/build.sh"
                      f" (contentIndent patched) from: {versions} */")
    assert (folder / "LICENSE").read_text(encoding="utf-8").startswith("MIT License")
    notices = (folder / "THIRD_PARTY_LICENSES").read_text(encoding="utf-8")
    for name, version in wanted.items():
        if name != "esbuild":   # the bundler, not bundled
            assert f"== {name} {version} (MIT)\n" in notices, name
    assert "== esbuild" not in notices and "(no license file in the package)" not in notices
    # Every package the lock installs has its notice, but the bundler and
    # those esbuild found no import of (re-exported by StarterKit's own
    # copies, or unused): a bundled one without its notice fails here.
    not_bundled = {"@tiptap/extension-bullet-list", "@tiptap/extension-dropcursor",
                   "@tiptap/extension-gapcursor", "@tiptap/extension-list-item",
                   "@tiptap/extension-list-keymap", "@tiptap/extension-ordered-list",
                   "prosemirror-changeset", "prosemirror-inputrules"}
    for name, entry in packages.items():
        name = name.removeprefix("node_modules/")
        if name and "esbuild" not in name and name not in not_bundled:
            assert f"== {name} {entry['version']} (MIT)\n" in notices, name


def test_the_release_build_packs_the_big_bundles(tmp_path):
    # The bundles are committed raw; the release builds (the Containerfile, run.sh
    # binaries) pack a copy of public/ with scripts/pack-vendor.sh, which keeps the
    # binary small: no file over 2 MB is left (Mermaid: 5.5 MB, 1.6 MB gzipped),
    # and each name.gz is its bundle, served at the name without .gz.
    public = shutil.copytree(REPO / "public", tmp_path / "public")
    out = subprocess.run(["sh", str(REPO / "scripts" / "pack-vendor.sh"), str(public)],
                         capture_output=True, text=True, check=True).stdout.split()
    packed = sorted(p.relative_to(public).as_posix()[:-3] for p in public.rglob("*.gz"))
    assert sorted(out) == packed and "vendor/mermaid/mermaid.min.js" in packed
    for name in packed:
        assert not (public / name).exists()
        assert gzip.decompress((public / f"{name}.gz").read_bytes()) == (REPO / "public" / name).read_bytes()
    assert [p for p in public.rglob("*") if p.stat().st_size > 2 << 20] == []
    # Both release builds use it, on a copy: the image's, and run.sh's through
    # go build -overlay, so the checkout stays as committed.
    build = stage("build")
    assert build.index("COPY public/ /src/public/") < build.index("RUN sh /src/scripts/pack-vendor.sh /src/public") \
        < build.index("RUN go build")
    binaries = (REPO / "run.sh").read_text(encoding="utf-8")
    binaries = binaries[binaries.index("\n  binaries)\n"):]
    binaries = binaries[:binaries.index("\n    ;;\n")]
    assert 'sh scripts/pack-vendor.sh "$tmp/public" > "$tmp/packed"' in binaries
    assert '-overlay "$tmp/overlay.json"' in binaries


def test_packing_nothing_stops_the_build(tmp_path):
    # The Containerfile's RUN has nothing after the script to notice a pack that
    # found no bundle and would go on with them raw: the script itself refuses.
    lib = tmp_path / "vendor" / "lib"
    lib.mkdir(parents=True)
    (lib / "a.min.js").write_text("small")
    pack = ["sh", str(REPO / "scripts" / "pack-vendor.sh"), str(tmp_path)]
    assert subprocess.run(pack, capture_output=True).returncode != 0


def test_packing_takes_a_name_as_it_is(tmp_path):
    # Not read as a pattern: [a].min.js would pack a.min.js instead.
    lib = tmp_path / "vendor" / "lib"
    lib.mkdir(parents=True)
    (lib / "a.min.js").write_text("small")
    (lib / "[a].min.js").write_bytes(bytes(200 << 10))
    pack = ["sh", str(REPO / "scripts" / "pack-vendor.sh"), str(tmp_path)]
    assert subprocess.run(pack, capture_output=True, text=True, check=True).stdout == "vendor/lib/[a].min.js\n"
    assert sorted(p.name for p in lib.iterdir()) == ["[a].min.js.gz", "a.min.js"]


def test_the_binary_is_zonewiki():
    final = CONTAINERFILE[CONTAINERFILE.rindex("\nFROM "):]
    assert "COPY --from=build /zonewiki ./zonewiki" in final
    # Every interface in the container, for its network bridge: the binary's
    # default port alone would be the container's localhost, out of reach.
    assert 'CMD ["/app/zonewiki", "--addr", "0.0.0.0:5080"]' in final
    for compose in ("compose.build.yaml", "compose.yaml", "compose.volume.yaml"):
        assert '"/app/zonewiki", "health"' in (REPO / compose).read_text(encoding="utf-8")


def test_the_prebuilt_image_stays_on_localhost_until_opened():
    # compose.yaml is the manual's first way into a container, on a
    # laptop too: its port is loopback's, as compose.build.yaml's, until .env says
    # ZONE_BIND=0.0.0.0, and Zonewiki is told the same address (First run asks
    # for a login once it is on the network). It pulls, never builds.
    compose = (REPO / "compose.yaml").read_text(encoding="utf-8")
    body = "\n".join(l for l in compose.splitlines() if not l.lstrip().startswith("#"))
    assert '- "${ZONE_BIND:-127.0.0.1}:${ZONE_PORT:-5080}:5080"' in body
    assert "ZONE_BIND: ${ZONE_BIND:-127.0.0.1}" in body
    assert "image: ghcr.io/zonewiki/zonewiki:latest" in body and "build:" not in body
    assert "0.0.0.0" not in body


def test_a_volume_belongs_to_the_user_zonewiki_runs_as():
    # compose.volume.yaml: a new volume takes the owner of the image's folder
    # it is mounted on, so that folder's and the container's user are the same,
    # and nothing is asked of a .env the NAS's container app hasn't got.
    final = CONTAINERFILE[CONTAINERFILE.rindex("\nFROM "):]
    owner = re.search(r"^RUN install -d -m 700 -o (\d+) -g (\d+) /wiki-data$", final, re.M)
    compose = (REPO / "compose.volume.yaml").read_text(encoding="utf-8")
    body = "\n".join(l for l in compose.splitlines() if not l.lstrip().startswith("#"))
    assert owner and f'user: "{owner[1]}:{owner[2]}"' in body and owner[1] != "0"
    assert "- wiki:/wiki-data" in body and "ZONE_DATA: /wiki-data" in body
    assert "image: ghcr.io/zonewiki/zonewiki:latest" in body and "build:" not in body
    assert "${" not in body and "env_file" not in body
    # On the network, and Zonewiki told so: First run asks for a login.
    assert "ZONE_BIND: 0.0.0.0" in body and 'ZONE_ALLOW_REMOTE: "1"' in body


def test_ci_publishes_semantic_search_and_measures_it():
    # The image CI publishes has the model, and the retrieval job, which
    # runs it against the floors, is on (both were off from 2026-11-18 to
    # 2026-11-26, while onnxruntime ran the model and its source was gone).
    for path in (".github/workflows/ci.yml", ".forgejo/workflows/ci.yml"):
        ci = (REPO / path).read_text(encoding="utf-8")
        assert "ZONE_SEMANTIC_SEARCH=on" in ci and "ZONE_SEMANTIC_SEARCH=off" not in ci, path
        job = ci[ci.index("\n  retrieval:\n"):]
        job = job[:job.index("\n  image:\n")]
        assert "if: false" not in job and "./run.sh retrieval" in job, path


def test_nothing_runs_the_model_but_the_binary():
    # Semantic search's model runs in Go (go/internal/encoder): no runtime
    # is downloaded into an image or linked into the binary, which is built
    # without cgo and with Go's simd experiment, in both images alike.
    assert "onnxruntime" not in CONTAINERFILE.lower() and "onnxruntime" not in TOOLS.lower()
    assert "onnxruntime" not in (REPO / "go" / "go.mod").read_text(encoding="utf-8")
    env = "ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local CGO_ENABLED=0 GOEXPERIMENT=simd\n"
    assert env in stage("build") and env in TOOLS
    # A plain go build (no experiment) is tested too: the same vectors, slower.
    run_sh = (REPO / "run.sh").read_text(encoding="utf-8")
    assert "GOEXPERIMENT= $gotest ./internal/encoder" in run_sh


def test_forgejo_runs_no_forks_code():
    """Forgejo's jobs get the host engine's socket (root on the host, and the
    registry token's next image job): a pull request from another repository
    runs no job there. The checks say so; every other job needs them or runs
    for no pull request (docs/spec/security.md, CI runs no stranger's code).
    A fork can change this file in its pull request: Forgejo's approval of a
    fork's run, which no test can check, holds then."""
    ci = (REPO / ".forgejo" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    jobs = re.split(r"\n  (?=[a-z]+:\n)", "\n" + ci.split("\njobs:\n", 1)[1])[1:]
    assert [j.split(":", 1)[0] for j in jobs] == ["checks", "bench", "retrieval", "image", "github"]
    for job in jobs:
        name = job.split(":", 1)[0]
        if name == "checks":
            assert "\n    if: github.event_name != 'pull_request' || " \
                   "github.event.pull_request.head.repo.full_name == github.repository\n" in job
        else:
            assert re.search(r"\n    needs: \[checks[,\]]", job), name
        if name == "bench":
            # It also waits for retrieval and the image, whatever they end in,
            # so its own if: must still ask that the checks passed (a fork's
            # pull request skips them, and !cancelled() alone would run it).
            assert "\n    if: ${{ !cancelled() && needs.checks.result == 'success' }}\n" in job


def test_only_forgejo_runs_the_bench():
    # The bench measures time against budgets: on Forgejo's runner, the same
    # machine every run. GitHub gets only what passed there, and its shared
    # runners would fail it for their neighbours, on the public main.
    assert "\n  bench:\n" in (REPO / ".forgejo" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    github = (REPO / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    assert "\n  bench:\n" not in github and "./run.sh bench" not in github


def test_a_tag_releases_the_binaries():
    # On a v* tag, once the checks pass, GitHub's CI builds the binaries with
    # run.sh (in the tools image, whose Go is the image's: above) and attaches
    # them, their sums and the licenses to the tag's release with gh.
    ci = (REPO / ".github" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    job = ci[ci.index("\n  release:\n"):]
    for line in ("    needs: [checks]\n", "    if: startsWith(github.ref, 'refs/tags/v')\n", "      contents: write\n",
                 "        run: ./run.sh binaries\n", 'gh release upload "$TAG" dist/* --clobber\n'):
        assert line in job, line
    # The notes are the tag's message, and actions/checkout may leave the tag
    # lightweight (gh would then take the commit's message): the job fetches the
    # tag as it is and refuses one that isn't annotated, before it makes the release.
    assert job.index('git fetch -q --force origin "+$GITHUB_REF:$GITHUB_REF"') < job.index('!= tag ]') < job.index("gh release create")
    run_sh = (REPO / "run.sh").read_text(encoding="utf-8")
    # The tag is the version the binary says: the checks, which the image,
    # the binaries and Forgejo's push to GitHub wait for, fail a v* tag that
    # isn't (run.sh test, by scripts/check-release-tag.sh), and the version is
    # where that looks for it.
    tests = run_sh[run_sh.index("\n  test)\n"):run_sh.index("\n  bench)\n")]
    assert tests.index('refs/tags/v*) scripts/check-release-tag.sh "${GITHUB_REF#refs/tags/}" ;;') < tests.index("build_image")
    tag = (REPO / "scripts" / "check-release-tag.sh").read_text(encoding="utf-8")
    version = tag.index('grep -qxF "const Version = \\"${1#v}\\"" go/internal/store/config.go')
    # Its message, the release's notes, mentions no one (tests/test_tag_message.py),
    # read from the tag as it is, since actions/checkout may leave it lightweight.
    fetch = tag.index('git fetch -q --no-tags origin "+refs/tags/$1:refs/tags/$1"')
    assert version < fetch < tag.index('scripts/check-tag-message.sh "$1"')
    assert re.search(r'^const Version = "\d+\.\d+\.\d+(-dev)?"$', (REPO / "go" / "internal" / "store" / "config.go").read_text(encoding="utf-8"), re.M)
    for workflow in (ci, (REPO / ".forgejo" / "workflows" / "ci.yml").read_text(encoding="utf-8")):
        assert "check: [test, e2e, leaks]" in workflow
    binaries = run_sh[run_sh.index("\n  binaries)\n"):]
    binaries = binaries[:binaries.index("\n    ;;\n")]
    assert "build_image zonewiki-tools -f Containerfile.tools" in binaries
    assert "for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do" in binaries
    assert 'CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags="-s -w"' in binaries
    assert binaries.index("sh scripts/released-modules.sh dist/zonewiki-*") < binaries.index("cp LICENSE THIRD_PARTY_LICENSES dist/")
    assert "sha256sum zonewiki-* LICENSE THIRD_PARTY_LICENSES > SHA256SUMS" in binaries
    assert "/dist/" in (REPO / ".gitignore").read_text(encoding="utf-8").splitlines()


def test_the_version_is_not_older_than_the_latest_tag():
    # Between releases the version names the next one with "-dev" (Version in
    # docs/spec/deployment.md), so a build after a tag never says it is the tag.
    # Skipped where the checkout has no tags (a CI clone, an export).
    config = (REPO / "go" / "internal" / "store" / "config.go").read_text(encoding="utf-8")
    version = re.search(r'^const Version = "(\d+)\.(\d+)\.(\d+)(-dev)?"$', config, re.M)
    assert version, "const Version is major.minor.patch, with -dev between releases"
    tags = subprocess.run(["git", "-C", str(REPO), "tag", "--list", "v[0-9]*"], capture_output=True, text=True)
    latest = [tuple(map(int, t[1:].split("."))) for t in tags.stdout.split() if re.fullmatch(r"v\d+\.\d+\.\d+", t)]
    if not latest:
        pytest.skip("no release tags in this checkout")
    now = tuple(map(int, version.groups()[:3]))
    newest = max(latest)
    # The tagged commit has the plain number; every later one is above it, with -dev.
    assert now > newest or now == newest and not version.group(4), f"version {now} is not above the latest tag {newest}"


def test_forgejos_runs_go_one_at_a_time():
    """One concurrency group for the repository, queued and not cancelled:
    two runs at once on the runner's host (main and a tag pushed together)
    failed the browser tests and the bench. On the workflow alone: Forgejo
    ignores a group on a job, which would only look as if it held."""
    ci = (REPO / ".forgejo" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    assert "\nconcurrency:\n  group: ci\n  cancel-in-progress: false\n" in ci
    assert ci.count("concurrency:") == 1


def test_forgejo_publishes_to_the_other_repository_only_as_it_is():
    """The github job pushes main's commit or a tag to the other repository
    after the checks, never forced (so the hashes there are Forgejo's), only
    for a push, with GitHub's host key held to its published fingerprint and
    nothing sent without the key (docs/spec/deployment.md, Publishing to GitHub).
    What the step does with a tag that was moved: tests/test_ci_publish.py."""
    ci = (REPO / ".forgejo" / "workflows" / "ci.yml").read_text(encoding="utf-8")
    job = ci[ci.index("\n  github:\n"):]
    for line in ("    needs: [checks]\n", "    if: github.event_name == 'push' && vars.PUBLISH_REPO != ''\n",
                 "          fetch-depth: 0\n", "SHA256:+DiY3wvvV6TuJJhbpZisF/zLDA0zPMSvHdkr4UvCOqU",
                 'if [ -z "$PUBLISH_KEY" ]; then', 'git push publish "$sha:refs/heads/main"',
                 'git push publish "$tag:$GITHUB_REF"', "-o BatchMode=yes"):
        assert line in job, line
    # Never forced: no push with --force, -f or a "+" refspec. (The tag's
    # fetch is forced on purpose: it replaces the lightweight tag that
    # actions/checkout leaves in the runner's clone with the annotated one.)
    pushes = [l for l in job.splitlines() if "git push" in l]
    assert len(pushes) == 2
    assert not any("--force" in l or " -f" in l or ' "+' in l for l in pushes), pushes
    assert job.count("--force") == 1 and 'git fetch -q --force origin "+$GITHUB_REF:$GITHUB_REF"' in job
    assert "StrictHostKeyChecking" not in job
    # The key and the check come from secrets, the repository from a variable.
    for name in ("PUBLISH_KEY", "PUBLISH_CHECK"):
        assert f"{name}: ${{{{ secrets.{name} }}}}" in job
    assert "PUBLISH_REPO: ${{ vars.PUBLISH_REPO }}" in job


def test_the_target_architecture_has_no_default():
    # A default in the ARG wins over the one buildx sets, so the arm64 image
    # was built with amd64's Go ("Exec format error"). The Containerfile
    # falls back on the container's own architecture instead.
    assert not re.search(r"^ARG TARGETARCH=", CONTAINERFILE, re.M)
    # (Go alone: the model, the other download, is the same for every one.)
    assert CONTAINERFILE.count("${TARGETARCH:-$(dpkg --print-architecture)}") == 1
    # The tools image likewise (gitleaks, ast-grep and Go): on an arm64
    # machine ./run.sh test got amd64's.
    assert not re.search(r"^ARG TARGETARCH=", TOOLS, re.M)
    assert TOOLS.count("${TARGETARCH:-$(dpkg --print-architecture)}") == 3


def test_the_tools_that_answer_questions_are_pinned():
    # ast-grep as gitleaks: a version and a sum per architecture, checked
    # before it is unpacked. gopls is built with the image's own Go at an
    # exact version (Go's checksum database checks its modules), onto every
    # user's PATH; both before the repo's files are copied in, so a change
    # to go.sum or the tests' packages doesn't build them again.
    a = args(TOOLS)
    assert re.fullmatch(r"\d+\.\d+\.\d+", a["AST_GREP_VERSION"])
    for key in ("AST_GREP_SHA256_X64", "AST_GREP_SHA256_ARM64"):
        assert re.fullmatch(r"[0-9a-f]{64}", a[key]), key
    assert 'echo "$sum  /tmp/ast-grep.zip" | sha256sum -c -' in TOOLS
    assert "sha256sum -c - \\\n && python3 -m zipfile -e /tmp/ast-grep.zip" in TOOLS
    assert re.fullmatch(r"\d+\.\d+\.\d+", a["GOPLS_VERSION"])
    assert 'GOBIN=/usr/local/bin ' in TOOLS
    assert 'go install -modcacherw "golang.org/x/tools/gopls@v${GOPLS_VERSION}"' in TOOLS
    assert "GOTOOLCHAIN=local" in TOOLS[:TOOLS.index("ARG GOPLS_VERSION")]
    # The git-core PPA's key alone is copied in earlier: it changes with the key.
    first_copy = TOOLS.index("\nCOPY ", TOOLS.index("\nCOPY git-core-ppa.asc ") + 1)
    assert TOOLS.index("ARG AST_GREP_VERSION") < first_copy and TOOLS.index("ARG GOPLS_VERSION") < first_copy


def test_the_tools_image_has_strace_and_the_apps_image_hasnt():
    # ./run.sh crash records with it (tests/crash).
    assert re.search(r"apt-get install -y --no-install-recommends [^\\]*\bstrace\b", TOOLS)
    assert "strace" not in CONTAINERFILE


def test_eslint_and_tsc_are_installed_as_the_lock_file_says():
    # ESLint and TypeScript read the browser's code in ./run.sh test
    # (tests/test_js_guards.py, which skips without them): the tools image
    # has them, where that test looks for them, at the versions package.json
    # names, with every package they bring named by its hash in the lock
    # file, and no install script run. tsc is a native binary per platform:
    # the lock has those of both the image is built for.
    lint = REPO / "tests" / "eslint"
    assert "COPY tests/eslint/package.json tests/eslint/package-lock.json /opt/zonewiki-lint/" in TOOLS
    assert "cd /opt/zonewiki-lint && npm ci --ignore-scripts" in TOOLS
    assert IMAGE_ESLINT.startswith("/opt/zonewiki-lint/") and IMAGE_TSC.startswith("/opt/zonewiki-lint/")
    wanted = json.loads((lint / "package.json").read_text(encoding="utf-8"))["devDependencies"]
    assert list(wanted) == ["eslint", "typescript"]
    packages = json.loads((lint / "package-lock.json").read_text(encoding="utf-8"))["packages"]
    for name, version in wanted.items():
        assert re.fullmatch(r"\d+\.\d+\.\d+", version), name
        assert packages[f"node_modules/{name}"]["version"] == version
    for arch in ("x64", "arm64"):
        assert f"node_modules/@typescript/typescript-linux-{arch}" in packages
    for name, package in packages.items():
        if name:   # "" is this folder itself
            assert package["integrity"].startswith("sha512-"), name
            assert package["resolved"].startswith("https://registry.npmjs.org/"), name


def test_the_tools_images_git_is_the_ppas_checked_and_new_enough():
    # git from the git-core PPA, unpinned (docs/spec/security.md): apt trusts
    # it only through the key kept in the repo, checked against its
    # fingerprint first; and the build fails on a git older than 2.55, whose
    # config-based hooks the Go tests turn off (on an older git they skip).
    fpr = args(TOOLS)["GIT_PPA_FINGERPRINT"]
    assert re.fullmatch(r"[0-9A-F]{40}", fpr)
    key = (REPO / "git-core-ppa.asc").read_text(encoding="utf-8")
    assert key.startswith("-----BEGIN PGP PUBLIC KEY BLOCK-----")
    assert "COPY git-core-ppa.asc /tmp/git-core.asc" in TOOLS
    assert 'if [ "$got" != "$GIT_PPA_FINGERPRINT" ]; then' in TOOLS
    assert "Signed-By: /etc/apt/keyrings/git-core.gpg" in TOOLS
    assert TOOLS.index('"$GIT_PPA_FINGERPRINT" ]') < TOOLS.index("gpg --dearmor") < TOOLS.index("install -y --no-install-recommends git")
    assert 'dpkg --compare-versions "$v" ge 2.55' in TOOLS
    assert "/pks/lookup" not in TOOLS   # the key isn't fetched at build time
