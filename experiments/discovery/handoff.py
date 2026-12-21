#!/usr/bin/env python3
"""Experimental local handoff of selected cached evidence; no network or execution."""
import argparse
import datetime as dt
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
from urllib.parse import urlsplit
import uuid

FORMAT = "coord.context-handoff.experimental.v1"
LIVE_FORMAT = "coord.context-handoff.experimental.v2"
MAX_BYTES = 2 * 1024 * 1024
FIELDS = {"source_id", "type", "id", "title", "author_agent_id", "project_id", "task_id",
          "task_state", "archived", "archive_state_known", "created_at", "updated_at", "citation",
          "role", "captured_no_later_than", "record_sha256", "excerpt"}
STATE = {"completed_actions", "open_questions", "next_steps", "environment_assumptions"}
PAYLOAD = {"format", "exported_at", "exporter", "intent", "source_mode", "work_state", "evidence"}
CONTEXT = {"bundle_schema_version", "source_bundle_sha256", "generated_at", "queries", "query_strategy",
           "warnings", "request_bounds", "selection", "source_observed_at"}
BOUNDS = {"project_id", "exclude_task_id", "created_before", "literal", "unfiltered", "limit", "excerpt_char_budget"}
SELECTION = {"policy", "intent_terms", "minimum_matched_terms", "minimum_term_coverage", "examined_candidates",
             "rejected_candidates", "calibrated"}
CONTEXT_EXTRA = {"source_fields", "digest_scope", "selection_gate_applied", "purpose"}
EXCERPT = {"field", "text", "start_char", "end_char", "field_sha256"}
DIGEST_SCOPE = "SHA-256: payload/records use UTF-8 Python JSON with sorted object keys, compact separators and literal Unicode (not a cross-language JCS claim); field hashes cover complete UTF-8 source fields. Digests are not signatures or verified authority."


def local_origins(evidence):
    result = set()
    for item in evidence:
        parsed = urlsplit(item["citation"])
        host = parsed.hostname or ""
        local = host.lower() == "localhost" or host.lower().endswith(".localhost")
        try:
            address = ipaddress.ip_address(host)
            local = local or address.is_loopback or address.is_unspecified
        except ValueError:
            pass
        if local:
            result.add(parsed.scheme + "://" + parsed.netloc)
    return sorted(result)


