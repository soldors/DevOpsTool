"""Validate OpsTool development checkpoints and committed evidence."""

import argparse
import csv
import io
import json
from pathlib import Path
import re
import subprocess
import sys


TASKS = Path(__file__).resolve().parent
FIELDS = ("Round", "Status", "Commit", "Layer", "Evidence", "Test", "Observation")
LAYERS = {"SOURCE", "BUILD", "INJECT", "LOOPBACK", "SIM_DPI", "LOCAL", "TARGET"}
STATES = ("PASS", "PARTIAL", "BLOCKED")


def git(tree, *args, optional=False):
    result = subprocess.run(
        ["git", "-C", str(tree), *args], capture_output=True, encoding="utf-8",
        errors="replace", check=False,
    )
    if result.returncode:
        if optional:
            return None
        raise ValueError(f"git {args[0]}: {result.stderr.strip()}")
    return result.stdout


def rev(tree, name, optional=False):
    value = git(tree, "rev-parse", "--verify", "--quiet", f"{name}^{{commit}}", optional=optional)
    return value.strip() if value else None


def check_ancestor(tree, parent, child):
    return git(tree, "merge-base", "--is-ancestor", parent, child, optional=True) is not None


def test_events(log):
    records = {}
    for line in log.splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if not isinstance(event, dict):
            continue
        if event.get("Test") and event.get("Action") in {"run", "pass", "fail", "skip"}:
            records.setdefault(event["Test"], []).append(event["Action"])
    return records


def paired_evidence(package, entries, tree, start, end, issues):
    previous_group = start
    group_sha = None
    changed = set()
    proof_seen = set()
    log_cache = {}

    for index, record in enumerate(entries):
        reference = record.get("Commit") or ""
        if None in record or any(record.get(field) is None for field in FIELDS):
            issues.append(f"row {index + 2}: wrong field count")
            continue
        item = record["Round"]
        expected = f"{package['prefix']}{package['start'] + index}"
        if item != expected or package["start"] + index > package["end"]:
            issues.append(f"row {index + 2}: expected {expected}, found {item}")
        if record["Status"] not in STATES or record["Layer"] not in LAYERS or not record["Observation"].strip():
            issues.append(f"{item}: invalid status, evidence layer or missing observation")
        required = package["minimumLayer"].get(item)
        accepted = {"LOCAL": {"LOCAL", "TARGET"}, "TARGET": {"TARGET"}}
        if record["Status"] == "PASS" and required and record["Layer"] not in accepted[required]:
            issues.append(f"{item}: PASS requires {required} evidence")

        sha = rev(tree, reference, optional=True) if re.fullmatch(r"[0-9a-f]{7,40}", reference) else None
        if not sha:
            issues.append(f"{item}: invalid evidence commit {reference}")
            continue
        if index % 5 == 0:
            group_sha = sha
            changed = set(git(tree, "diff-tree", "--no-commit-id", "-r", "-z", "--name-only",
                              "--diff-filter=AM", group_sha).split("\0"))
            if (
                group_sha == previous_group
                or not check_ancestor(tree, previous_group, group_sha)
                or not check_ancestor(tree, group_sha, end)
            ):
                issues.append(f"{item}: evidence groups must advance inside the package history")
            previous_group = group_sha
        elif sha != group_sha:
            issues.append(f"{item}: use the same evidence commit for this five-round group")

        filename = record["Evidence"]
        parts = filename.split("/")
        if len(parts) < 2 or parts[0] not in {"checks", "shots"} or any(
            not part or part in {".", ".."} or re.search(r'[\\:\r\n|]', part) for part in parts
        ):
            issues.append(f"{item}: invalid evidence path {filename!r}")
            continue
        path = f"{package['report']}/{filename}"
        if path not in changed:
            issues.append(f"{item}: cited artifact must be written in the evidence commit")
            continue
        test_name = record["Test"]
        key = (filename, test_name)
        if key in proof_seen:
            issues.append(f"{item}: duplicate evidence path and test reference")
        proof_seen.add(key)
        if filename.startswith("shots/") and not test_name:
            if git(tree, "cat-file", "-t", f"{sha}:{path}", optional=True) != "blob\n":
                issues.append(f"{item}: missing screenshot {filename}")
            continue

        blob_key = (sha, path)
        if blob_key not in log_cache:
            blob = git(tree, "show", f"{sha}:{path}", optional=True)
            log_cache[blob_key] = (blob, test_events(blob) if blob else {})
        blob, events = log_cache[blob_key]
        if not blob or not blob.strip():
            issues.append(f"{item}: missing evidence {filename}")
            continue
        if record["Status"] == "PASS":
            if test_name:
                actions = events.get(test_name, [])
                if "run" not in actions or "pass" not in actions or "fail" in actions or "(cached)" in blob:
                    issues.append(f"{item}: {test_name} has no successful named Go test run")
            elif (
                events or filename.endswith(".jsonl")
                or re.search(r"no tests to run|testing: warning: no tests|\bgo test\b", blob, re.I)
            ):
                issues.append(f"{item}: Go evidence needs an executed test name and JSON log")


