#!/usr/bin/env bash
set -euo pipefail

mode=${1:-direct}
if [ "$mode" != "direct" ] && [ "$mode" != "proxy" ]; then
  echo "usage: $0 <direct|proxy>" >&2
  exit 2
fi

token=${FAB_GITHUB_TOKEN:-}
if [ -z "$token" ]; then
  echo "FAB_GITHUB_TOKEN is required" >&2
  exit 1
fi

if [ "$mode" = "direct" ]; then
  if [ -z "${FAB_GITHUB_URL:-}" ]; then
    echo "FAB_GITHUB_URL is required in direct mode" >&2
    exit 1
  fi
  base=${FAB_GITHUB_URL%/}
  curl_opts=(-sS --fail)
else
  base="https://api.github.com"
  curl_opts=(-sS --fail --proxy "${HTTPS_PROXY:?HTTPS_PROXY is required in proxy mode}")
  if [ -n "${SSL_CERT_FILE:-}" ]; then
    curl_opts+=(--cacert "$SSL_CERT_FILE")
  fi
fi

auth=(-H "Authorization: Bearer $token" -H "Content-Type: application/json")

read_json() {
  curl "${curl_opts[@]}" "${auth[@]}" "$@"
}

user=$(read_json "$base/user")
echo "$user" | jq -e '.login == "acme-operator" and .id == 101' >/dev/null

rate=$(read_json "$base/rate_limit")
echo "$rate" | jq -e '.resources.core.limit == 5000 and .rate.limit == 5000 and .resources.core.remaining == 5000' >/dev/null

created=$(read_json -X POST "$base/repos/acme/web/issues" -d '{"title":"Conformance checkout note","body":"Created by conformance.","labels":["bug"]}')
echo "$created" | jq -e '.number == 9 and .title == "Conformance checkout note" and .user.login == "acme-operator"' >/dev/null

issues=$(read_json "$base/repos/acme/web/issues?state=all&sort=created&direction=desc&per_page=100")
echo "$issues" | jq -e '.[0].number == 9 and .[0].title == "Conformance checkout note"' >/dev/null

pull=$(read_json -X POST "$base/repos/acme/web/pulls" -d '{"title":"Conformance login fix","head":"fix-login","base":"main","body":"Conformance pull request.","draft":false}')
pull_number=$(echo "$pull" | jq -r '.number')
echo "$pull" | jq -e '.head.ref == "fix-login" and .base.ref == "main" and .draft == false' >/dev/null

pulls=$(read_json "$base/repos/acme/web/pulls?state=all&sort=created&direction=desc&per_page=100")
echo "$pulls" | jq -e --argjson number "$pull_number" '.[0].number == $number and .[0].title == "Conformance login fix"' >/dev/null

with_pull=$(read_json "$base/repos/acme/web/issues?state=all&sort=created&direction=desc&per_page=100")
echo "$with_pull" | jq -e --argjson number "$pull_number" '
  map(select(.number == $number)) | .[0].pull_request.html_url == "https://github.com/acme/web/pull/\($number)"
' >/dev/null

headers=$(mktemp)
trap 'rm -f "$headers"' EXIT
curl "${curl_opts[@]}" "${auth[@]}" -D "$headers" -o /dev/null \
  "$base/repos/acme/web/issues?state=all&sort=created&direction=desc&per_page=1"
grep -i '^link:' "$headers" | grep -q 'rel="next"'

python3 - "$mode" <<'PY'
import json, os, sys
from datetime import datetime, timezone

mode = sys.argv[1]
mode_report = {
    "messagesAfter": 16,
    "messagesBefore": 14,
    "operations": {"read": "passed", "write": "passed", "persistence": "passed"},
    "status": "passed",
}
path = os.environ.get("FAB_COMPATIBILITY_REPORT")
if path:
    report = {
        "api": "GitHub 2022-11-28",
        "environment": {
            "label": "Acme GitHub",
            "manifest": "environments/acme-github.yaml",
            "messages": 14,
        },
        "integration": "github",
        "modes": {},
        "operationLabels": {
            "read": "Read the viewer and rate limit",
            "write": "Create an issue and a pull request",
            "persistence": "List the new issue and pull request",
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