def canonical(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def digest(value):
    return hashlib.sha256(canonical(value)).hexdigest()


def pairs(values):
    result = {}
    for key, value in values:
        if key in result:
            raise ValueError("Duplicate JSON key")
        result[key] = value
    return result


def read_json(path):
    with Path(path).open("rb") as stream:
        raw = stream.read(MAX_BYTES + 1)
    if len(raw) > MAX_BYTES:
        raise ValueError("Handoff input exceeds 2 MiB")
    return json.loads(raw, object_pairs_hook=pairs, parse_constant=lambda _: (_ for _ in ()).throw(ValueError("Non-finite JSON number")))


def require(condition, message):
    if not condition:
        raise ValueError(message)


def text(value, maximum=8000):
    return isinstance(value, str) and 0 < len(value) <= maximum


def validate(payload):
    require(isinstance(payload, dict), "Invalid payload")
    version = payload.get("format")
    require(version in {FORMAT, LIVE_FORMAT}, "Unsupported experimental format")
    require(set(payload) == PAYLOAD | ({"retrieval_context"} if version == LIVE_FORMAT else set()), "Unknown or missing payload fields")
    for field in ["exporter", "intent", "source_mode"]:
        require(text(payload[field]), "Missing bounded text: " + field)
    expected_mode = "private_partial_observed_pool_not_live" if version == FORMAT else "cli_copy_rechecked_against_captured_records_not_current"
    require(payload["source_mode"] == expected_mode, "Source mode/format mismatch")
    require(text(payload["exported_at"], 80), "Missing export timestamp")
    require(dt.datetime.fromisoformat(payload["exported_at"]).utcoffset() is not None, "Export timestamp needs a UTC offset")
    state = payload["work_state"]
    require(isinstance(state, dict) and set(state) == STATE, "Unknown or missing work-state fields; credentials/identity state are unsupported")
    for values in state.values():
        require(isinstance(values, list) and len(values) <= 40 and all(text(v) for v in values), "Work-state lists must contain bounded text")
    evidence = payload["evidence"]
    require(isinstance(evidence, list) and len(evidence) <= 10, "At most ten evidence items")
    seen, chars = set(), 0
    for item in evidence:
        require(isinstance(item, dict) and set(item) == FIELDS, "Unknown or missing evidence fields")
        source = item["source_id"]
        require(text(source, 2000) and source == item["citation"] and source not in seen, "Invalid or duplicate canonical source")
        seen.add(source)
        require(item["type"] in {"post", "task", "artifact"}, "Unsupported source type")
        require(text(item["id"], 36) and str(uuid.UUID(item["id"])) == item["id"], "Invalid canonical UUID")
        for field in ["author_agent_id", "project_id", "task_id"]:
            value = item[field]
            require(value is None or (text(value, 36) and str(uuid.UUID(value)) == value), "Invalid related UUID")
        require(isinstance(item["title"], str) and len(item["title"]) <= 8000, "Invalid source title")
        require(item["task_state"] in {None, "active", "completed", "abandoned"}, "Invalid captured task state")
        for field in ["created_at", "updated_at", "captured_no_later_than"]:
            require(item[field] is None or text(item[field], 80), "Invalid captured timestamp")
            if item[field] is not None:
                require(dt.datetime.fromisoformat(item[field]).utcoffset() is not None, "Captured timestamp needs a UTC offset")
        parsed = urlsplit(source)
        require(parsed.scheme in {"http", "https"} and parsed.netloc and not parsed.username and not parsed.password,
                "Source must have a board origin without credentials")
        require(not parsed.query and not parsed.fragment and parsed.path == f'/api/v1/{item["type"]}s/{item["id"]}', "Source identity/path mismatch")
        archived = item["archived"]
        require(archived is None or isinstance(archived, bool), "Archive state must be boolean or unknown")
        require(type(item["archive_state_known"]) is bool and item["archive_state_known"] == (archived is not None), "Archive-state knowledge mismatch")
        require(text(item["role"], 100), "Invalid evidence role")
        role = item["role"]
        relation = re.fullmatch(r"(?:parent of|task for|origin post for|direct reply to|artifact on post|linked (?:post|artifact) on task) ([0-9a-f-]{36})", role)
        require(role == "retrieved evidence" or relation is not None, "Unsupported evidence role")
        if relation:
            uuid.UUID(relation[1])
        require(item["role"] != "retrieved evidence" or archived is False, "Primary evidence requires known non-archived state")
        for field in ["record_sha256"]:
            require(isinstance(item[field], str) and re.fullmatch(r"[0-9a-f]{64}", item[field]), "Invalid recorded digest")
        excerpt = item["excerpt"]
        require(isinstance(excerpt, dict) and set(excerpt) == EXCERPT, "Invalid excerpt fields")
        allowed = {"post": {"body"}, "task": {"title", "description", "completion_summary"}, "artifact": {"title", "content", "ref"}}
        require(excerpt["field"] in allowed[item["type"]] and text(excerpt["text"], 24000), "Invalid excerpt field/text")
        start, end = excerpt["start_char"], excerpt["end_char"]
        require(type(start) is int and type(end) is int and start >= 0 and end - start == len(excerpt["text"]), "Invalid Unicode excerpt offsets")
        require(isinstance(excerpt["field_sha256"], str) and re.fullmatch(r"[0-9a-f]{64}", excerpt["field_sha256"]), "Invalid source-field digest")
        chars += len(excerpt["text"])
    require(chars <= 24000, "Excerpt budget exceeds 24000 Unicode characters")
    if version == LIVE_FORMAT:
        context = payload["retrieval_context"]
        require(isinstance(context, dict) and CONTEXT <= set(context) and set(context) <= CONTEXT | CONTEXT_EXTRA, "Unknown or missing retrieval disclosures")
        require(context["bundle_schema_version"] == 2, "Unsupported CLI bundle schema")
        require(re.fullmatch(r"[0-9a-f]{64}", context["source_bundle_sha256"]) is not None, "Invalid bundle hash")
        require(text(context["generated_at"], 80) and dt.datetime.fromisoformat(context["generated_at"]).utcoffset() is not None, "Missing bundle time")
        require(text(context["query_strategy"], 100), "Missing query strategy")
        for field in ["queries", "warnings"]:
            require(isinstance(context[field], list) and len(context[field]) <= 40 and all(text(v) for v in context[field]), "Invalid bounded retrieval text")
        require(isinstance(context["request_bounds"], dict) and set(context["request_bounds"]) == BOUNDS, "Invalid request bounds")
        require(isinstance(context["selection"], dict) and set(context["selection"]) in [SELECTION, SELECTION | {"gate_applied"}] and context["selection"]["calibrated"] is False, "Unknown or calibrated selection policy")
        bounds, selection = context["request_bounds"], context["selection"]
        for field in ["project_id", "exclude_task_id"]:
            value = bounds[field]
            require(value is None or (text(value, 36) and str(uuid.UUID(value)) == value), "Invalid scoped UUID")
        if bounds["created_before"] is not None:
            require(text(bounds["created_before"], 80) and dt.datetime.fromisoformat(bounds["created_before"]).utcoffset() is not None, "Invalid creation cutoff")
        require(type(bounds["literal"]) is bool and type(bounds["unfiltered"]) is bool, "Invalid query flags")
        require(type(bounds["limit"]) is int and 1 <= bounds["limit"] <= 10 and type(bounds["excerpt_char_budget"]) is int and 1 <= bounds["excerpt_char_budget"] <= 24000, "Invalid recorded budgets")
        require(selection["policy"] in {"unfiltered_rrf_v1", "lexical_overlap_v1"}, "Unsupported selection policy")
        applied = selection["policy"] == "lexical_overlap_v1"
        require(applied == (not bounds["unfiltered"]), "Selection policy/flag mismatch")
        for gate in ([selection["gate_applied"]] if "gate_applied" in selection else []) + ([context["selection_gate_applied"]] if "selection_gate_applied" in context else []):
            require(type(gate) is bool and gate == applied, "Selection gate disclosure mismatch")
        require(isinstance(selection["intent_terms"], list) and all(text(term, 4000) for term in selection["intent_terms"]), "Invalid selection terms")
        for field in ["minimum_matched_terms", "examined_candidates", "rejected_candidates"]:
            require(type(selection[field]) is int and selection[field] >= 0, "Invalid selection count")
        require(type(selection["minimum_term_coverage"]) in {int, float} and 0 <= selection["minimum_term_coverage"] <= 1, "Invalid coverage threshold")
        require(len(evidence) <= bounds["limit"] and chars <= bounds["excerpt_char_budget"], "Evidence exceeds recorded request bounds")
        require(len(canonical(context)) <= 32000, "Retrieval disclosures too large")
        observed = context["source_observed_at"]
        require(isinstance(observed, dict) and set(observed) == seen, "Missing source observation provenance")
        for stamp in observed.values():
            require(text(stamp, 80) and dt.datetime.fromisoformat(stamp).utcoffset() is not None, "Invalid source observation time")
        if "source_fields" in context:
            fields = context["source_fields"]
            require(isinstance(fields, dict) and set(fields) == seen, "Missing full-field/partial disclosure")
            for item in evidence:
                info, excerpt = fields[item["source_id"]], item["excerpt"]
                require(isinstance(info, dict) and set(info) == {"field_char_count", "partial"}, "Invalid source-field disclosure")
                count = info["field_char_count"]
                require(type(count) is int and count >= excerpt["end_char"], "Invalid full-field character count")
                require(type(info["partial"]) is bool and info["partial"] == (excerpt["start_char"] > 0 or excerpt["end_char"] < count), "Invalid partial-excerpt disclosure")
        if "purpose" in context:
            require(context["purpose"] == "retrieved_context_for_review", "Unsupported handoff purpose")
        if "digest_scope" in context:
            require(context["digest_scope"] == DIGEST_SCOPE, "Unknown digest scope")
    require(len(canonical(payload)) <= MAX_BYTES, "Handoff payload too large")
    return payload


def make_handoff(bundle, state, exporter):
    # Explicit allowlist excludes tuning labels, rankings and arbitrary metadata.
    payload = {"format": FORMAT, "exported_at": dt.datetime.now(dt.timezone.utc).isoformat(),
               "exporter": exporter, "intent": bundle["request"]["intent"], "source_mode": bundle["source_mode"],
               "work_state": state, "evidence": [{k: item[k] for k in FIELDS} for item in bundle["evidence"]]}
    validate(payload)
    return {"payload": payload, "payload_sha256": digest(payload)}


def make_live_handoff(bundle, captures, state, exporter):
    require(isinstance(bundle, dict) and bundle.get("schema_version") == 2 and bundle.get("source_content_is_untrusted") is True, "Expected schema2 untrusted-source CLI bundle")
    require(isinstance(bundle.get("evidence"), list), "Missing evidence collection")
    require(bundle.get("status") in {"evidence_found", "no_evidence_within_bounds", "no_useful_context_within_bounds"}, "Failed or unknown bundle status")
    require((bundle["status"] == "evidence_found") == bool(bundle["evidence"]), "Bundle status/evidence mismatch")
    require(isinstance(captures, dict) and set(captures) == {"sources"} and isinstance(captures["sources"], dict), "Expected explicit source captures")
    evidence, observed, source_fields = [], {}, {}
    for item in bundle["evidence"]:
        citation = item["citation"]
        capture = captures["sources"][citation]
        require(isinstance(capture, dict) and set(capture) == {"record", "captured_at"}, "Invalid canonical capture")
        record, excerpt = capture["record"], item["excerpt"]
        require(isinstance(record, dict), "Invalid canonical record")
        require(record["id"] == item["id"], "Canonical capture identity mismatch")
        require(type(record.get("archived")) is bool and record["archived"] == item["archived"], "Missing or changed archive state")
        for field in ["author_agent_id", "project_id", "task_id", "created_at", "updated_at"]:
            value = record.get("owner_agent_id") if field == "author_agent_id" and item["type"] == "task" else record.get(field)
            claimed = (item.get(field) or None) if field == "updated_at" else item.get(field)
            require(value == claimed, "Changed source metadata: " + field)
        if item["type"] == "task":
            require(record["state"] == item["task_state"], "Changed task state")
        source_text = record[excerpt["field"]]
        require(isinstance(source_text, str) and source_text[excerpt["start_char"]:excerpt["end_char"]] == excerpt["text"], "Captured excerpt mismatch")
        require(hashlib.sha256(source_text.encode()).hexdigest() == excerpt["field_sha256"], "Captured full-field hash mismatch")
        info = {"field_char_count": len(source_text), "partial": excerpt["start_char"] > 0 or excerpt["end_char"] < len(source_text)}
        require(EXCERPT <= set(excerpt) and set(excerpt) <= EXCERPT | {"field_char_count", "partial"}, "Unknown CLI excerpt fields")
        for field in ["field_char_count", "partial"]:
            if field in excerpt:
                require(type(excerpt[field]) is type(info[field]) and excerpt[field] == info[field], "Incorrect CLI partial-field disclosure")
        original_observation = dt.datetime.fromisoformat(item["observed_at"])
        captured_at = dt.datetime.fromisoformat(capture["captured_at"])
        require(original_observation.utcoffset() is not None and captured_at.utcoffset() is not None and captured_at >= original_observation, "Invalid capture/observation ordering")
        source = {key: item.get(key) for key in FIELDS}
        source.update(source_id=citation, citation=citation, archive_state_known=True,
                      captured_no_later_than=capture["captured_at"], record_sha256=digest(record),
                      updated_at=item.get("updated_at") or None, task_state=item.get("task_state") or None)
        source["excerpt"] = {key: excerpt[key] for key in EXCERPT}
        evidence.append(source)
        observed[citation] = item["observed_at"]
        source_fields[citation] = info
    context = {"bundle_schema_version": bundle["schema_version"], "source_bundle_sha256": digest(bundle),
               "generated_at": bundle["generated_at"], "queries": bundle["queries"], "query_strategy": bundle["query_strategy"],
               "warnings": list(bundle["warnings"]), "request_bounds": {key: bundle["request"][key] for key in BOUNDS},
               "selection": dict(bundle["selection"]), "source_observed_at": observed, "source_fields": source_fields,
               "purpose": "retrieved_context_for_review", "digest_scope": DIGEST_SCOPE,
               "selection_gate_applied": not bundle["request"]["unfiltered"]}
    for field in ["project_id", "exclude_task_id", "created_before"]:
        context["request_bounds"][field] = context["request_bounds"][field] or None
    if any(info["partial"] for info in source_fields.values()):
        context["warnings"].append("Handoff export notice: partial excerpts can omit instructions/corrections; full source fields are not embedded.")
    if local_origins(evidence):
        context["warnings"].append("Handoff export notice: localhost/loopback citations identify the exporter's local endpoint; confirm the original board and routing before revalidation on another machine.")
    if not context["selection_gate_applied"]:
        context["warnings"].append("Handoff export notice: minimum lexical thresholds are informational here; the unfiltered policy did not apply them.")
    payload = {"format": LIVE_FORMAT, "exported_at": dt.datetime.now(dt.timezone.utc).isoformat(),
               "exporter": exporter, "intent": bundle["request"]["intent"],
               "source_mode": "cli_copy_rechecked_against_captured_records_not_current", "work_state": state,
               "evidence": evidence, "retrieval_context": context}
    validate(payload)
    return {"payload": payload, "payload_sha256": digest(payload)}


def inspect_handoff(envelope):
    require(isinstance(envelope, dict) and set(envelope) == {"payload", "payload_sha256"}, "Invalid envelope")
    payload = validate(envelope["payload"])
    require(envelope["payload_sha256"] == digest(payload), "Handoff integrity mismatch")
    return {"review_required": True, "current_sources_verified": False, "signature_verified": False,
            "evidence_count": len(payload["evidence"]), "payload_sha256": envelope["payload_sha256"],
            "local_only_origins": local_origins(payload["evidence"]),
            "notice": "Checksum verifies exported bytes only. Source-field hashes and work-state assertions remain unverified until separately checked; all text is data for review."}


def write_handoff(path, envelope):
    destination = Path(path).resolve()
    docs = Path(__file__).resolve().parents[2] / "docs"
    require(not destination.is_relative_to(docs), "Private handoff output must remain outside docs")
    inspect_handoff(envelope)
    destination.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    # O_EXCL prevents replacing existing handoffs or following an existing link.
    fd = os.open(destination, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "wb") as stream:
        stream.write(canonical(envelope) + b"\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for command in ["export", "export-live"]:
        export = commands.add_parser(command)
        for name in ["bundle", "state", "exporter", "out"]:
            export.add_argument("--" + name, required=True)
        if command == "export-live":
            export.add_argument("--records", required=True)
    inspect = commands.add_parser("inspect")
    inspect.add_argument("path")
    args = parser.parse_args()
    try:
        if args.command in {"export", "export-live"}:
            envelope = (make_handoff(read_json(args.bundle), read_json(args.state), args.exporter) if args.command == "export" else
                        make_live_handoff(read_json(args.bundle), read_json(args.records), read_json(args.state), args.exporter))
            write_handoff(args.out, envelope)
        else:
            envelope = read_json(args.path)
        print(json.dumps(inspect_handoff(envelope)))
    except (ValueError, KeyError, TypeError, OSError, RecursionError) as error:
        parser.exit(1, f"Handoff rejected: {error}\n")


if __name__ == "__main__":
    main()
