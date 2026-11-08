#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_GOOGLECALENDAR_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_GOOGLECALENDAR_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_GOOGLECALENDAR_URL:-}" ]; then
    echo "FAB_GOOGLECALENDAR_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_GOOGLECALENDAR_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://www.googleapis.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

auth=(-H "Authorization: Bearer $token" -H "Content-Type: application/json")
oncall='c_4e8b2a91d0c64f17@group.calendar.google.com'

get_json() {
  curl "${curl_opts[@]}" -G "${auth[@]}" "$@"
}

post_json() {
  curl "${curl_opts[@]}" "${auth[@]}" "$@"
}

primary=$(get_json "$base/calendar/v3/calendars/primary")
echo "$primary" | jq -e '.id == "ops@acme.example"' >/dev/null

created=$(post_json -X POST "$base/calendar/v3/calendars/$oncall/events" \
  -d '{"summary":"Conformance page","start":{"dateTime":"2026-11-08T18:00:00Z"},"end":{"dateTime":"2026-11-08T18:30:00Z"}}')
created_id=$(echo "$created" | jq -r '.id')
test -n "$created_id" && test "$created_id" != "null"
echo "$created" | jq -e '.status == "confirmed" and .summary == "Conformance page"' >/dev/null

listed=$(get_json "$base/calendar/v3/calendars/$oncall/events" \
  --data-urlencode "updatedMin=2020-01-01T00:00:00Z" \
  --data-urlencode "orderBy=updated" \
  --data-urlencode "singleEvents=true" \
  --data-urlencode "showDeleted=false" \
  --data-urlencode "maxResults=250")
echo "$listed" | jq -e --arg id "$created_id" '.items | length == 3 and .[-1].id == $id' >/dev/null

page1=$(get_json "$base/calendar/v3/calendars/primary/events" \
  --data-urlencode "maxResults=1" \
  --data-urlencode "orderBy=updated" \
  --data-urlencode "singleEvents=true")
echo "$page1" | jq -e '.items[0].summary == "Acme offsite" and (.nextPageToken | type == "string")' >/dev/null
page_token=$(echo "$page1" | jq -r '.nextPageToken')
page2=$(get_json "$base/calendar/v3/calendars/primary/events" \
  --data-urlencode "maxResults=1" \
  --data-urlencode "orderBy=updated" \
  --data-urlencode "singleEvents=true" \
  --data-urlencode "pageToken=$page_token")
echo "$page2" | jq -e '.items[0].summary == "Sprint planning" and (.nextPageToken | not)' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 10,
    "messagesBefore": 9,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed", "page": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Google Calendar API v3",
        "environment": {
            "label": "Acme Google Calendar",
            "manifest": "environments/acme-googlecalendar.yaml",
            "messages": 9,
        },
        "integration": "googlecalendar",
        "modes": {},
        "operationLabels": {
            "read": "Resolve primary calendar",
            "write": "Insert event",
            "persistence": "List by updated",
            "page": "Page events",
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
