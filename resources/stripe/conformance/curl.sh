#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_STRIPE_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_STRIPE_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_STRIPE_URL:-}" ]; then
    echo "FAB_STRIPE_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_STRIPE_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://api.stripe.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

hdr=$(mktemp)
trap 'rm -f "$hdr"' EXIT

stripe_curl() {
  curl "${curl_opts[@]}" -D "$hdr" -H "Authorization: Bearer $token" "$@"
  grep -E '^Request-Id: req_[A-Za-z0-9]{14}' "$hdr" >/dev/null
}

created=$(stripe_curl -X POST "$base/v1/customers" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  --data 'email=ada@northwind.example&name=Ada&metadata[source]=harness')
id=$(echo "$created" | jq -er '.id')
echo "$created" | jq -e '.object == "customer" and .email == "ada@northwind.example" and .name == "Ada" and .metadata.source == "harness" and .livemode == false' >/dev/null
stamp=$(echo "$created" | jq -er '.created')

read_back=$(stripe_curl "$base/v1/customers/$id")
echo "$read_back" | jq -e --arg id "$id" '.id == $id and .name == "Ada"' >/dev/null

events=$(stripe_curl "$base/v1/events?limit=1")
echo "$events" | jq -e --arg id "$id" '.object == "list" and .url == "/v1/events" and .data[0].type == "customer.created" and .data[0].data.object.id == $id' >/dev/null

typed=$(stripe_curl "$base/v1/events?type=customer.*&limit=100")
echo "$typed" | jq -e --arg id "$id" '([.data[].type] | all(startswith("customer."))) and ([.data[].data.object.id] | index($id) != null)' >/dev/null

ranged=$(stripe_curl --get "$base/v1/events" --data-urlencode "created[gte]=$stamp" --data-urlencode "limit=100")
echo "$ranged" | jq -e --arg id "$id" --argjson stamp "$stamp" '([.data[].created] | all(. >= $stamp)) and ([.data[].data.object.id] | index($id) != null)' >/dev/null

second=$(stripe_curl -X POST "$base/v1/customers" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  --data 'email=bea@fernworks.example&name=Bea')
second_id=$(echo "$second" | jq -er '.id')

page=$(stripe_curl "$base/v1/customers?limit=1")
echo "$page" | jq -e --arg id "$second_id" '.has_more == true and .data[0].id == $id' >/dev/null
cursor=$(echo "$page" | jq -er '.data[0].id')
older=$(stripe_curl "$base/v1/customers?limit=1&starting_after=$cursor")
echo "$older" | jq -e --arg id "$id" '.data[0].id == $id' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 5,
    "messagesBefore": 3,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Stripe API 2026-09-30.endive",
        "environment": {
            "label": "Acme Stripe",
            "manifest": "environments/acme-stripe.yaml",
            "messages": 3,
        },
        "integration": "stripe",
        "modes": {},
        "operationLabels": {
            "read": "List events and customers",
            "write": "Create a customer",
            "persistence": "Read the customer back",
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
