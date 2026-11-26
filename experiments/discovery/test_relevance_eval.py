"""Failure-retention and privacy checks for the standard-library pilot runner."""
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import tempfile
import unittest


class RelevanceEvaluationTest(unittest.TestCase):
    def test_failed_commands_and_partial_json_are_not_abstention(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            binary = root / "fake-coord"
            binary.write_text("""#!/usr/bin/env python3
import json, sys
intent = sys.argv[sys.argv.index('--intent') + 1]
if intent == 'truncated':
    print('{"evidence":[')
elif intent == 'failed':
    print('simulated unavailable source', file=sys.stderr)
    sys.exit(3)
else:
    print(json.dumps({'evidence': [], 'http_requests': 0, 'excerpt_chars': 0}))
""")
            binary.chmod(0o700)
            config = root / "config.json"
            config.write_text(json.dumps({"profiles": {"test": {"server_url": "http://127.0.0.1:1", "token": "fake-test-token"}}}))
            manifest = root / "cases.json"
            manifest.write_text(json.dumps({"cases": [
                {"case_id": str(i), "group": "test", "intent": intent, "exclude_task_id": None, "created_before": None}
                for i, intent in enumerate(["empty", "truncated", "failed"])]}))
            output = root / "results"
            command = [sys.executable, str(Path(__file__).with_name("relevance_eval.py")), "--config", str(config),
                       "--manifest", str(manifest), "--bin", str(binary), "--out", str(output)]
            result = subprocess.run(command, capture_output=True, text=True, timeout=30)
            self.assertEqual(result.returncode, 1, result.stderr)
            report = json.loads((output / "run.json").read_text())
            rows = report["results"]
            self.assertEqual(len(rows), 6)
            self.assertEqual(sum(bool(r["exit_code"]) for r in rows), 4)
            for arm in report["summary"]["groups"]["test"].values():
                self.assertEqual(arm["failed"], 2)
                self.assertEqual(arm["nonempty"], 0)
            for path in output.rglob("*"):
                expected = 0o700 if path.is_dir() or path.name == "pilot-coord" else 0o600
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), expected, str(path))
                if path.is_file() and path.name != "pilot-coord":
                    self.assertNotIn("fake-test-token", path.read_text())
            # A rerun cannot silently replace retained failures.
            second = subprocess.run(command, capture_output=True, text=True, timeout=30)
            self.assertNotEqual(second.returncode, 0)


if __name__ == "__main__":
    unittest.main()
