"""Faults put into Zonewiki on purpose, to see that the hunt finds them: each a
small replacement in one file, built with go build -overlay, so the checkout
stays as it is. One whose old text isn't there exactly once is an error, so none
rots unseen."""

import json
import subprocess
from dataclasses import dataclass
from pathlib import Path

from tests.crash.trace import HarnessError
from tests.goserver import REPO

LIMIT = 10 * 60     # seconds to find one


@dataclass(frozen=True)
class Plant:
    what: str
    file: str
    old: str
    new: str
    # An oracle and the beginning of what it says is lost, as only this fault
    # makes it: any oracle's finding could be one of Zonewiki's own.
    finds: tuple[tuple[str, str], ...]

    def names(self, key: str) -> bool:
        """Whether a finding's key is of this fault."""
        oracle, _, lost = key.split(" | ", 2)
        return any(oracle == its and lost.startswith(begins) for its, begins in self.finds)


PLANTS = {
    "P1": Plant("a text isn't synced before its rename", "go/internal/atomicfile/batch.go",
                "if err == nil && synced {\n\t\terr = SyncFile(tmp)", "if err == nil && synced && false {\n\t\terr = SyncFile(tmp)",
                (("O1", "page empty"), ("O1", "page cut"), ("O1", "upload other"))),
    "P2": Plant("the write's folders and the note aren't synced", "go/internal/gitstore/commit.go",
                "if err := note.syncWith(root, files, pathsOf(root, rels)); err != nil {", "_ = files\n\tif err := error(nil); err != nil {",
                (("O1", "page old"), ("O1", "page gone"), ("O1", "page back"), ("O1", "upload gone"), ("O1", "task other"))),
    "P3": Plant("a kept text's commit isn't synced before the write over it", "go/internal/gitstore/land.go",
                "err = s.opts.keptSynced(l)", "err = nil",
                (("O2", "draft text committed alone"), ("O2", "safe text committed alone"), ("O2", "place text committed alone"))),
    "P4": Plant("broken histories aren't mended", "go/internal/store/mendhistories.go",
                "_, done, said := r.gitRepo().MendHistory(ctx, limit, savedLandings(lines))", "_, done, said := savedLandings(lines), true, \"\"",
                (("O5", "history broken: the log doesn't say"),)),
    "P5": Plant("saved texts aren't committed at the start", "go/internal/wiki/startup.go",
                "\twk.Store.CommitSaved()\n", "",
                # What the note names is left where nobody read the note. A page or an
                # upload uncommitted has other causes too: a repair that commits the rest.
                (("O6", "noted file uncommitted"),)),
    "P6": Plant("a member list isn't synced", "go/internal/access/spacefile.go",
                "if err := atomicfile.WriteDurable(path, f.Text(), 0o600); err != nil {",
                "if err := atomicfile.WriteOwnerOnly(path, f.Text()); err != nil {",
                (("O3", "a removed member reads again"),)),
    "P7": Plant("a move takes the original away before the new copy is committed", "go/internal/store/sequence.go",
                "\tfor i, p := range parts {\n\t\td, placed, err := st.landNext(", "\tslices.Reverse(parts)\n\tfor i, p := range parts {\n\t\td, placed, err := st.landNext(",
                (("O4", "page in neither space"), ("O4", "task in neither space"), ("O4", "an original gone"), ("live", "wrong before any cut: a killed move:"))),
    # Not the sync of the packs' folder (SyncPacks): that one guards against file
    # systems that forget a synced file's name, which the model hasn't (fsmodel.py).
    "P8": Plant("packs aren't synced before the loose objects go", "go/internal/gitrepo/gitsettings.go",
                '{{"core.fsync", "pack,derived-metadata,-loose-object,-reference"}}', '{{"core.fsync", "-pack,derived-metadata,-loose-object,-reference"}}',
                (("O5", "history broken: the pack "), ("O5", "a whole history left as broken: the pack "))),
    # Not by a removed member who clones: P6 makes that finding too.
    "P9": Plant("a clone asks nobody whether they read the space", "go/internal/access/clone.go",
                "!ac.Finds(p, user) || !ac.storeListed(key) {\n\t\treturn CloneAnswer{}\n\t}\n\tif !ac.SeesTasksAt(user, p) {",
                "!ac.storeListed(key) {\n\t\treturn CloneAnswer{}\n\t}\n\tif _ = p; false {",
                (("O3", "one whose private space it isn't reads again: a history is cloned"), ("O3", "one who was never a member reads again: a history is cloned"))),
}


def overlay(plant: Plant, work: Path) -> Path:
    """The overlay file go build takes."""
    source = REPO / plant.file
    text = source.read_text(encoding="utf-8")
    if (n := text.count(plant.old)) != 1:
        raise HarnessError(f"the plant's place is {n} times in {plant.file}, not once: {plant.old!r}")
    changed = work / Path(plant.file).name
    changed.write_text(text.replace(plant.old, plant.new), encoding="utf-8")
    out = work / "overlay.json"
    out.write_text(json.dumps({"Replace": {str(source): str(changed)}}))
    return out


def build(plant: Plant, work: Path) -> Path:
    r = subprocess.run(["go", "build", "-overlay", str(overlay(plant, work)), "-o", str(work / "zonewiki"), "."],
                       cwd=REPO / "go", capture_output=True, text=True, timeout=1200)
    if r.returncode:
        raise HarnessError(f"the plant doesn't build: {r.stderr[:2000]}")
    return work / "zonewiki"
