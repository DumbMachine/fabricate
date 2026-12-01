# Zoho Desk contract provenance

`openapi.json` bundles the official Zoho Desk OpenAPI modules from
[`zoho/zohodesk-oas`](https://github.com/zoho/zohodesk-oas) `v1.0/` at commit
`1e77db20ed01b73c52b7b9bd0ade97be8acfa611`. The modules reference each other
by file (`./Common.json#/components/...`); `internal/openapi/bundle` copies
every referenced component into one self-contained document:

```sh
go run ./internal/openapi/bundle -dir <zohodesk-oas>/v1.0 -out resources/zohodesk/openapi.json \
  Ticket.json Thread.json TicketComment.json TicketTag.json Contact.json Account.json \
  Search.json Agent.json Department.json Article.json
```

- SHA-256 of the bundle: `5a60f62b9b1a81a7e12fd65003f920e571fa8586b48dc865e2ca616613c6afe4`
- Entry modules: Ticket, Thread, TicketComment, TicketTag, Contact, Account,
  Search, Agent, Department, Article (152 paths)

The vendor documents are OAS 3.1. prepare rewrites them to 3.0.3 for
oapi-codegen, keeps only the implemented operations, makes response schemas
free-form (handlers write Zoho's JSON directly), and repairs values Go
validators reject on every request: Java-only regex classes
(`\P{InBasicLatin}`), `style: simple` on query parameters, and defaults whose
type disagrees with the schema.

Every call must carry `orgId` (header, or query as the spec declares). The
sandbox accepts `Zoho-oauthtoken <token>` and the `Bearer <token>` the
Fabricate proxy injects.
