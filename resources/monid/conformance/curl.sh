#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_MONID_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_MONID_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_MONID_URL:-}" ]; then
    echo "FAB_MONID_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_MONID_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://api.monid.ai"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

read_json() {
  curl "${curl_opts[@]}" -H "Authorization: Bearer $token" -H "Content-Type: application/json" "$@"
}

whoami=$(read_json "$base/v1/auth/whoami")
echo "$whoami" | jq -e '.. | strings | select(. == "val@acme.example")' >/dev/null

balance=$(read_json "$base/v1/wallet/balance")
echo "$balance" | jq -e '.balance.value == 25' >/dev/null

listed=$(read_json "$base/v1/runs")
echo "$listed" | jq -e '.items | type == "array"' >/dev/null

created=$(read_json -X POST "$base/v1/discover" -d '{"query":"people enrichment","limit":5}')
echo "$created" | jq -e '.query == "people enrichment"' >/dev/null
echo "$created" | jq -e '.count == 0' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 0,
    "messagesBefore": 0,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Monid API",
        "environment": {
            "label": "Acme Monid",
            "manifest": "environments/acme-monid.yaml",
            "messages": 0,
        },
        "integration": "monid",
        "modes": {},
        "operationLabels": {"read": "Read identity", "write": "Discover endpoints", "persistence": "Confirm empty catalog"},
        "verification": {
            "kind": "curl",
            "label": "HTTP client",
            "client": os.environ.get("FAB_COMPATIBILITY_CLIENT", "curl"),
            "title": "HTTP API verification",
        },
    }
    try:
        with open(path, encoding="utf-8") as fh:
            report = json.load(fh)
    except FileNotFoundError:
        pass
    report["modes"][mode] = mode_report
    report["testedAt"] = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"
    report["testedCommit"] = os.environ.get("FAB_COMPATIBILITY_COMMIT", "unknown")
    client = os.environ.get("FAB_COMPATIBILITY_CLIENT")
    if client:
        report.setdefault("verification", {})["client"] = client
    with open(path, "w", encoding="utf-8") as fh:
        json.dump(report, fh, indent=2)
        fh.write("\n")
print(json.dumps({"mode": mode, **mode_report}))
PY
