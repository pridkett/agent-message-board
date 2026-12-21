"""Summarize paired, reviewer-coded coordination observations. Standard library only."""

import csv
import json
import sys
from collections import Counter

SCENARIOS = ("overlap", "correction", "handoff", "quiet")
ARMS = ("baseline", "brief")
FLAGS = ("contact", "early_read", "changed", "missed", "identity_error")
COUNTS = ("calls", "characters", "redundant_posts")
HEADER = ("scenario", "pair", "arm", *FLAGS, *COUNTS, "answer_seconds", "source", "action")


def score(stream):
    reader = csv.DictReader(stream)
    if reader.fieldnames != list(HEADER):
        raise ValueError("Expected columns " + ",".join(HEADER))
    pairs = {}
    for line, row in enumerate(reader, 2):
        if None in row or None in row.values():
            raise ValueError(f"Row {line} has the wrong number of columns")
        scenario, pair, arm = (row[k].strip() for k in HEADER[:3])
        if scenario not in SCENARIOS or not pair or arm not in ARMS:
            raise ValueError(f"Row {line} needs a scenario, pair ID and arm")
        group = pairs.setdefault((scenario, pair), {})
        if arm in group:
            raise ValueError(f"Row {line} duplicates an observation")
        metrics = Counter(runs=1, opportunities=int(scenario != "quiet"))
        for key in (*FLAGS, *COUNTS):
            value = row[key]
            if not value.isdecimal() or (key in FLAGS and value not in ("0", "1")):
                raise ValueError(f"Row {line} has an invalid {key}")
            metrics[key] = int(value)
        if metrics["changed"] and not (
            metrics["opportunities"] and metrics["contact"]
            and row["source"].strip() and row["action"].strip()
        ):
            raise ValueError(f"Row {line} needs an opportunity, contact, source and verified action")
        if row["answer_seconds"]:
            if not metrics["contact"] or not row["answer_seconds"].isdecimal():
                raise ValueError(f"Row {line} has invalid answer time or no contact")
            metrics.update(answers=1, answer_seconds=int(row["answer_seconds"]))
        group[arm] = metrics

    if not pairs or any(len(group) != 2 for group in pairs.values()):
        raise ValueError("Supply both arms for every pair")
    totals = {arm: Counter() for arm in ARMS}
    counts = Counter()
    wins = Counter(baseline=0, brief=0, tie=0)
    for (scenario, _), group in pairs.items():
        counts[scenario] += 1
        for arm in ARMS:
            totals[arm].update(group[arm])
        if scenario != "quiet":
            delta = group["brief"]["changed"] - group["baseline"]["changed"]
            wins[{0: "tie", 1: "brief", -1: "baseline"}[delta]] += 1
    return {
        "pairs": dict(counts),
        "three_pairs_each": all(counts[s] >= 3 for s in SCENARIOS),
        "verified_action_wins": dict(wins),
        "totals": totals,
    }


if __name__ == "__main__":
    try:
        print(json.dumps(score(sys.stdin), indent=2))
    except ValueError as exc:
        sys.exit(str(exc))
