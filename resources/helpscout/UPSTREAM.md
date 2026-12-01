# Help Scout contract provenance

Help Scout publishes no OpenAPI document for its Inbox (Mailbox) API 2.0.
`openapi.json` is a curated contract written from
https://developer.helpscout.com/mailbox-api/ (retrieved 2026-12-01) and
cross-checked against Sim's Help Scout tools. Its operation ids equal the
tool names of Krucible's `helpscout` toolkit connection.

Behavior follows the reference: HAL responses (`_embedded`, `page`,
`_links`); the conversation list defaults to active conversations; search
takes Help Scout's query syntax (`(body:"refund" AND tag:"vip")`, free
words, AND/OR/NOT, `*` wildcards); replies require the customer; writes
answer 201 with a `Resource-ID` header (or 204) and no body; conversation
changes are JSON patch operations. Apps authenticate with their id and
secret at `POST /v2/oauth2/token` (client credentials), which this resource
answers on the API host; tokens last two days. Help Scout Docs (the
knowledge base) is a separate API on another host and is not modelled.
