#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_DATADOG_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_DATADOG_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_DATADOG_URL:-}" ]; then
    echo "FAB_DATADOG_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_DATADOG_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://api.datadoghq.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

auth=(-H "DD-API-KEY: $token" -H "DD-APPLICATION-KEY: $token" -H "Content-Type: application/json")

read_json() {
  curl "${curl_opts[@]}" "${auth[@]}" "$@"
}

alerting=$(read_json "$base/api/v1/monitor?monitor_tags=service:checkout-api")
echo "$alerting" | jq -e '[.[] | select(.overall_state == "Alert")] | length == 2' >/dev/null

logs=$(read_json -X POST "$base/api/v2/logs/events/search" \
  -d '{"filter":{"query":"service:checkout-api status:error","from":"now-30m","to":"now"},"page":{"limit":3}}')
echo "$logs" | jq -e '.data | length == 3' >/dev/null
echo "$logs" | jq -e '.data[0].attributes.message | contains("Timeout calling tax-service")' >/dev/null

# Without an application key Datadog refuses the call.
probe_opts=()
for opt in "${curl_opts[@]}"; do
  [ "$opt" = "--fail" ] || probe_opts+=("$opt")
done
if [ "$mode" = "direct" ]; then
  status=$(curl "${probe_opts[@]}" -o /dev/null -w '%{http_code}' -H "DD-API-KEY: $token" "$base/api/v1/monitor")
  test "$status" = "403"
fi

created=$(read_json -X POST "$base/api/v2/incidents" \
  -d '{"data":{"type":"incidents","attributes":{"title":"Checkout 504s after tax engine rollout","customer_impacted":true,"fields":{"severity":{"type":"dropdown","value":"SEV-2"}}}}}')
incident_id=$(echo "$created" | jq -r '.data.id')
test -n "$incident_id"

read_json -X PATCH "$base/api/v2/incidents/$incident_id" \
  -d '{"data":{"type":"incidents","attributes":{"fields":{"state":{"type":"dropdown","value":"resolved"}}}}}' >/dev/null

persisted=$(read_json "$base/api/v2/incidents/$incident_id")
echo "$persisted" | jq -e '.data.attributes.fields.state.value == "resolved" and .data.attributes.resolved != null' >/dev/null

incidents=$(read_json "$base/api/v2/incidents")
echo "$incidents" | jq -e '.data | length == 2' >/dev/null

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
        "api": "Datadog API v1 and v2",
        "environment": {
            "label": "Acme checkout incident",
            "manifest": "environments/acme-datadog.yaml",
            "messages": 1,
        },
        "integration": "datadog",
        "modes": {},
        "operationLabels": {
            "read": "Read alerts and logs",
            "write": "Open and resolve an incident",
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
