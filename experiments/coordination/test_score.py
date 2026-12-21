import io
import json
import unittest

from score import HEADER, score


class ScoreTests(unittest.TestCase):
    def setUp(self):
        self.base = ",".join(HEADER) + "\noverlap,1,baseline,1,0,0,0,0,4,50,1,,,\n"
        self.brief = "overlap,1,brief,1,1,1,0,0,3,25,0,8,private-id,verified-scope-change\n"

    def test_pair(self):
        result = score(io.StringIO(self.base + self.brief))
        self.assertEqual(result["verified_action_wins"]["brief"], 1)
        self.assertFalse(result["three_pairs_each"])
        self.assertNotIn("private-id", json.dumps(result))

    def test_rejects_bad_evidence_and_pairs(self):
        for rows in (self.base, self.base + self.brief * 2,
                     self.base + self.brief.replace("private-id", ""),
                     (self.base + self.brief).replace("overlap", "quiet")):
            with self.assertRaises(ValueError):
                score(io.StringIO(rows))
