# HighLevel contract provenance

`openapi.json` bundles four official HighLevel app documents from
[`GoHighLevel/highlevel-api-docs`](https://github.com/GoHighLevel/highlevel-api-docs)
at commit `0af86a4cbd48c66a4071c7e509d1079f9f10ed17`, the commit Krucible's
HighLevel preset pins: `apps/contacts.json`, `apps/conversations.json`,
`apps/opportunities.json` and `apps/calendars.json`, with the
`common/common-schemas.json` they reference by file. The bundle uses the same
algorithm as `internal/openapi/bundle` and Krucible's
`scripts/openapi_bundle.py`, written as UTF-8 (the YAML loader rejects JSON
surrogate escapes).

- SHA-256 of the bundle: `30d386e584a9e281d428ecca1872688f3e530e019ae2311b04808a9c90c377c5`

prepare keeps the 15 implemented operations, drops a schema-level `examples`
object and `type: any`, which the vendor documents use but OpenAPI does not
allow.

Behavior that follows HighLevel:

- Every request carries a `Version` header with the value its operation
  declares: `2021-04-15` for conversations and calendars, `2021-07-28` for
  contacts and opportunities. A missing or different value is rejected.
- Errors are `{"statusCode": n, "message": "..."}`; a missing record is a 400
  ("Contact not found"); another location's id is a 403.
- Contact search takes `query` and `filters` (`eq`, `not_eq`, `contains`,
  `exists`); creating a contact whose email or phone already exists fails
  with `meta.contactId`; updating answers `{"succeded": true, ...}` (sic).
- An SMS needs a phone and no SMS DND; an email needs an email address.
  Sending opens a conversation when the contact has none and marks it read.
- An opportunity's stage must belong to its pipeline.
- Calendar events need one of `calendarId`, `userId`, `groupId`; times are
  epoch milliseconds. Rescheduling refuses a slot that overlaps another
  booked appointment on the calendar unless `ignoreFreeSlotValidation`.

Open question: the published schema returns a conversation's messages as
`{lastMessageId, nextPage, messages}`. Some integrations report the live API
nesting that object under `messages`; the sandbox follows the published
schema until that is confirmed against the live API.
