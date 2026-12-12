#!/usr/bin/env python3
"""Q1: EXPLAIN (GENERIC_PLAN) for EVERY sqlc query (core + plugins), so no query escapes review.

PG16's GENERIC_PLAN plans a parameterised statement without values (nothing is executed, writes included). A generic
plan is pessimistic for the "(@x = '' OR col = @x)" shapes (the pool runs plan_cache_mode=force_custom_plan, see
docs/PERF.md), so every row flagged here is then measured with real values in explain.sql (EXPLAIN ANALYZE).

Usage: explain_inventory.py emit > q.sql          (one EXPLAIN per query, with @@ markers)
       explain_inventory.py report <psql-output>  (table: id, kind, est. cost, seq scans on tables > MIN_ROWS, flags)
"""
import glob
import os
import re
import sys

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")
FILES = sorted(glob.glob(os.path.join(ROOT, "go/internal/core/*/queries/*.sql"))
               + glob.glob(os.path.join(ROOT, "plugins/*/backend/queries/*.sql")))
FILES = [f for f in FILES if "/_evil/" not in f]
MIN_ROWS = int(os.environ.get("MIN_ROWS", "5000"))


def queries():
    for path in FILES:
        rel = os.path.relpath(path, ROOT)
        comp = rel.split("/")[3] if rel.startswith("go/") else rel.split("/")[1]
        cur, body = None, []
        for ln in open(path, encoding="utf-8").read().splitlines() + ["-- name: __END__ :x"]:
            m = re.match(r"--\s*name:\s*(\w+)\s+:(\w+)", ln)
            if m:
                if cur:
                    yield comp, cur[0], cur[1], "\n".join(body)
                cur, body = (m.group(1), m.group(2)), []
                continue
            if cur and not ln.strip().startswith("--"):
                body.append(ln)


def to_positional(sql):
    names = {}

    def sub(m):
        n = m.group(1) or m.group(2)
        if n not in names:
            names[n] = len(names) + 1
        return "$%d" % names[n]
    # keep existing $n; map named params after the highest existing one
    hi = max([int(x) for x in re.findall(r"\$(\d+)", sql)] or [0])
    names_offset = hi

    def sub2(m):
        n = m.group(1) or m.group(2)
        if n not in names:
            names[n] = names_offset + len(names) + 1
        return "$%d" % names[n]
    sql = re.sub(r"sqlc\.n?arg\(\s*'?(\w+)'?\s*\)|(?<![:@\w])@(\w+)", sub2, sql)
    return sql.strip().rstrip(";")


def emit():
    print("\\set ON_ERROR_STOP off\nBEGIN;\nSET LOCAL plan_cache_mode = force_generic_plan;")
    for comp, name, kind, sql in queries():
        if not re.match(r"\s*(WITH|SELECT|INSERT|UPDATE|DELETE)", sql, re.I):
            continue
        print("\\echo @@ %s.%s %s" % (comp, name, kind))
        print("SAVEPOINT q;")
        print("EXPLAIN (GENERIC_PLAN, COSTS) %s;" % to_positional(sql))
        print("ROLLBACK TO SAVEPOINT q;")
    print("ROLLBACK;")


def report(path):
    rows, d = [], None
    big = set(os.environ.get("BIG_TABLES", "").split(",")) - {""}
    for ln in open(path, encoding="utf-8", errors="replace"):
        m = re.match(r"@@ (\S+) (\S+)", ln)
        if m:
            d = {"id": m.group(1), "kind": m.group(2), "cost": None, "seq": set(), "err": "", "sort": False}
            rows.append(d)
            continue
        if d is None:
            continue
        if "ERROR:" in ln and not d["err"]:
            d["err"] = ln.split("ERROR:", 1)[1].strip()[:60]
        m = re.search(r"cost=[\d.]+\.\.([\d.]+)", ln)
        if m and d["cost"] is None:
            d["cost"] = float(m.group(1))
        m = re.search(r"Seq Scan on (\S+)", ln)
        if m and (not big or m.group(1) in big):
            d["seq"].add(m.group(1))
        if re.search(r"->\s+Sort\b|^\s*Sort\b", ln):
            d["sort"] = True
    print("%-52s %-9s %12s  %s" % ("query", "kind", "est.cost", "flags"))
    for r in rows:
        flags = []
        if r["seq"]:
            flags.append("SEQ:" + ",".join(sorted(r["seq"])))
        if r["sort"]:
            flags.append("SORT")
        if r["err"]:
            flags.append("ERR:" + r["err"])
        print("%-52s %-9s %12s  %s" % (r["id"], r["kind"], "%.0f" % r["cost"] if r["cost"] is not None else "-",
                                         " ".join(flags) or "-"))
    print("\n%d queries, %d with a seq scan on a large table, %d not plannable generically"
          % (len(rows), sum(1 for r in rows if r["seq"]), sum(1 for r in rows if r["err"])))


if __name__ == "__main__":
    if len(sys.argv) >= 2 and sys.argv[1] == "emit":
        emit()
    elif len(sys.argv) >= 3 and sys.argv[1] == "report":
        report(sys.argv[2])
    else:
        print(__doc__)
        sys.exit(2)
