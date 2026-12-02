#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_SLACK_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_SLACK_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_SLACK_URL:-}" ]; then
    echo "FAB_SLACK_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_SLACK_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://slack.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

auth=(-H "Authorization: Bearer $token")

read_json() {
  curl "${curl_opts[@]}" "${auth[@]}" "$@"
}

auth_test=$(read_json "$base/api/auth.test")
echo "$auth_test" | jq -e '.ok == true and .user == "val" and .user_id == "U-val" and .team_id == "T-acme"' >/dev/null

users=$(read_json "$base/api/users.list")
echo "$users" | jq -e '[.members[].profile.email] | sort == ["aisha@acme.example","iris@acme.example","leo@acme.example","nina@acme.example","ravi@acme.example","sam@acme.example","val@acme.example"]' >/dev/null

channels=$(read_json "$base/api/conversations.list")
echo "$channels" | jq -e '[.channels[].id] | sort == ["C-finance","C-fulfillment","C-hiring","C-incidents","C-support"]' >/dev/null

history=$(read_json "$base/api/conversations.history?channel=C-fulfillment")
echo "$history" | jq -e '.messages | length == 2' >/dev/null
echo "$history" | jq -e '[.messages[].text] | any(contains("#10482") and contains("SR10482AWB"))' >/dev/null
echo "$history" | jq -e '[.messages[].text] | any(contains("#10483"))' >/dev/null
echo "$history" | jq -e '[.messages[] | select(.user == "U-ravi") | .text] | any(contains("#10482"))' >/dev/null
echo "$history" | jq -e '[.messages[] | select(.user == "U-sam") | .text] | any(contains("#10483"))' >/dev/null

finance=$(read_json "$base/api/conversations.history?channel=C-finance")
echo "$finance" | jq -e '.messages[0].user == "U-aisha"' >/dev/null
echo "$finance" | jq -e '.messages[0].text | contains("rfnd_Acme10484") and contains("INV-4812") and contains("different")' >/dev/null

incidents=$(read_json "$base/api/conversations.history?channel=C-incidents")
echo "$incidents" | jq -e '[.messages[].text] | any(contains("contoso-eu"))' >/dev/null

posted=$(read_json -X POST "$base/api/chat.postMessage" -H "Content-Type: application/json" \
  -d '{"channel":"C-fulfillment","text":"Dock check for #10482, AWB SR10482AWB."}')
echo "$posted" | jq -e '.ok == true and .channel == "C-fulfillment"' >/dev/null
posted_ts=$(echo "$posted" | jq -r '.ts')
test -n "$posted_ts"

after=$(read_json "$base/api/conversations.history?channel=C-fulfillment")
echo "$after" | jq -e '.messages | length == 3' >/dev/null
echo "$after" | jq -e --arg ts "$posted_ts" '[.messages[].ts] | index($ts) != null' >/dev/null
echo "$after" | jq -e '[.messages[].text] | any(contains("Dock check"))' >/dev/null

# Direct messages: posting to a user id opens the DM, which then lists as an im.
dm=$(read_json -X POST "$base/api/chat.postMessage" -H "Content-Type: application/json" \
  -d '{"channel":"U-aisha","text":"Refund rfnd_Acme10484 is ready."}')
echo "$dm" | jq -e '.ok == true and (.channel | startswith("D")) and .message.user == "U-val"' >/dev/null
dm_id=$(echo "$dm" | jq -r '.channel')
read_json "$base/api/conversations.list?types=im" | jq -e --arg id "$dm_id" '[.channels[] | select(.is_im == true and .user == "U-aisha") | .id] == [$id]' >/dev/null
read_json -X POST "$base/api/conversations.open" -d "users=U-aisha" | jq -e --arg id "$dm_id" '.ok == true and .already_open == true and .channel.id == $id' >/dev/null
read_json "$base/api/users.lookupByEmail?email=aisha@acme.example" | jq -e '.ok == true and .user.id == "U-aisha"' >/dev/null
read_json "$base/api/users.lookupByEmail?email=nobody@acme.example" | jq -e '.ok == false and .error == "users_not_found"' >/dev/null
# A scenario user's own token acts as that user, also through the proxy.
curl "${curl_opts[@]}" -H "Authorization: Bearer xoxp-fab-aisha" "$base/api/auth.test" | jq -e '.ok == true and .user_id == "U-aisha"' >/dev/null
curl "${curl_opts[@]}" -H "Authorization: Bearer xoxp-fab-aisha" -X POST "$base/api/chat.postMessage" -H "Content-Type: application/json" \
  -d '{"channel":"U-val","text":"Thanks, refund noted."}' | jq -e '.ok == true and .message.user == "U-aisha" and (.channel | startswith("D"))' >/dev/null
# A method the sandbox lacks answers like Slack: HTTP 200 with unknown_method.
read_json -X POST "$base/api/reactions.add" -d "name=eyes" | jq -e '.ok == false and .error == "unknown_method"' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 3,
    "messagesBefore": 2,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed", "directMessages": "passed", "userTokens": "passed", "unknownMethod": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Slack Web API v2",
        "environment": {
            "label": "Acme Slack",
            "manifest": "environments/acme-slack.yaml",
            "messages": 2,
        },
        "integration": "slack",
        "modes": {},
        "operationLabels": {
            "read": "Read fulfillment history",
            "write": "Post a channel message",
            "persistence": "Confirm history contains it",
            "directMessages": "Open a direct message and list it",
            "userTokens": "Post as another user with their own token",
            "unknownMethod": "Unknown method answers like Slack",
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
