#!/usr/bin/env python3
"""Unmask frozen full-bundle judgments and validate exact review coverage."""
import argparse
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path

from live_pilot import private_json


def summarize(run, review, mapping, diagnostic=False):
    rows = {(row["case_id"], row["mode"]): row for row in run["results"]}
    metrics, labels, seen = defaultdict(Counter), {}, set()
    occurrences = 0
    for case in review["cases"]:
        identity = case["review_id"]
        assert identity not in seen
        seen.add(identity)
        arms = mapping[identity]
        assert set(case["arms"]) == set(arms["arms"])
        for label, judgment in case["arms"].items():
            mode = arms["arms"][label]
            row = rows[(arms["case_id"], mode)]
            assert row["group"] == arms["group"]
            expected = sorted((e["id"], e["source_id"]) for e in row["bundle"]["evidence"])
            observed = sorted((e["id"], e["source_id"]) for e in judgment["sources"])
            assert expected == observed, "Incomplete/mismatched independent source judgments"
            grade = judgment["grade"]
            assert type(grade) is int and grade in range(4)
            labels[(row["case_id"], mode)] = grade
            counts = metrics[row["group"] + " | " + mode]
            counts["cases"] += 1
            counts["useful"] += grade >= 2
            counts["nonempty"] += bool(expected)
            counts["grade_background"] += grade == 1
            counts["no_useful_evidence"] += grade == 0
            classes = []
            for item in judgment["sources"]:
                classification = item["classification"]
                assert classification in {"directly_relevant", "background", "irrelevant"}
                counts["source_" + classification] += 1
                classes.append(classification)
                occurrences += 1
            counts["has_irrelevant_source"] += "irrelevant" in classes
    assert seen == set(mapping)
    comparisons = {}
    historical = [entry["case_id"] for entry in mapping.values() if entry["group"] == "fresh-history"]
    reviewed_modes = {mode for entry in mapping.values() for mode in entry["arms"].values()}
    modes = sorted(reviewed_modes - {"fts"}) if "fts" in reviewed_modes else []
    for mode in modes:
        pairs = [(labels[(case, mode)] >= 2, labels[(case, "fts")] >= 2) for case in historical]
        comparisons[mode + "_vs_fts"] = {"gains": sum(a and not b for a, b in pairs),
                                           "losses": sum(b and not a for a, b in pairs),
                                           "ties": sum(a == b for a, b in pairs)}
    # These judgments are now development data. This diagnostic keeps each bundle
    # unchanged or abstains entirely; it does not infer labels for new excerpts.
    screening = []
    vector_rows = [r for r in run["results"] if r["mode"] == "agentdb" and (r["case_id"], "agentdb") in labels]
    for threshold in ([0.35, 0.40, 0.45, 0.50, 0.55] if diagnostic else []):
        useful, unwanted = 0, 0
        for row in vector_rows:
            top = max((h["score"] for h in row["ranking"]), default=0)
            keep = top >= threshold and bool(row["bundle"]["evidence"])
            if row["group"] == "fresh-history":
                useful += keep and labels[(row["case_id"], "agentdb")] >= 2
            else:
                unwanted += keep
        screening.append({"whole_vector_bundle_min_top_score": threshold,
                          "useful_history_of_12": useful, "unwanted_controls_of_16": unwanted})
    return {"source_occurrences_judged": occurrences, "metrics": metrics,
            "paired_useful_comparison": comparisons, "development_only_threshold_diagnostic": screening,
            "limits": "One agent's judgments on small convenience requests and an incomplete captured pool. Threshold diagnostic reuses reviewed data; no fresh validation or population recall/productivity claim."}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ["run", "review", "mapping", "out"]:
        parser.add_argument("--" + name, required=True)
    parser.add_argument("--development-diagnostic", action="store_true", help="Explicitly reuse prior reviewed data for threshold screening")
    args = parser.parse_args()
    output = Path(args.out).resolve()
    if output.is_relative_to(Path(__file__).resolve().parents[2] / "docs") or output.exists():
        raise SystemExit("Use a fresh private output outside docs")
    raw = [Path(path).read_bytes() for path in [args.run, args.review, args.mapping]]
    result = summarize(*(json.loads(value) for value in raw), diagnostic=args.development_diagnostic)
    result["input_sha256"] = dict(zip(["run", "review", "mapping"], [hashlib.sha256(value).hexdigest() for value in raw]))
    output.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    private_json(output, result)
    print(json.dumps({"reviewed_sources": result["source_occurrences_judged"], "paired_comparison": result["paired_useful_comparison"],
                      "development_diagnostic": result["development_only_threshold_diagnostic"]}))


if __name__ == "__main__":
    main()
