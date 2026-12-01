#!/usr/bin/env bash
# Zoho Desk API conformance: read, search, reply, and read back, over the
# loopback URL (direct) or desk.zoho.com through the proxy.
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_ZOHODESK_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_ZOHODESK_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_ZOHODESK_URL:-}" ]; then
    echo "FAB_ZOHODESK_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_ZOHODESK_URL%/}
  curl_opts=(-sS --fail)
  auth=(-H "Authorization: Zoho-oauthtoken $token")
else
  base="https://desk.zoho.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
  # The proxy replaces Authorization on routed hosts.
  auth=(-H "Authorization: Zoho-oauthtoken production-token-replaced-by-proxy")
fi

call() {
  curl "${curl_opts[@]}" "${auth[@]}" -H "orgId: 60001000000" -H "Content-Type: application/json" "$@"
}

call "$base/api/v1/myinfo" | jq -e '.emailId == "val@acme.example"' >/dev/null

call "$base/api/v1/tickets?limit=2" | jq -e '(.data | length) == 2 and .data[0].ticketNumber == "101"' >/dev/null

call -G "$base/api/v1/tickets/search" --data-urlencode '_all=okta' | jq -e '.count == 1 and .data[0].ticketNumber == "102"' >/dev/null

call -G "$base/api/v1/articles/search" --data-urlencode '_all=refund' | jq -e '.data[0].permalink == "how-refunds-work"' >/dev/null

call -X POST "$base/api/v1/tickets/605000000000002/sendReply" -d '{"channel":"EMAIL","fromEmailAddress":"support@acme.example","content":"Re-upload the IdP metadata after rotating the certificate.","contentType":"plainText"}' \
  | jq -e '.direction == "out" and .to == "ben@laketech.example"' >/dev/null

call "$base/api/v1/tickets/605000000000002/threads" | jq -e '(.data | length) == 2 and .data[0].direction == "out"' >/dev/null

no_fail=()
for opt in "${curl_opts[@]}"; do
  [ "$opt" = "--fail" ] || no_fail+=("$opt")
done
status=$(curl "${no_fail[@]}" "${auth[@]}" -o /dev/null -w '%{http_code}' "$base/api/v1/tickets/605000000000002")
[ "$status" = "400" ]

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 2,
    "messagesBefore": 1,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Zoho Desk API v1",
        "environment": {
            "label": "Acme Zoho Desk",
            "manifest": "environments/acme-zohodesk.yaml",
            "messages": 3,
        },
        "integration": "zohodesk",
        "modes": {},
        "operationLabels": {
            "read": "Search tickets and articles",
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