def inspect_package(package, worktrees, checkpoint, complete, issues, *, version, packages, ownership):
    ident = package["id"]
    tree = worktrees / package["tree"]
    if not tree.is_dir():
        if checkpoint or complete:
            issues.append(f"{ident}: missing worktree {tree}")
        return f"{ident}: NO_WORKTREE 0/50"

    local = []
    if git(tree, "branch", "--show-current").strip() != package["branch"]:
        local.append("unexpected branch")
    baseline_tag = package.get("baselineTag", f"{version}-baseline")
    baseline = rev(tree, f"refs/tags/{baseline_tag}")
    head = rev(tree, "HEAD")
    start = rev(tree, f"refs/tags/{version}-{ident}-start", optional=True)
    end = rev(tree, f"refs/tags/{version}-{ident}-end", optional=True)
    if not start and not end and not checkpoint and not complete:
        if local:
            issues.extend(f"{ident}: {text}" for text in local)
        return f"{ident}: PENDING 0/50"
    predecessor = package["previous"]
    expected_start = rev(tree, f"refs/tags/{version}-{predecessor}-end", optional=True) if predecessor else baseline
    if not start or start != expected_start:
        local.append("start tag differs from the previous package handoff")
    end_ref = end or head
    if start and not check_ancestor(tree, start, end_ref) or not check_ancestor(tree, end_ref, head):
        local.append("invalid start/end ancestry")

    if not check_ancestor(tree, baseline, head):
        local.append("HEAD is outside the dispatch baseline")
    for path in git(tree, "diff", "--name-only", "-z", "--no-renames", f"{baseline}..{head}").split("\0"):
        if path and not (
            path.startswith(f"reports/{package['slug']}/{version}/") or re.fullmatch(ownership[package["agent"]], path)
        ):
            local.append(f"outside ownership: {path}")

    ledger = f"{package['report']}/PROGRESS.csv"
    content = git(tree, "show", f"{end_ref}:{ledger}", optional=True)
    entries = []
    if content:
        reader = csv.DictReader(io.StringIO(content.lstrip("\ufeff")), strict=True)
        if tuple(reader.fieldnames or ()) != FIELDS:
            local.append("invalid PROGRESS.csv header")
        else:
            entries = list(reader)
    if len(entries) > 50 or (entries and len(entries) % 5):
        local.append("ledger must contain groups of five, up to 50 rounds")
    if start and entries:
        paired_evidence(package, entries, tree, start, end_ref, local)
    if checkpoint and (not entries or not start):
        local.append("checkpoint requires a committed group and start tag")
    if end or complete:
        if not end or len(entries) != 50:
            local.append("complete package requires an end tag and 50 committed rows")
        for report in ("FINAL.md", "INTEGRATION.md"):
            if not git(tree, "show", f"{end_ref}:{package['report']}/{report}", optional=True):
                local.append(f"missing {report}")
    if complete and git(tree, "status", "--porcelain").strip():
        local.append("worktree is dirty")
    if complete and not any(p["previous"] == ident for p in packages):
        if end != head:
            local.append("last package end must be the branch HEAD")
        line_final = f"reports/{package['slug']}/{version}/FINAL.md"
        if not git(tree, "show", f"{end_ref}:{line_final}", optional=True):
            local.append("missing line FINAL.md")

    issues.extend(f"{ident}: {item}" for item in local)
    counts = {s: sum(row.get("Status") == s for row in entries) for s in STATES}
    if local:
        result = "REVIEW_GAP"
    elif end and len(entries) == 50:
        result = "READY" if counts["PASS"] == 50 else "READY_WITH_GAPS"
    elif entries:
        result = "CHECKPOINT"
    else:
        result = "PENDING"
    return f"{ident}: {result} {len(entries)}/50 " + " ".join(f"{key}={val}" for key, val in counts.items())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--package")
    parser.add_argument("--agent", choices=["Core", "DeepSeek", "GLM"])
    parser.add_argument("--queue-dir", type=Path, default=TASKS)
    parser.add_argument("--version", default="v31")
    parser.add_argument("--worktrees-root", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--require-checkpoint", action="store_true")
    mode.add_argument("--require-complete", action="store_true")
    args = parser.parse_args()
    if not re.fullmatch(r"v[0-9]+", args.version):
        parser.error("version must look like v31")
    queue = args.queue_dir.resolve()
    worktrees = args.worktrees_root or queue.parents[1] / ".cache" / f"long-run-{args.version}"
    try:
        packages = json.loads((queue / "packages.json").read_text(encoding="utf-8-sig"))
        ownership = json.loads((queue / "ownership.json").read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as exc:
        parser.error(str(exc))
    selected = [
        item for item in packages
        if (not args.package or args.package == item["id"]) and (not args.agent or args.agent == item["agent"])
    ]
    if not selected or args.require_checkpoint and len(selected) != 1:
        parser.error("select an existing package; checkpoint mode requires one package")
    issues = []
    for package in selected:
        try:
            print(inspect_package(
                package, worktrees, args.require_checkpoint, args.require_complete, issues,
                version=args.version, packages=packages, ownership=ownership,
            ))
        except (ValueError, OSError, csv.Error) as exc:
            issues.append(f"{package['id']}: {exc}")
    for issue in issues:
        print(issue, file=sys.stderr)
    return int(bool(issues))


if __name__ == "__main__":
    sys.exit(main())
