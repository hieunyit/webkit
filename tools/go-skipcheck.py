#!/usr/bin/env python3
"""Report (and optionally enforce) Go tests that were skipped because test infrastructure was missing.

Reads `go test -json` output and counts pass/fail/skip per package. A skip counts as "missing infrastructure" when
the test's output matches WEBKIT_TEST_(DB|DB_URL|REDIS) or "not set" (the idiom of every skip in this repo). Those
skips make a job green without running the test, so CI fails on any of them that the allowlist does not name.

Usage: tools/go-skipcheck.py test.json [--allowlist tools/go-skip-allowlist.txt] [--report-only]

  exit 0  no infra skip outside the allowlist, or --report-only
  exit 1  at least one infra skip outside the allowlist (the offending packages are listed)
  exit 2  unreadable input, or no test result at all (an empty or truncated run proves nothing)

Allowlist lines: `<package import path>.<TestName>  # reason` (the module prefix github.com/hieunyit/webkit/ may be
omitted; a parent test name covers its subtests). The reason is mandatory. The summary is also appended to
$GITHUB_STEP_SUMMARY when that is set.
"""
import argparse
import collections
import json
import os
import re
import sys

INFRA = re.compile(r"WEBKIT_TEST_(DB|DB_URL|REDIS)|not set")
MODULE = "github.com/hieunyit/webkit/"


def load_allowlist(path):
    allowed = set()
    if not path or not os.path.exists(path):
        return allowed
    with open(path, encoding="utf-8") as f:
        for n, line in enumerate(f, 1):
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            entry, _, reason = line.partition("#")
            if not reason.strip():
                sys.exit(f"{path}:{n}: allowlist entry without a reason: {line}")
            entry = entry.strip()
            allowed.add(entry[len(MODULE):] if entry.startswith(MODULE) else entry)
    return allowed


def analyse(lines, allowed):
    """Returns (per-package counters, infra skips not allowlisted as [(package, test)], allowlisted count)."""
    counts = collections.defaultdict(lambda: collections.Counter())
    output = collections.defaultdict(list)
    offending, allowlisted = [], 0
    for raw in lines:
        raw = raw.strip()
        if not raw.startswith("{"):
            continue  # build output and other non-JSON noise
        try:
            ev = json.loads(raw)
        except ValueError:
            continue
        pkg, test, action = ev.get("Package"), ev.get("Test"), ev.get("Action")
        if not pkg or not test:
            continue  # package-level events: only test-level ones are counted
        key = (pkg, test)
        if action == "output":
            output[key].append(ev.get("Output", ""))
        elif action in ("pass", "fail", "skip"):
            counts[pkg][action] += 1
            if action == "skip" and INFRA.search("".join(output[key])):
                counts[pkg]["infra_skip"] += 1
                short = pkg[len(MODULE):] if pkg.startswith(MODULE) else pkg
                names = {test, test.split("/")[0]}
                if any(f"{short}.{n}" in allowed for n in names):
                    allowlisted += 1
                else:
                    offending.append((pkg, test))
            output.pop(key, None)
    return counts, offending, allowlisted


def render(counts, offending, allowlisted):
    tot = collections.Counter()
    for c in counts.values():
        tot.update(c)
    out = ["### Go tests: skips caused by missing infrastructure", "",
           f"pass {tot['pass']} | fail {tot['fail']} | skip {tot['skip']} | **skip for missing env {tot['infra_skip']}** "
           f"(allowlisted {allowlisted})", ""]
    per_pkg = collections.Counter({p: c["infra_skip"] for p, c in counts.items() if c["infra_skip"]})
    if per_pkg:
        out += ["| package | skips for missing env |", "|---|---|"]
        out += [f"| {p} | {n} |" for p, n in per_pkg.most_common()]
        out.append("")
    if offending:
        out.append(f"{len(offending)} skip(s) outside the allowlist, first 20:")
        out += [f"- {p} {t}" for p, t in offending[:20]]
    return "\n".join(out)


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("json_file")
    ap.add_argument("--allowlist", default=None)
    ap.add_argument("--report-only", action="store_true")
    a = ap.parse_args(argv)
    try:
        with open(a.json_file, encoding="utf-8", errors="replace") as f:
            counts, offending, allowlisted = analyse(f, load_allowlist(a.allowlist))
    except OSError as e:
        print(e, file=sys.stderr)
        return 2
    if not any(c["pass"] + c["fail"] + c["skip"] for c in counts.values()):
        print(f"{a.json_file}: no test results in the input", file=sys.stderr)
        return 0 if a.report_only else 2
    text = render(counts, offending, allowlisted)
    print(text)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as f:
            f.write(text + "\n")
    return 1 if offending and not a.report_only else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
