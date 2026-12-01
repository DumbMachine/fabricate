# SendGrid contract provenance

`openapi.yaml` is the unmodified official Twilio SendGrid mail OpenAPI document
from [`twilio/sendgrid-oai`](https://github.com/twilio/sendgrid-oai)
`spec/yaml/tsg_mail_v3.yaml`, retrieved 2026-08-27. This is the mail slice of
the published spec, stored in full.

| File | SHA-256 |
| --- | --- |
| `openapi.yaml` | `a61b6991da8bf03c3ffc2ef5e214ac596079f33eb119f5b356a86ae1f5a8bed3` |

The stored document stays unmodified. `POST /v3/mail/send` returns 202 with an
empty body, matching SendGrid.

## Deliverability, templates and Marketing Campaigns

These four documents are unmodified from `twilio/sendgrid-oai` `spec/yaml/` at
commit `51a0dee5a218634f0775cdc589e3d728136674de`, the commit Krucible's
SendGrid preset pins. prepare merges them with `openapi.yaml` and keeps only the
implemented operation ids.

| File | SHA-256 |
| --- | --- |
| `tsg_suppressions_v3.yaml` | `fd01a20cac1c800f606978eeb70d013eaae3591c5643d22343183279ab2592e9` |
| `tsg_templates_v3.yaml` | `c2edabb7294d2e84f264943ef472ebc2e4a0d88954c70737bc19b7ede2476f57` |
| `tsg_mc_contacts_v3.yaml` | `18a5eaf4ae27bfd6e3a4a6532f821b40bd4e39eba2169bc8d950403cad954f46` |
| `tsg_mc_lists_v3.yaml` | `135a6af3d97efc3187abc3e7948970037d06145ebbd4fc71b7ff3fd1bdc3d7d8` |

Behavior that follows SendGrid: suppression lookups return an array (empty
when the address is not suppressed); a global-unsubscribe lookup returns `{}`
for an address that is not unsubscribed; deleting a bounce answers 204;
`GET /v3/templates` lists legacy templates unless `generations` asks for
dynamic ones, and omits version bodies; mail send rejects an unknown
`template_id`; `PUT /v3/marketing/contacts` answers 202 with a `job_id`
(applied at once here) and upserts by email; searching by email answers 404
when nothing matches. The suppression document marks `Accept` required, but
SendGrid answers without it, so a missing `Accept` defaults to JSON.
