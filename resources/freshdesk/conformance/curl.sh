#!/usr/bin/env bash
# Freshdesk API v2 conformance: filter, search the knowledge base, reply, and
# read back, over the loopback URL (direct) or acme.freshdesk.com (proxy).
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi
token=${FAB_FRESHDESK_TOKEN:?FAB_FRESHDESK_TOKEN is required}
if [ "$mode" = "direct" ]; then
  base=${FAB_FRESHDESK_URL:?FAB_FRESHDESK_URL is required in direct mode}
  base=${base%/}
  curl_opts=(-sS --fail)
  # Freshdesk API keys are basic credentials: the key, then X.
  auth=(-u "$token:X")
else
  base="https://acme.freshdesk.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
  auth=(-u "production-key-replaced-by-proxy:X")
fi
call() {
  curl "${curl_opts[@]}" "${auth[@]}" -H "Content-Type: application/json" "$@"
}

call "$base/api/v2/agents/me" | jq -e '.contact.email == "val@acme.example"' >/dev/null
call -G "$base/api/v2/search/tickets" --data-urlencode 'query="status:2 AND tag:'"'"'refund'"'"'"' | jq -e '.total == 1 and .results[0].id == 1' >/dev/null
call -G "$base/api/v2/search/solutions" --data-urlencode 'term=refunds' | jq -e 'map(.id) | index(71) != null' >/dev/null
call -X POST "$base/api/v2/tickets/2/reply" -d '{"body":"<p>Re-upload the IdP metadata after rotating the certificate.</p>"}' | jq -e '.to_emails[0] == "ben@laketech.example"' >/dev/null
call "$base/api/v2/tickets/2/conversations" | jq -e 'length == 1 and (.[0].body | test("IdP metadata"))' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 1,
    "messagesBefore": 0,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Freshdesk API v2",
        "environment": {
            "label": "Acme Freshdesk",
            "manifest": "environments/acme-freshdesk.yaml",
            "messages": 3,
        },
        "integration": "freshdesk",
        "modes": {},
        "operationLabels": {
            "read": "Filter tickets and search solutions",
            "write": "Reply to the SSO ticket",
            "persistence": "Confirm persistence",
        },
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
