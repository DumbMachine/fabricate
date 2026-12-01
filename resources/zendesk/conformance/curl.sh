#!/usr/bin/env bash
# Zendesk Support API conformance: read, search, reply, and read back, over
# the loopback URL (direct) or the production hostname through the proxy.
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_ZENDESK_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_ZENDESK_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_ZENDESK_URL:-}" ]; then
    echo "FAB_ZENDESK_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_ZENDESK_URL%/}
  curl_opts=(-sS --fail)
  # Zendesk API tokens are basic credentials: {email}/token:{token}.
  auth=(-u "val@acme.example/token:$token")
else
  base="https://acme.zendesk.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
  # The proxy replaces Authorization on routed hosts.
  auth=(-u "val@acme.example/token:production-token-replaced-by-proxy")
fi

call() {
  curl "${curl_opts[@]}" "${auth[@]}" -H "Content-Type: application/json" -H "Accept: application/json" "$@"
}

call "$base/api/v2/users/me" | jq -e '.user.email == "val@acme.example" and .user.role == "admin"' >/dev/null

call "$base/api/v2/tickets?per_page=2" | jq -e '(.tickets | length) == 2 and .count == 5 and (.next_page | test("page=2"))' >/dev/null

call -G "$base/api/v2/search" --data-urlencode 'query=type:ticket status<solved requester:dana@northwind.example' \
  | jq -e '.count == 1 and .results[0].id == 1 and .results[0].result_type == "ticket"' >/dev/null

call -X PUT "$base/api/v2/tickets/2" -d '{"ticket":{"comment":{"body":"Re-upload the IdP metadata after rotating the certificate.","public":true},"assignee_id":2}}' \
  | jq -e '.ticket.status == "open" and .audit.events[0].type == "Comment"' >/dev/null

call -G "$base/api/v2/help_center/articles/search" --data-urlencode 'query=certificate' \
  | jq -e '.count == 1 and .results[0].id == 921 and .results[0].result_type == "article"' >/dev/null

call "$base/api/v2/help_center/en-us/articles/920" | jq -e '.article.body | test("5-10 business days")' >/dev/null

call "$base/api/v2/tickets/2/comments" | jq -e '(.comments | length) == 2 and (.comments[1].body | test("IdP metadata"))' >/dev/null

no_fail=()
for opt in "${curl_opts[@]}"; do
  [ "$opt" = "--fail" ] || no_fail+=("$opt")
done
status=$(curl "${no_fail[@]}" "${auth[@]}" -o /dev/null -w '%{http_code}' "$base/api/v2/tickets/404")
[ "$status" = "404" ]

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
        "api": "Zendesk Support API v2",
        "environment": {
            "label": "Acme Zendesk",
            "manifest": "environments/acme-zendesk.yaml",
            "messages": 5,
        },
        "integration": "zendesk",
        "modes": {},
        "operationLabels": {
            "read": "Search open tickets",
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
