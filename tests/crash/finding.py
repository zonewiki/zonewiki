"""What an oracle found, in tests/crash/oracles.py or tests/crash/spaces.py."""

import re
from dataclasses import dataclass
from pathlib import Path


@dataclass
class Finding:
    oracle: str
    op: str         # the kind of operation whose promise broke
    lost: str       # what kind of thing is lost, and how
    said: str

    def key(self) -> str:
        return f"{self.oracle} | {self.op} | {self.lost}"


def folded(said: str, folder: Path) -> str:
    """A reason of the server's log without what differs each time, so that one
    cause is one key: the ids, the folder's path, a repack's process."""
    said = said.replace(f"{folder}/", "").replace(str(folder), "it")
    return re.sub(r"\.tmp-\d+-", ".tmp-N-", re.sub(r"[0-9a-f]{40,64}", "N", said))
