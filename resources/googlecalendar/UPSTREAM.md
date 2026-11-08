# Google Calendar contract provenance

`openapi.yaml` is a curated OpenAPI 3.0.3 subset of Google's official Calendar
v3 Discovery document:

https://www.googleapis.com/discovery/v1/apis/calendar/v3/rest

- Discovery name: `calendar`
- Discovery version: `v3`
- Discovery revision: `20261102`
- SHA-256 of the Discovery document fetched on 2026-11-08:
  `72e223d32e51001d70e95ad3bafa1b8edfc5b332c44d1af83505bdb5e91a144c`
- Curation date: 2026-11-08

Google publishes Discovery, not OpenAPI. Fabricate converts the supported
methods the same way the Gmail resource does: keep the public paths on
`www.googleapis.com`, keep Discovery field names, and drop every method
outside the curated surface. Paths in Discovery are relative to
`https://www.googleapis.com/calendar/v3/` and are rewritten here to public
paths beginning with `/calendar/v3/`.

The curated methods are `calendar.calendarList.list`, `calendar.calendars.get`,
`calendar.events.list`, `calendar.events.get`, `calendar.events.insert`,
`calendar.events.patch`, and `calendar.events.delete`.

`syncToken` and `nextSyncToken` are not part of this contract. `events.list`
does not expand recurring events; `singleEvents=true` is accepted and is
required for `orderBy=startTime`, matching Discovery. Media upload, ACL, free/busy,
watch channels, and the rest of Calendar v3 are not advertised.
