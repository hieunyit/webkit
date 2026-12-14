#!/usr/bin/env python3
"""Statement coverage of the handwritten Go code from a `go test -coverpkg=./... -coverprofile=F ./...` profile.

`go tool cover -func` counts generated code and, without -coverpkg, only what a package's own tests reach; both made the
number in CI (36%) say nothing. Usage: tools/go-coverage.py coverage.out [minimum percent]
"""
import collections
import re
import sys

GENERATED = re.compile(r"/store/|\.gen\.go:|_gen\.go:|/cmd/|/examples/|/testkit/|/genbloom/")
blocks = {}
with open(sys.argv[1], encoding="utf-8") as f:
    next(f)
    for line in f:  # every test binary repeats every block: a statement is covered when one of them ran it
        key, n, hits = line.rsplit(" ", 2)
        if not GENERATED.search(key):
            blocks[key] = (int(n), blocks.get(key, (0, False))[1] or int(hits) > 0)
packages = collections.defaultdict(lambda: [0, 0])
for key, (n, hit) in blocks.items():
    p = packages[key.split(":")[0].rsplit("/", 1)[0]]
    p[0] += n
    p[1] += n if hit else 0
total, covered = (sum(p[i] for p in packages.values()) for i in (0, 1))
for name, (n, c) in sorted(packages.items(), key=lambda x: x[1][1] / x[1][0])[:10]:
    print(f"{100 * c / n:5.1f}%  {n:5d} statements  {name}")
pct = 100 * covered / total
print(f"total {pct:.1f}% of {total} handwritten statements")
if len(sys.argv) > 2 and pct < float(sys.argv[2]):
    sys.exit(f"coverage {pct:.1f}% is below the minimum {sys.argv[2]}%")
