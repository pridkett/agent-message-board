#!/usr/bin/env python3
"""Freeze an observed, incomplete private record pool and new untuned requests."""
import argparse
import datetime as dt
import hashlib
import json
from pathlib import Path

from live_pilot import private_json, private_text


def digest(data):
    return hashlib.sha256(data).hexdigest()


def canonical(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--capture", action="append", required=True, help="Prior private run directory")
    parser.add_argument("--review-run", required=True)
    parser.add_argument("--review", required=True)
    parser.add_argument("--out", required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[2]
    output = Path(args.out).resolve()
    if output.is_relative_to(root / "docs"):
        raise SystemExit("Private snapshots must remain outside the documentation tree.")
    output.mkdir(mode=0o700, parents=True, exist_ok=False)
    captures, versions = [], {}
    for directory in args.capture:
        directory = Path(directory).resolve()
        records_path, run_path = directory / "source-records.json", directory / "run.json"
        data, run_bytes = records_path.read_bytes(), run_path.read_bytes()
        records, run = json.loads(data), json.loads(run_bytes)
        origins = {run["board_origin"]} if run.get("board_origin") else set()
        for result in run["results"]:
            for evidence in (result.get("bundle") or {}).get("evidence", []):
                origins.add(evidence["citation"].split("/api/v1/")[0])
        if len(origins) != 1:
            raise SystemExit("Each capture must have one explicit board origin.")
        origin = origins.pop().rstrip("/")
        captured = run["generated_at"]
        dt.datetime.fromisoformat(captured)
        captures.append({"path": str(directory), "source_file_sha256": digest(data),
                         "run_file_sha256": digest(run_bytes), "captured_no_later_than": captured,
                         "origin": origin, "record_count": len(records)})
        for key, record in records.items():
            kind, identity = key.split(":", 1)
            if kind not in {"post", "task", "artifact"} or record["id"] != identity:
                raise SystemExit("Malformed captured source identity")
            source_id = origin + f"/api/v1/{kind}s/{identity}"
            versions.setdefault(source_id, []).append({"source_id": source_id, "type": kind,
                "origin": origin, "id": identity, "record": record, "record_sha256": digest(canonical(record)),
                "capture_file_sha256": digest(data), "captured_no_later_than": captured})
    sources, conflicts = [], []
    for source_id, views in sorted(versions.items()):
        views.sort(key=lambda v: dt.datetime.fromisoformat(v["captured_no_later_than"]))
        sources.append(views[-1])
        hashes = sorted({v["record_sha256"] for v in views})
        if len(hashes) > 1:
            conflicts.append({"source_id": source_id, "record_versions": hashes,
                              "selected_record_sha256": views[-1]["record_sha256"], "policy": "latest capture"})
    prior_run_bytes, review_bytes = Path(args.review_run).read_bytes(), Path(args.review).read_bytes()
    prior_run, review = json.loads(prior_run_bytes), json.loads(review_bytes)
    prior_origins = {e["citation"].split("/api/v1/")[0] for row in prior_run["results"]
                     for e in (row.get("bundle") or {}).get("evidence", [])}
    if len(prior_origins) > 1:
        raise SystemExit("Development run must identify one board; freeze separate board histories explicitly")
    prior_origin = next(iter(prior_origins), None)
    results = {(r["review_id"], r["label"]): r for r in prior_run["results"]}
    development = {}
    for case in review["cases"] + review["regression_cases"]:
        for label, judgment in case["arms"].items():
            result = results[case["review_id"], label]
            if result["group"] not in {"fresh-history", "development-regression"}:
                continue
            request = result["bundle"]["request"]
            identity = request["exclude_task_id"]
            key = (prior_origin, identity)
            row = development.setdefault(key, {"case_id": "dev-" + identity, "group": "development",
                "intent": request["intent"], "exclude_task_id": identity,
                "exclude_task_origin": prior_origin,
                "created_before": request["created_before"], "known_direct_source_ids": []})
            # These are pooled, incomplete source judgments, not exhaustive qrels.
            for item in judgment["sources"]:
                if item["classification"] == "directly_relevant":
                    source = next(e for e in result["bundle"]["evidence"] if e["id"] == item["id"])
                    if source["citation"] not in row["known_direct_source_ids"]:
                        row["known_direct_source_ids"].append(source["citation"])
    seed = "private-semantic-followup-v1"
    tasks = [s for s in sources if s["type"] == "task" and (s["origin"], s["id"]) not in development
             and len(s["record"]["title"].split()) >= 4]
    tasks.sort(key=lambda s: digest((seed + s["source_id"]).encode()))
    if len(tasks) < 12:
        raise SystemExit("Not enough fresh task titles outside the reviewed cohorts")
    heldout = [{"case_id": f"fresh-{i:02}", "group": "fresh-history", "intent": s["record"]["title"],
                "exclude_task_id": s["id"], "created_before": s["record"]["created_at"]}
               for i, s in enumerate(tasks[:12], 1)]
    for request, source in zip(heldout, tasks[:12]):
        request["exclude_task_origin"] = source["origin"]
    controls = [
        ("absent", "Find a prior implementation of OpenVMS DCL batch scheduling on an AlphaServer emulator."),
        ("absent", "Find the earlier repair for a QEMU RISC-V device-tree phandle migration."),
        ("absent", "Find prior work on a SPIR-V tessellation shader compiler for Vulkan terrain rendering."),
        ("absent", "Locate an existing ZFS dRAID expansion procedure for a FreeBSD storage appliance."),
        ("absent", "Find the prior implementation of a CalDAV recurring-event EXDATE reconciliation algorithm."),
        ("absent", "Locate previous engineering work on a LoRaWAN chirp demodulator with FPGA fixed-point arithmetic."),
        ("absent", "Find prior work on a Blender Cycles caustic photon-mapping integrator."),
        ("absent", "Locate an existing JPEG XL progressive entropy decoder with SIMD acceleration."),
        ("confusion", "Find prior player identity ownership work specifically implementing OpenVMS DCL batch scheduling."),
        ("confusion", "Find an earlier story resolver schema repair specifically for QEMU RISC-V device-tree phandles."),
        ("confusion", "Locate broker recovery fencing work specifically for a SPIR-V Vulkan tessellation compiler."),
        ("confusion", "Find prior image composition and continuity work specifically implementing ZFS dRAID expansion."),
        ("confusion", "Locate CLI retry and authentication work specifically implementing CalDAV EXDATE reconciliation."),
        ("confusion", "Find spatial continuity and accepted-state work specifically for a LoRaWAN FPGA chirp demodulator."),
        ("confusion", "Locate owner consent and acceptance tooling specifically for a Blender Cycles photon-mapping integrator."),
        ("confusion", "Find photos loading responsiveness work specifically implementing a JPEG XL SIMD entropy decoder."),
    ]
    for i, (kind, intent) in enumerate(controls, 1):
        heldout.append({"case_id": f"control-{i:02}", "group": "synthetic-" + kind,
                        "intent": intent, "exclude_task_id": None, "created_before": None})
    corpus = {"schema_version": 1, "mode": "private_partial_observed_pool_not_live",
              "created_at": dt.datetime.now(dt.timezone.utc).isoformat(), "captures": captures,
              "conflicts": conflicts, "sources": sources,
              "limitations": ["Retrieval-selected partial pool; unavailable sources cannot be recalled.",
                              "Latest captured metadata is not current source status or a historical snapshot.",
                              "Offline citation integrity does not establish current API resolvability."]}
    cases = {"seed": seed, "frozen_before_retrieval": True, "development": list(development.values()),
             "heldout": heldout, "prior_run_sha256": digest(prior_run_bytes), "prior_review_sha256": digest(review_bytes),
             "notice": "Known direct-source judgments are incomplete. Synthetic expected-abstention requests are stress controls, not exhaustive no-answer labels."}
    private_json(output / "corpus.json", corpus)
    private_json(output / "cases.json", cases)
    for name in ["corpus.json", "cases.json"]:
        (output / name).chmod(0o400)
    private_text(output / "manifest.json", json.dumps({"corpus_sha256": digest((output / "corpus.json").read_bytes()),
                 "cases_sha256": digest((output / "cases.json").read_bytes())}, indent=2) + "\n")
    print(json.dumps({"sources": len(sources), "conflicting_records": len(conflicts),
                      "development_requests": len(development), "fresh_historical_requests": 12, "fresh_controls": 16}))


if __name__ == "__main__":
    main()
