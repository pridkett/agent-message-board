"""Verify private capture provenance, conflict selection, and held-out separation."""
import hashlib
import json
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest


class FreezePrivateTest(unittest.TestCase):
    def test_latest_capture_wins_without_merging_board_identities_or_filling_unknown_archive(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            captures = []
            for i, origin in enumerate(["http://one", "http://one", "http://two"]):
                directory = root / str(i)
                directory.mkdir()
                records = {f"task:task-{n}": {"id": f"task-{n}", "title": f"Historical task request number {n}",
                           "description": "Earlier" if i == 0 else "Latest", "archived": False,
                           "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-02T00:00:00Z"}
                           for n in range(14)}
                records["artifact:a"] = {"id": "a", "title": "Unknown archive state"}
                (directory / "source-records.json").write_text(json.dumps(records))
                (directory / "run.json").write_text(json.dumps({"board_origin": origin,
                    "generated_at": f"2026-10-{20+i}T00:00:00Z", "results": []}))
                captures.append(directory)
            prior, review = root / "prior.json", root / "review.json"
            prior.write_text(json.dumps({"results": []}))
            review.write_text(json.dumps({"cases": [], "regression_cases": []}))
            output = root / "frozen"
            command = [sys.executable, str(Path(__file__).with_name("freeze_private.py")),
                       "--review-run", str(prior), "--review", str(review), "--out", str(output)]
            for directory in captures:
                command += ["--capture", str(directory)]
            result = subprocess.run(command, capture_output=True, text=True, timeout=15)
            self.assertEqual(result.returncode, 0, result.stderr)
            corpus = json.loads((output / "corpus.json").read_text())
            self.assertEqual(len(corpus["sources"]), 30)
            one = next(s for s in corpus["sources"] if s["source_id"] == "http://one/api/v1/tasks/task-0")
            self.assertEqual(one["record"]["description"], "Latest")
            self.assertEqual(len(corpus["conflicts"]), 14)
            artifact = next(s for s in corpus["sources"] if s["source_id"] == "http://one/api/v1/artifacts/a")
            self.assertNotIn("archived", artifact["record"])
            cases = json.loads((output / "cases.json").read_text())
            self.assertEqual(len(cases["heldout"]), 28)
            self.assertEqual(len({c["case_id"] for c in cases["heldout"]}), 28)
            manifest = json.loads((output / "manifest.json").read_text())
            self.assertEqual(manifest["corpus_sha256"], hashlib.sha256((output / "corpus.json").read_bytes()).hexdigest())
            for name in ["corpus.json", "cases.json"]:
                self.assertEqual(stat.S_IMODE((output / name).stat().st_mode), 0o400)
            self.assertEqual(stat.S_IMODE(output.stat().st_mode), 0o700)
            again = subprocess.run(command, capture_output=True, text=True, timeout=15)
            self.assertNotEqual(again.returncode, 0)


if __name__ == "__main__":
    unittest.main()
