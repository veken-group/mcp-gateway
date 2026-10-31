#!/usr/bin/env python3
"""Read-only tool-discovery evaluation; never invokes tools or changes settings.

python3 scripts/evaluate-tool-search.py --base-url http://127.0.0.1:18080 \
  --dataset docs/evaluations/tool-search-queries.json --output /tmp/search-evaluation.json

Use a dataset with names/scopes matching the tested catalog. Optional API bearer
credentials are read from VEKEN_EVAL_TOKEN; no credential is written to reports.
"""
import argparse
import datetime
import json
import os
import pathlib
import time
import urllib.error
import urllib.request

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--base-url', required=True)
parser.add_argument('--dataset', required=True)
parser.add_argument('--output', required=True)
parser.add_argument('--strategies', nargs='+', choices=['keyword', 'semantic', 'hybrid'], default=['keyword', 'semantic', 'hybrid'])
parser.add_argument('--limit', type=int, default=5)
parser.add_argument('--rerank', action='store_true', help='Explicitly test model close-reading; adds generation model calls')
parser.add_argument('--legacy', action='store_true', help='Compare the previous API without a strategy field; requires --strategies hybrid')
args = parser.parse_args()
if args.legacy and args.strategies != ['hybrid']:
    parser.error('--legacy requires --strategies hybrid')
cases = json.loads(pathlib.Path(args.dataset).read_text())
headers = {'Content-Type': 'application/json'}
if os.environ.get('VEKEN_EVAL_TOKEN'):
    headers['Authorization'] = 'Bearer ' + os.environ['VEKEN_EVAL_TOKEN']


def request(path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(args.base_url.rstrip('/') + '/api/v1' + path, data=data, headers=headers)
    with urllib.request.urlopen(req, timeout=40) as response:
        envelope = json.load(response)
    if not envelope.get('success'):
        raise RuntimeError(envelope.get('message', 'Request failed'))
    return envelope['data']


settings = request('/search/settings')
rows = []
summary = {}
for strategy in args.strategies:
    for case in cases:
        started = time.monotonic()
        row = {**case, 'strategy': strategy}
        try:
            body = {'scope': case['scope'], 'query': case['query'], 'limit': args.limit}
            if not args.legacy:
                body['strategy'] = strategy
                body['rerank'] = args.rerank
            result = request('/search/preview', body)
            names = [hit['name'] for hit in result['tools']]
            expected = set(case['expected'])
            row.update(names=names, reranked=result.get('reranked', False), first_hit=bool(names and names[0] in expected),
                       recall_at_k=len(expected.intersection(names[:args.limit])) / len(expected) if expected else None,
                       correctly_empty=not names if not expected else None,
                       exceeds_limit=len(names) > args.limit, warning=result.get('warning'))
        except (urllib.error.URLError, RuntimeError, ValueError) as error:
            row['error'] = str(error)
        row['latency_ms'] = round((time.monotonic() - started) * 1000, 1)
        rows.append(row)
    subset = [row for row in rows if row['strategy'] == strategy]
    positive = [row for row in subset if row['expected']]
    negative = [row for row in subset if not row['expected']]
    summary[strategy] = {
        'queries': len(subset), 'reranked_queries': sum(row.get('reranked', False) for row in subset), 'errors': sum('error' in row for row in subset),
        'top1': sum(row.get('first_hit', False) for row in positive) / max(1, len(positive)),
        'recall_at_k': sum(row.get('recall_at_k') or 0 for row in positive) / max(1, len(positive)),
        'unserved_empty_rate': sum(row.get('correctly_empty', False) for row in negative) / max(1, len(negative)),
        'limit_violations': sum(row.get('exceeds_limit', False) for row in subset),
        'mean_latency_ms': round(sum(row['latency_ms'] for row in subset) / max(1, len(subset)), 1),
    }
report = {'evaluated_at': datetime.datetime.now(datetime.timezone.utc).isoformat(),
          'embedding': {'model': settings['embedding']['model']}, 'generation': {'model': settings['generation']['model']}, 'settings_version': settings['version'],
          'limit': args.limit, 'legacy_api': args.legacy, 'rerank_requested': args.rerank, 'rerank_thinking': settings.get('searchRerankThinking', ''), 'summary': summary, 'cases': rows,
          'note': 'A small labeled catalog-specific sample, not a general benchmark. Permission isolation is covered by automated tests.'}
pathlib.Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + '\n')
print(json.dumps(summary, ensure_ascii=False, indent=2))
