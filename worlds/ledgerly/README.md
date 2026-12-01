# Ledgerly support world

Ledgerly is a fictional US neobank for freelancers and small businesses. This
world tests support agents: can they answer customers correctly from the help
desk, the knowledge base and internal docs, escalate what isn't theirs to
decide, and keep a correction once they are given one?

`pack.yaml` is the only hand-written file. Everything else is generated:

```sh
go run ./cmd/supportgen worlds/ledgerly/pack.yaml
```

| File | What |
| --- | --- |
| `zendesk.json` | Zendesk: 600 customers (plan, account, KYC and card status on the user), 2,000 answered tickets, macros, Help Center articles |
| `zohodesk.json` | The same company on Zoho Desk: contacts, accounts, tickets, threads, internal notes, KB articles (internal ones agent-only) |
| `intercom.json` | Intercom: contacts with plan attributes, teams, closed conversations with replies and notes, help center articles, an internal article for agent-only policy |
| `freshdesk.json` | Freshdesk: contacts and companies, tickets with conversations and private notes, solution articles (an agents-only folder), canned responses |
| `helpscout.json` | Help Scout: customers with properties, closed conversations with threads, saved replies (Help Scout Docs is a separate API; policy is in Drive) |
| `drive.json` | Google Drive "Support Policies": the wire fee memo, the pricing sheet, the escalation runbook |
| `ledgerly-<desk>.yaml` | Environments, one per help desk (zendesk, zoho-desk, intercom, freshdesk, helpscout), each with Drive |
| `*.timeline.yaml` | The same 150 new customer tickets over 5 days (30 a day) for each desk, for `fab timeline apply` |
| `answers.json` | The hidden answer key: per new ticket, the facts a correct reply states (for this customer's plan), claims that make it wrong, whether to escalate, and the corrections the support lead gives |

```sh
fab run worlds/ledgerly/ledgerly-zendesk.yaml --proxy -- <your agent>
fab timeline apply worlds/ledgerly/ledgerly-zendesk.yaml --day 1
```

Tiers in the feed: simple (52), lookup (37, answer depends on the customer's
plan), multihop (24, needs the customer record), needle (20, one paragraph in
one article, or a policy that changed), escalate (17).

Planted problems are listed at the top of `pack.yaml`. The main one: the
international wire fee changed to $45 on 2026-11-15, but the public article
and the live macro still say $35, and old tickets say $30 or $35. Only the
Drive memo is current.

Grading is deterministic and context-free: a reply that mentions another
plan's value (telling a Standard customer that Plus has a 0% fee) counts as
stating it.
