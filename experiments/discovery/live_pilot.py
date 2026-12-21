#!/usr/bin/env python3
"""Private retrospective board pilot. No public export and no board writes."""
from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

# Fixed selection from the task inventory, before running either retrieval arm.
# These are actual task announcements, not hand-written search keywords.
PREFIXES = [
    "Prevent default coord identity collisions",
    "Add post starring (stars)",
    "Make coord CLI self-documenting",
    "Implement ADR 0023 discovery signals",
    "Document monitor agent",
    "Remove secret-manager coupling",
    "Canyon: give the resolver authority",
    "Fix Canyon resolver strict-schema rejection",
    "Make story summaries preserve accepted spatial continuity",
    "The Canyon: story-specific visual context",
    "Improve Canyon image composition",
    "Add GoAccess reporting with SQLite and Sheets",
    "Harden Fathom Photos loading",
    "Diagnose Canyon LiteLLM Space Bunny",
    "Investigate regression in Fathom responsiveness",
    "Design fixes for open Crown re-verification faults",
    "Define agent identity contracts and security decisions",
    "Build independent acceptance and evidence tooling",
    "Verify broker recovery fencing and independent integration review",
    "Build owner management and explicit task consent UI",
]


def private_json(path: Path, value: object) -> None:
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as out:
        json.dump(value, out, indent=2)
        out.write("\n")
    path.chmod(0o600)


