# Stripe contract provenance

Curated from the official Stripe OpenAPI 3 document:

- Repository: https://github.com/stripe/openapi
- File: `openapi/spec3.json`
- Revision: `6360907ca278d6aecff118df90167e94aaba1437` (2026-11-06)
- API version: `2026-09-30.endive` (`info.version` at that revision)

`openapi.yaml` keeps only the operations this resource implements:

- `GetEvents`, `GetEventsId`
- `GetCustomers`, `PostCustomers`, `GetCustomersCustomer`, `PostCustomersCustomer`, `DeleteCustomersCustomer`
- `GetProducts`, `PostProducts`, `GetProductsId`, `PostProductsId`
- `PostPaymentIntents`, `GetPaymentIntentsIntent`
- `GetCharges`, `GetChargesCharge`
- `GetDisputes`, `GetDisputesDispute`, `PostDisputesDispute`, `PostDisputesDisputeClose`
- `PostFiles` (multipart, on `files.stripe.com`), `GetFilesFile`

Payment intents, charges, disputes and files are stored as their Stripe JSON
documents and returned whole. Test mode follows Stripe's documented test
behaviour: `pm_card_createDispute` and
`pm_card_createDisputeProductNotReceived` dispute the charge right after it
succeeds, and submitting evidence with `uncategorized_text` set to
`winning_evidence` or `losing_evidence` closes the dispute as won or lost
(Stripe does this asynchronously; the sandbox does it in the same request).
Uploads accept only `purpose=dispute_evidence`: PDF, JPEG or PNG up to 5 MB.

Wire names, list cursors, and error fields follow that document. Bracket
query keys such as `created[gte]` and `types[]` are spelled as parameter
names so the strict server binds the form Stripe actually sends. The upstream
file expresses those as `style: deepObject`.

The pinned spec no longer has `Product.type`. This resource still returns
`type: "service"` because the billing feed reads that field. Customer and
product responses include the fields that feed reads and the simple defaults
needed to round-trip them. They do not include the rest of the live object
(address, invoice settings, prices, tax, and similar).

Stripe's live API returns events only from the last 30 days. List and retrieve
apply that window against the injected clock.
