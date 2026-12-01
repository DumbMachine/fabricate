# Freshdesk contract provenance

Freshdesk publishes no OpenAPI document (Freshworks has said so on its
community forum, and third-party specs are unofficial). `openapi.json` is a
curated contract written from the API v2 reference at
https://developers.freshdesk.com/api/ (retrieved 2026-12-01). Its operation
ids equal the tool names of Krucible's `freshdesk` toolkit connection, which
was written from the same reference.

Behavior follows the reference: list endpoints return bare JSON arrays with
page/per_page; the default ticket list covers tickets created in the last 30
days; filter search takes the whole query in double quotes, single-quoted
strings, inclusive `>`/`<`, AND/OR and parentheses, 30 results per page and
pages 1-10, and has no free-text ticket search; notes are private by
default; API key authentication is basic auth with the key as the username.
