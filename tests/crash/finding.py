"""What an oracle found, in tests/crash/oracles.py or tests/crash/spaces.py."""

from dataclasses import dataclass


@dataclass
class Finding:
    oracle: str
    op: str         # the kind of operation whose promise broke
    lost: str       # what kind of thing is lost, and how
    said: str

    def key(self) -> str:
        return f"{self.oracle} | {self.op} | {self.lost}"
