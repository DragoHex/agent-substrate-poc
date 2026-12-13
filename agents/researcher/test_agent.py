import tempfile
import unittest
from pathlib import Path

from agent import dry_run_package, write_source_package


class ResearcherTest(unittest.TestCase):
    def test_multi_file_source_package(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "research-package"
            raw = dry_run_package("Agent Sandboxing", "Compare gVisor and microVMs")
            files = write_source_package(raw, out, "Agent Sandboxing")
            names = sorted(p.name for p in files)
            self.assertEqual(
                names,
                [
                    "00-index.md",
                    "01-core-concepts.md",
                    "02-evidence-and-benchmarks.md",
                    "03-sources.md",
                ],
            )
            self.assertIn("Agent Sandboxing", (out / "00-index.md").read_text())


if __name__ == "__main__":
    unittest.main()
