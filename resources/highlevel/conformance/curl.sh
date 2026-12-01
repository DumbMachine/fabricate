#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_HIGHLEVEL_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_HIGHLEVEL_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_HIGHLEVEL_URL:-}" ]; then
    echo "FAB_HIGHLEVEL_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_HIGHLEVEL_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://services.leadconnectorhq.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

auth=(-H "Authorization: Bearer $token" -H "Content-Type: application/json")
v0728=(-H "Version: 2021-07-28")
v0415=(-H "Version: 2021-04-15")
location="bsd7Q2mK4xVnLp9RtW3c"

read_json() {
  curl "${curl_opts[@]}" "${auth[@]}" "$@"
}

unread=$(read_json "${v0415[@]}" "$base/conversations/search?locationId=$location&status=unread")
echo "$unread" | jq -e '.total == 2' >/dev/null
echo "$unread" | jq -e '.conversations[0].id == "conv_maya"' >/dev/null

thread=$(read_json "${v0415[@]}" "$base/conversations/conv_maya/messages")
echo "$thread" | jq -e '.messages[0].body | contains("Tuesday morning")' >/dev/null

# Without its Version header HighLevel rejects the call.
probe_opts=()
for opt in "${curl_opts[@]}"; do
  [ "$opt" = "--fail" ] || probe_opts+=("$opt")
done
status=$(curl "${probe_opts[@]}" -o /dev/null -w '%{http_code}' "${auth[@]}" "$base/contacts/ctc_maya")
test "$status" = "400"

moved=$(read_json "${v0415[@]}" -X PUT "$base/calendars/events/appointments/evt_maya_cleaning" \
  -d '{"startTime":"2026-12-08T17:00:00Z","endTime":"2026-12-08T18:00:00Z"}')
echo "$moved" | jq -e '.startTime == "2026-12-08T17:00:00Z"' >/dev/null

sent=$(read_json "${v0415[@]}" -X POST "$base/conversations/messages" \
  -d '{"type":"SMS","contactId":"ctc_maya","message":"You are moved to Tue Dec 8 at 11:00 AM."}')
echo "$sent" | jq -e '.conversationId == "conv_maya"' >/dev/null

conversation=$(read_json "${v0415[@]}" "$base/conversations/conv_maya")
echo "$conversation" | jq -e '.unreadCount == 0 and .lastMessageDirection == "outbound"' >/dev/null

appointment=$(read_json "${v0415[@]}" "$base/calendars/events/appointments/evt_maya_cleaning")
echo "$appointment" | jq -e '.event.startTime == "2026-12-08T17:00:00Z"' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 8,
    "messagesBefore": 7,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "HighLevel API 2021-07-28",
        "environment": {
            "label": "BrightSmile front desk",
            "manifest": "environments/acme-highlevel.yaml",
            "messages": 7,
        },
        "integration": "highlevel",
        "modes": {},
        "operationLabels": {
            "read": "Read unread texts",
            "write": "Reschedule and reply",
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
