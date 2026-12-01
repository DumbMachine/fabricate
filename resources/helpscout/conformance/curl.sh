#!/usr/bin/env bash
# Help Scout Inbox API 2.0 conformance: mint a token with app credentials,
# search, reply, and read back, over loopback (direct) or api.helpscout.net.
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi
: "${FAB_HELPSCOUT_TOKEN:?FAB_HELPSCOUT_TOKEN is required}"
if [ "$mode" = "direct" ]; then
  base=${FAB_HELPSCOUT_URL:?FAB_HELPSCOUT_URL is required in direct mode}
  base=${base%/}
  curl_opts=(-sS --fail)
else
  base="https://api.helpscout.net"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

# Apps exchange their id and secret for a two-day access token.
token=$(curl "${curl_opts[@]}" -X POST "$base/v2/oauth2/token" -d grant_type=client_credentials -d client_id=app -d client_secret=secret | jq -r .access_token)
call() {
  curl "${curl_opts[@]}" -H "Authorization: Bearer $token" -H "Content-Type: application/json" "$@"
}

call "$base/v2/users/me" | jq -e '.email == "val@acme.example"' >/dev/null
call -G "$base/v2/conversations" --data-urlencode 'status=all' --data-urlencode 'query=(body:"INV-4812")' | jq -e '.page.totalElements == 1 and ._embedded.conversations[0].id == 101' >/dev/null
reply=$(curl "${curl_opts[@]}" -H "Authorization: Bearer $token" -H "Content-Type: application/json" -o /dev/null -D - -X POST "$base/v2/conversations/102/reply" -d '{"customer":{"id":32},"text":"Re-upload the IdP metadata after rotating the certificate."}')
echo "$reply" | grep -qi '^resource-id:'
call "$base/v2/conversations/102/threads" | jq -e '._embedded.threads[0].type == "reply" and (._embedded.threads[0].body | test("IdP metadata"))' >/dev/null

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {"messagesAfter": 2, "messagesBefore": 1, "operations": {"read": "passed", "write": "passed", "persistence": "passed"}, "status": "passed"}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "Help Scout Inbox API 2.0",
        "environment": {"label": "Acme Help Scout", "manifest": "environments/acme-helpscout.yaml", "messages": 3},
        "integration": "helpscout",
        "modes": {},
        "operationLabels": {"read": "Search conversations", "write": "Reply to the SSO conversation", "persistence": "Confirm persistence"},
        "verification": {"kind": "curl", "label": "HTTP client", "client": os.environ.get("FAB_COMPATIBILITY_CLIENT", "curl"), "title": "HTTP API verification"},
    }
    try:
        with open(path, encoding="utf-8") as fh:
            report = json.load(fh)
    except FileNotFoundError:
        pass
    report["modes"][mode] = mode_report
    report["testedAt"] = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"
    report["testedCommit"] = os.environ.get("FAB_COMPATIBILITY_COMMIT", "unknown")
    with open(path, "w", encoding="utf-8") as fh:
        json.dump(report, fh, indent=2)
        fh.write("\n")
print(json.dumps({"mode": mode, **mode_report}))
PY