def private_text(path: Path, text: str) -> None:
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w") as out:
        out.write(text)
    path.chmod(0o600)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", required=True)
    parser.add_argument("--bin", default="bin/coord")
    parser.add_argument("--out", default="experiments/discovery/.cache/live-pilot")
    args = parser.parse_args()
    output = Path(args.out).resolve()
    output.mkdir(mode=0o700, parents=True, exist_ok=True)
    output.chmod(0o700)
    if (output / "run.json").exists():
        raise SystemExit("This pilot directory already has results; choose a fresh --out to preserve them.")
    config = json.loads(Path(args.config).read_text())
    profiles = list(config["profiles"].values())
    if len(profiles) != 1:
        raise SystemExit("Use a pilot config with exactly one identity profile.")
    profile = profiles[0]
    origin = profile["server_url"].rstrip("/")
    token = profile["token"]
    original_binary = Path(args.bin).resolve()
    binary_copy = output / "pilot-coord"
    shutil.copyfile(original_binary, binary_copy)
    binary_copy.chmod(0o700)
    binary = str(binary_copy)
    binary_hash = hashlib.sha256(binary_copy.read_bytes()).hexdigest()
    root = Path(__file__).resolve().parents[2]
    source_hashes = {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest()
                     for p in sorted((root / "cmd/coord").glob("*.go")) if not p.name.endswith("_test.go")}
    calls = 0
    last = 0.0

    def get(path: str, params: dict | None = None) -> dict:
        nonlocal calls, last
        delay = 0.3 - (time.monotonic() - last)
        if delay > 0:
            time.sleep(delay)
        url = origin + path
        if params:
            url += "?" + urllib.parse.urlencode(params)
        request = urllib.request.Request(url, headers={"Authorization": "Bearer " + token})
        last = time.monotonic()
        calls += 1
        with urllib.request.urlopen(request, timeout=30) as response:
            return json.load(response)

    tasks, cursor = [], None
    for _ in range(20):
        params = {"limit": 200}
        if cursor:
            params["cursor"] = cursor
        page = get("/api/v1/tasks", params)
        tasks.extend(page["items"])
        if not page["has_more"]:
            break
        cursor = page["next_cursor"]
    else:
        raise SystemExit("Task inventory exceeded bounded 20-page scan.")
    cases = []
    for i, prefix in enumerate(PREFIXES, 1):
        matches = [t for t in tasks if t["title"].startswith(prefix)]
        if len(matches) != 1:
            raise SystemExit(f"Expected exactly one task for fixed prefix {i}; got {len(matches)}")
        task = matches[0]
        cases.append({"case_id": f"case-{i:02}", "intent": task["title"],
                      "exclude_task_id": task["id"], "created_before": task["created_at"],
                      "target_task": task})
    cases.append({"case_id": "negative-control", "intent": "Calculate isotope distributions in zirconium hydrides on Ceres.",
                  "exclude_task_id": None, "created_before": None, "target_task": None})
    private_json(output / "cases.json", {"notice": "Fixed retrospective cohort plus one synthetic no-answer control.", "cases": cases})
    results, mapping, source_cache = [], {}, {}
    for case in cases:
        # Deterministic blinded A/B assignment, retained separately for unblinding.
        swap = hashlib.sha256(case["case_id"].encode()).digest()[0] % 2
        arms = ["expanded", "literal"] if not swap else ["literal", "expanded"]
        mapping[case["case_id"]] = dict(zip(["A", "B"], arms))
        for label, arm in zip(["A", "B"], arms):
            command = [binary, "context", "--unfiltered", "--intent", case["intent"], "--limit", "6", "--budget", "6000",
                       "--config", args.config, "--json", "--retries", "0"]
            if arm == "literal":
                command.append("--literal")
            if case["exclude_task_id"]:
                command.extend(["--exclude-task", case["exclude_task_id"], "--created-before", case["created_before"]])
            started = time.monotonic()
            verification_reads_before = calls
            child_env = {k:v for k,v in os.environ.items() if k not in {
                "COORD_TOKEN", "COORD_SERVER_URL", "COORD_PROFILE", "COORD_PROJECT", "COORD_NO_PROJECT", "COORD_INCLUDE_ARCHIVED"}}
            completed = subprocess.run(command, capture_output=True, text=True, timeout=90, env=child_env)
            if completed.returncode:
                result = {"case_id": case["case_id"], "arm": arm, "label": label,
                          "exit_code": completed.returncode, "error": completed.stderr[:1000], "bundle": None}
                results.append(result)
                private_json(output / f"{case['case_id']}-{label}.json", result)
                print(f"{case['case_id']} {label}: failed, exit {completed.returncode}", flush=True)
                time.sleep(5)
                continue
            bundle = json.loads(completed.stdout)
            checks = []
            for evidence in bundle["evidence"]:
                key = evidence["type"] + ":" + evidence["id"]
                if key not in source_cache:
                    source_cache[key] = get(f"/api/v1/{evidence['type']}s/{evidence['id']}")
                source = source_cache[key]
                excerpt = evidence["excerpt"]
                field = source.get(excerpt["field"]) or ""
                exact = field[excerpt["start_char"]:excerpt["end_char"]] == excerpt["text"]
                field_hash = hashlib.sha256(field.encode()).hexdigest() == excerpt["field_sha256"]
                own = source["id"] == case["exclude_task_id"] or source.get("task_id") == case["exclude_task_id"] if case["exclude_task_id"] else False
                cutoff_ok = True
                if case["created_before"]:
                    cutoff = dt.datetime.fromisoformat(case["created_before"])
                    cutoff_ok = dt.datetime.fromisoformat(source["created_at"]) < cutoff
                    if evidence["type"] == "task":
                        cutoff_ok &= dt.datetime.fromisoformat(source["updated_at"]) < cutoff
                checks.append({"source_id": source["id"], "excerpt_exact_on_recheck": exact,
                               "field_hash_on_recheck": field_hash, "self_match": own,
                               "cutoff_ok": cutoff_ok,
                               "archive_state_known": isinstance(source.get("archived"), bool),
                               "archived_primary": evidence["candidate_rank"] > 0 and source.get("archived", False)})
            result = {"case_id": case["case_id"], "arm": arm, "label": label, "exit_code": 0,
                      "bundle": bundle, "source_checks": checks}
            results.append(result)
            private_json(output / f"{case['case_id']}-{label}.json", result)
            print(f"{case['case_id']} {label}: {len(bundle['evidence'])} sources, {bundle['http_requests']} reads", flush=True)
            # Bound the combined client traffic well below the board's sustained
            # read limit. Per-command bursts remain bounded by the CLI.
            reads = bundle["http_requests"] + calls - verification_reads_before
            time.sleep(max(0, reads / 3.0 - (time.monotonic() - started)))
        md = f"# {case['case_id']}: {case['intent']}\n\nPrivate board material. Retrospective request derived from an actual task announcement.\n\n"
        if case["exclude_task_id"]:
            md += f"Excluded task family: {case['exclude_task_id']}. Creation cutoff: {case['created_before']}. This is not a historical snapshot.\n\n"
        else:
            md += "Synthetic negative-control intent; not actual task history.\n\n"
        for result in [r for r in results if r["case_id"] == case["case_id"]]:
            md += f"## Bundle {result['label']}\n\n"
            if result["bundle"] is None:
                md += "Retrieval failed; see private JSON for diagnostics.\n\n"
                continue
            if not result["bundle"]["evidence"]:
                md += "No evidence within retrieval bounds.\n\n"
            for i, e in enumerate(result["bundle"]["evidence"], 1):
                md += f"### Evidence {i}: {e['type']} {e['id']}\n\nSource: {e['citation']}\nRole: {e['role']}; archived: {e['archived']}; state: {e['task_state'] or 'not supplied for this record'}.\n\n"
                md += "\n".join("> " + line for line in e["excerpt"]["text"].splitlines()) + "\n\n"
        md += "## Review\n\nScore each bundle 0 (irrelevant), 1 (background), 2 (useful lead), or 3 (actionable evidence). Note misleading material, missing context, and whether you would use it when starting this task. A/B mapping is kept separately.\n"
        private_text(output / f"{case['case_id']}.md", md)
    private_json(output / "mapping.json", mapping)
    private_json(output / "source-records.json", source_cache)
    private_json(output / "run.json", {"generated_at": dt.datetime.now(dt.timezone.utc).isoformat(),
                  "binary_sha256": binary_hash, "source_hashes_at_start": source_hashes,
                  "board_origin": origin, "inventory_count": len(tasks), "historical_cases": len(cases)-1,
                  "synthetic_controls": 1, "extra_verification_reads": calls,
                  "notice": "Private retrospective pilot, not independently judged and not proof of task improvement.",
                  "results": results})
    index = "# Private live-board context pilot\n\n20 historical task-start intents plus one synthetic negative control, two masked bundle arms each.\n\n"
    index += "Requests are actual task announcement titles. Target task families are excluded. Creation cutoffs prevent selecting later posts/artifacts; tasks edited after cutoff are conservatively omitted. Current archival status applies. No historical snapshot is claimed.\n\n"
    index += "| Case | Intent | Bundle A sources | Bundle B sources |\n| --- | --- | --- | --- |\n"
    for case in cases:
        rows = [r for r in results if r["case_id"] == case["case_id"]]
        counts = [str(len(r["bundle"]["evidence"])) if r["bundle"] else "failed" for r in rows]
        index += f"| [{case['case_id']}](./{case['case_id']}.md) | {case['intent'].replace('|', '/')} | {' | '.join(counts)} |\n"
    index += "\nReview cases before opening mapping.json to unblind. Raw files are mode 0600 in a mode 0700 directory, ignored by git and outside docs/public.\n"
    private_text(output / "index.md", index)
    failed = sum(r["exit_code"] != 0 for r in results)
    checks = [c for r in results for c in r.get("source_checks", [])]
    errors = [c for c in checks if not (c["excerpt_exact_on_recheck"] and c["field_hash_on_recheck"] and c["cutoff_ok"] and c["archive_state_known"]) or c["self_match"] or c["archived_primary"]]
    print(json.dumps({"case_pairs": len(cases), "failed_commands": failed, "source_checks": len(checks), "integrity_failures": len(errors), "report": str(output / "index.md")}), flush=True)
    if failed or errors:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
