#!/usr/bin/env bash
# Usage: tools/perf/explain.sh <label>   -> $PERF_OUT (.orch/g6)/explain-<label>.txt + summary (query, ms, Seq Scan?, Sort?)
set -euo pipefail
cd "$(dirname "$0")/../.."
. tools/perf/guard.sh
DB=${PERF_DB:-webkit_g6}; perf_guard_db "$DB"   # PRF-07: before any psql (ANALYZE writes)
L=${1:-run}; O=${PERF_OUT:-.orch/g6}/explain-$L.txt
docker compose exec -T db psql -U webkit "$DB" -q -c 'ANALYZE' >/dev/null
docker compose exec -T db psql -U webkit "$DB" -q -f - < "${PERF_SQL:-tools/perf/explain.sql}" > "$O" 2>&1
python3 - "$O" <<'PY'
import sys,re
cur=None; rows=[]; d={}
for ln in open(sys.argv[1]):
    m=re.match(r'@@ (\S+) (.*)',ln)
    if m: cur=m.group(1); d={'id':cur,'name':m.group(2),'ms':None,'seq':[],'sort':0,'buf':0}; rows.append(d); continue
    if not cur: continue
    m=re.search(r'Execution Time: ([\d.]+) ms',ln)
    if m: d['ms']=float(m.group(1))
    m=re.search(r'Seq Scan on (\S+)',ln)
    if m and 'Planning' not in ln: d['seq'].append(m.group(1))
    if re.search(r'(^|\s)(Sort|Incremental Sort)\b',ln) and 'Sort Method' not in ln and 'Sort Key' not in ln: d['sort']+=1
    m=re.search(r'Buffers: shared hit=(\d+)(?: read=(\d+))?',ln)
    if m and d['buf']==0: d['buf']=int(m.group(1))+int(m.group(2) or 0)
print('%-6s %9s %8s  %-12s %s'%('id','ms','buffers','seq/sort','query'))
for r in rows:
    flag=','.join(sorted(set(r['seq'])))+(' SORT' if r['sort'] else '')
    print('%-6s %9s %8s  %-12s %s'%(r['id'],r['ms'],r['buf'],flag or '-',r['name']))
PY
