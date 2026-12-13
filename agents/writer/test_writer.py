import tempfile
import unittest
from pathlib import Path

from run_writer import build_extracted_source, parse_rpc_delta


class WriterTest(unittest.TestCase):
    def test_vendored_skills_present(self):
        skills = Path(__file__).parent / ".pi" / "skills"
        self.assertTrue((skills / "generate-teaching-article" / "SKILL.md").exists())
        self.assertTrue((skills / "generate-substack-article" / "SKILL.md").exists())
        self.assertTrue((skills / "review-article" / "SKILL.md").exists())
        self.assertTrue((Path(__file__).parent / "AGENTS.md").exists())

    def test_build_extracted_source_and_rpc_parser(self):
        with tempfile.TemporaryDirectory() as tmp:
            src = Path(tmp) / "research-package"
            src.mkdir()
            (src / "00-index.md").write_text("# Index\nSummary.", encoding="utf-8")
            (src / "01-core.md").write_text("# Core\nDetails.", encoding="utf-8")
            out = Path(tmp) / "output"
            extracted = build_extracted_source(src, out)
            content = extracted.read_text(encoding="utf-8")
            self.assertIn("<!-- SOURCE: 00-index.md -->", content)
            self.assertIn("<!-- SOURCE: 01-core.md -->", content)

        text, done = parse_rpc_delta(
            '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"hello"}}'
        )
        self.assertEqual(text, "hello")
        self.assertFalse(done)
        _, done2 = parse_rpc_delta('{"type":"agent_end"}')
        self.assertTrue(done2)


if __name__ == "__main__":
    unittest.main()
