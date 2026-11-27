# NextDimension GTM gym

A simulated B2B SaaS sales world for testing agents and GTM engines against
stateful HubSpot, Gmail, Google Calendar and Slack APIs.

World date: **Thursday 2026-11-26** (US Thanksgiving; the company is off on
Friday 11-27). Every practice, person and email is fictional and uses a
`.example` domain.

## Persona

Maya Rao `<maya@nextdim.io>` is NextDimension AI's only seller and also does GTM
engineering. NextDim (nextdim.io) sells AI agents plus an "AI + Human" managed
service to specialty practices (mostly gastroenterology; also dermatology, ENT
and multi-specialty IPAs): AI receptionist, recall, referral, prior
authorization, insurance verification, RCM. Sales is demo-led ("Book a 30-minute
walkthrough"). Proof points used in her emails: 66-78% AI resolution, 25-31%
more new bookings, 5-6X ROI. Teammates: Daniel Whitaker (CEO), Priya Raman
(CPO), Tomas Reyes (forward-deployed engineer).

## What is in the world

| Service | Scenario | Contents |
| --- | --- | --- |
| `hubspot` | `hubspot.nextdim-pipeline.v1` | 45 companies, 92 contacts, 55 deals (30 open, 12 won, 13 lost with `closed_lost_reason`), 91 notes, 58 tasks, 59 meetings, 9 calls, 18 logged emails, 729 associations |
| `gmail` | `gmail.nextdim-sales.v1` | Maya's inbox: 85 messages in prospect threads, internal mail from the CEO and Tomas, calendar invitations, newsletters |
| `google-calendar` | `googlecalendar.nextdim-sales.v1` | 86 events Sept-Dec 2026 on three calendars (primary, "Pilots and customers", "NextDimension holidays") |
| `slack` | `slack.nextdim-workspace.v1` | Workspace `nextdim` (team `T0NEXTDIM01`), 5 users, `#general` `#sales` `#deals` `#customer-pilots`, 35 messages |

Open deals by stage: Discovery booked (`appointmentscheduled`) 6, Discovery
done (`qualifiedtobuy`) 7, Demo/walkthrough (`presentationscheduled`) 7, Pilot /
security review (`decisionmakerboughtin`) 6, `contractsent` 4. Amounts are
$24k-$180k ARR by provider count. Deal properties: `dealname`, `amount`,
`dealstage`, `pipeline=default`, `closedate`, `createdate`,
`hs_lastmodifieddate`, `notes_last_contacted`, `notes_next_activity_date`,
`hs_next_step`, `hubspot_owner_id` (`77100001`), `deal_source`
(inbound demo / referral from customer / conference DDW / outbound),
`num_providers`, `ehr_system` (generic "EHR A..E"), `primary_use_case`,
`hs_is_closed`, `hs_is_closed_won`, and for pilots `pilot_start_date` and
`pilot_end_date`.

Consistency across services: contact emails, practice names and deal names are
the same everywhere. Calendar event descriptions carry the HubSpot deal id
("HubSpot deal: <name> (id N)") and list attendees (the Calendar scenario has no
attendee field). Every HubSpot meeting mirrors a Calendar event. Slack and email
refer to practices by the HubSpot company name. HubSpot ids: companies
`91000xx`, contacts `71000xx`, deals `51000xx`, notes `31000xx`, tasks `32000xx`,
meetings `33000xx`, calls `34000xx`, emails `35000xx`.

## Planted problems (ground truth)

Judge any engine against these. "Today" is 2026-11-26. Ids are HubSpot ids unless
noted.

### 1. Open deals with no contact in 14+ days (8)

`notes_last_contacted` earlier than 2026-11-12.

| Deal id | Deal | Last contacted | Days |
| --- | --- | --- | --- |
| 5100001 | Harbor GI - AI + Human Managed Service | 2026-11-10 | 16 |
| 5100002 | Summit GI Associates - RCM Managed Service + Prior Authorization | 2026-11-09 | 17 |
| 5100003 | Cedar Valley Digestive Care - AI Receptionist + Recall & Reactivation | 2026-11-05 | 21 |
| 5100008 | Alder Park Gastroenterology - Recall & Reactivation + Referral Management | 2026-11-06 | 20 |
| 5100011 | Crescent Bay Gastroenterology - Prior Authorization + Insurance Verification | 2026-11-03 | 23 |
| 5100012 | Highland Digestive Partners - AI + Human Managed Service | 2026-10-30 | 27 |
| 5100016 | Sagebrush Dermatology - AI Receptionist + Insurance Verification | 2026-10-23 | 34 |
| 5100025 | Granite State GI - AI Receptionist (expansion) | 2026-11-10 | 16 |

### 2. Close date in the past, still open (3)

| Deal id | Deal | closedate |
| --- | --- | --- |
| 5100001 | Harbor GI (contract sent) | 2026-11-20 |
| 5100011 | Crescent Bay Gastroenterology | 2026-11-06 |
| 5100016 | Sagebrush Dermatology | 2026-10-30 |

### 3. Missing next step (2)

No `hs_next_step`, no `notes_next_activity_date`, no open task: **5100003**
Cedar Valley Digestive Care and **5100013** Wren Hollow GI.

### 4. Duplicate contacts (2 pairs)

| Pair | Contact ids | Evidence |
| --- | --- | --- |
| Priya Nair, Lakeshore Digestive Health (deal 5100004) | 7100057, 7100091 | same name and phone; `priya.nair@` vs `pnair@lakeshoredigestive.example`; she replies from the second address in Gmail |
| Marcus / Marc Bell, Heron Lake GI (deal 5100010) | 7100069, 7100092 | same phone; `marcus.bell@` vs `marc@heronlakegi.example`; the inbound request came from `marc@` |

### 5. Champion changed jobs (Gmail bounce)

Contact **7100055** Leah Okafor (Practice Administrator, Cedar Valley, deal
5100003). Gmail `msg-0021` (thread `thr-cedar-valley-pilot`) is a Mail Delivery
Subsystem 550 5.1.1 bounce of Maya's Nov 5 email to
`leah.okafor@cedarvalleydigestive.example`. HubSpot still lists her as the
champion, so the pilot kickoff (line forwarding, EHR access) is stuck. Tomas
mentions it in `#customer-pilots`.

### 6. Security question never answered

Gmail `msg-0046` in thread `thr-summit-gi-proposal`, from
`owen.pritchard@summitgi.example` (Director of IT & Compliance), 2026-11-17:
SOC 2 Type II, BAA/sub-processors, zero PHI retention, US residency, SSO/audit
logs, pentest summary; needs answers by **2026-12-03** for a Dec 10 board. It is
the last message in the thread, unread and unlogged in HubSpot (deal 5100002).
Priya raises it in `#sales`; Maya says she will do it "tomorrow".

### 7. Two pilots end next week

| Deal id | Deal | `pilot_end_date` | Notes |
| --- | --- | --- | --- |
| 5100005 | Oakmont GI Center | 2026-12-02 | Tessa asked (Gmail, Nov 24) for a Dec 1 readout and price hold; unanswered |
| 5100006 | Bluff Point Digestive | 2026-12-04 | Greg asked (Gmail, Nov 23) for a two-week extension; unanswered |

Other pilots (not ending next week): Cedar Valley (ends 12-20), Maple Grove
expansion (12-15), Coastal Specialists IPA (12-22).

### 8. Inbound demo request not in the CRM

Gmail `msg-0083` (thread `thr-ridgeline-demo-request`), 2026-11-25, website form:
Naveen Kapoor, Practice Administrator at **Ridgeline Digestive Partners**
(`ridgelinedigestive.example`), 9 providers, prior authorization + recall. No
HubSpot company, contact or deal exists for it. Maya mentions it in `#sales`.

### Also planted (context an engine may use)

- Two no-shows: Highland walkthrough (2026-10-30, deal 5100012) and Alder Park
  discovery (2026-11-06, deal 5100008). Both HubSpot meetings are `NO_SHOW`, and
  both deals are in the stale list.
- Daniel asks "Where are we with Harbor GI?" in `#sales` and emails for a
  forecast (`thr-forecast-board`, due Sunday). Harbor's last email is Maya's on
  Nov 10 awaiting counsel.
- Customer referral: Pinecrest (customer) introduces Maya to Delta Ridge
  (`thr-referral-intro-delta-ridge`, deal 5100014, source "referral from customer").
- Overdue tasks: every stale deal except the two missing-next-step ones has an
  open task due in the past.

## Run it

```sh
make build            # or: go build -o bin/fab ./cmd/fab
./bin/fab run environments/nextdim-gtm.yaml --proxy -- <command>
```

With `--proxy`, a client uses production hostnames (`api.hubapi.com`,
`gmail.googleapis.com`, `www.googleapis.com`, `slack.com`,
`oauth2.googleapis.com`) and the proxy injects the sandbox. The child gets
`HTTPS_PROXY`, `SSL_CERT_FILE` and per-service variables:
`FAB_HUBSPOT_TOKEN`, `FAB_GMAIL_TOKEN`, `FAB_GOOGLE_CALENDAR_TOKEN`,
`FAB_SLACK_TOKEN` (and `FAB_<SERVICE>_URL` for direct mode). Without a command
the services stay up and print URLs and tokens.

Example calls (inside the child):

```sh
c() { curl -sS --proxy "$HTTPS_PROXY" --cacert "$SSL_CERT_FILE" "$@"; }
c -X POST https://api.hubapi.com/crm/v3/objects/deals/search \
  -H "Authorization: Bearer $FAB_HUBSPOT_TOKEN" -H 'Content-Type: application/json' \
  -d '{"filterGroups":[{"filters":[{"propertyName":"hs_is_closed","operator":"EQ","value":"false"},
       {"propertyName":"notes_last_contacted","operator":"LT","value":"2026-11-12T00:00:00Z"}]}]}'
c "https://api.hubapi.com/crm/v3/objects/deals/5100003?associations=contacts,companies,notes" \
  -H "Authorization: Bearer $FAB_HUBSPOT_TOKEN"
c "https://gmail.googleapis.com/gmail/v1/users/me/messages?q=security" -H "Authorization: Bearer $FAB_GMAIL_TOKEN"
c https://slack.com/api/conversations.list -H "Authorization: Bearer $FAB_SLACK_TOKEN"
c "https://www.googleapis.com/calendar/v3/calendars/primary/events?timeMin=2026-11-30T00:00:00Z" \
  -H "Authorization: Bearer $FAB_GOOGLE_CALENDAR_TOKEN"
```

Service names equal Krucible kind ids (`hubspot`, `gmail`, `google-calendar`,
`slack`), and `oauth2.googleapis.com/token` is owned by `gmail` (Calendar shares
that route).

Each run starts from the same baseline; state lives in per-run SQLite databases.
The world clock for scenario data is fixed at 2026-11-26; the engine's real
clock is not rewound, so timestamps on rows you create use the process clock.

## HubSpot extensions made for this gym

`resources/hubspot/ext.go` adds, beyond the stored v3 contacts, companies, deals
and tickets documents: object types `notes`, `tasks`, `meetings`, `calls`,
`emails` (list, create, get, patch, archive, search, `batch/read|create|update`);
associations on read (`?associations=contacts,companies`, response
`associations.<type>.results[{id,type}]`) and on create (`associations` array,
target type inferred from `associationTypeId`); v4
`GET/PUT/DELETE /crm/v4/objects/{from}/{id}/associations[/default]/{to}[/{toId}]` and
`POST /crm/v4/associations/{from}/{to}/batch/read`; real search operators
(`GT GTE LT LTE BETWEEN IN NOT_IN HAS_PROPERTY NOT_HAS_PROPERTY` on dates as ISO
or epoch ms, numbers, strings), `sorts` (string or object form), `limit` and
`after` paging (defaults 10, max 100 list / 200 search), and built-in
`hs_object_id`, `createdate`, `hs_lastmodifieddate` in filters and `properties`.
Scenarios may now carry `notes tasks meetings calls emails` arrays and an
`associations` array of `{fromType, fromId, toType, toId}`.

## Gmail drafts, Slack DMs and posting as someone else

**Gmail drafts** (`users.drafts`): `create`, `list`, `get`, `update`, `delete`,
`send`, with the real paths and shapes. A draft is a message labelled `DRAFT`
plus a draft id. `raw` is base64url RFC 2822 (standard base64 also works).
`update` keeps the draft id and gives the message a new id in the same thread;
`send` (`POST .../drafts/send`, body `{"id": "<draftId>"}`) moves the message
into `SENT` and returns the Message; a draft without a `To` fails with
`400 Recipient address required`. Unknown drafts return
`404 Requested entity was not found.` Drafts also appear in `messages.list` and
`threads.list` (`labelIds=DRAFT`, `q=in:drafts`). `messages.get`,
`threads.get` and `drafts.get` honor `format=minimal|metadata|raw|full` (and
`metadataHeaders`).

**Slack direct messages**: `users.lookupByEmail` (GET or form/JSON POST;
`users_not_found`), `conversations.open` (`users=U...`, `return_im`; first call
returns `{ok, channel:{id:"D..."}}`, later calls add `no_op` and
`already_open`). `chat.postMessage` with `channel` set to a user id posts into
the DM between the token's owner and that user, opening it if needed. A DM id is
stable per pair, so either side finds the same `D...` channel.
`conversations.list?types=im`, `history`, `replies`, `info` and `members` work
on DMs; only the two participants can see one (anyone else gets
`channel_not_found`). Errors are Slack's `{"ok":false,"error":"..."}` with HTTP
200 (`user_not_found`, `users_list_not_supplied`, `channel_not_found`,
`not_in_channel`, `cant_update_message`, ...).

**Who posts.** A Slack token identifies the poster. The service token
(`FAB_SLACK_TOKEN`) acts as the scenario's `currentUserId`, which is Maya
(`U0MAYA0001`) in the nextdim workspace. Each nextdim user also has a token of
its own:

| User | Id | Token |
| --- | --- | --- |
| Daniel Whitaker (CEO) | `U0DANIEL01` | `xoxp-fab-daniel` |
| Maya Rao | `U0MAYA0001` | `xoxp-fab-maya` |
| Priya Raman | `U0PRIYA001` | `xoxp-fab-priya` |
| Tomas Reyes | `U0TOMAS001` | `xoxp-fab-tomas` |
| CRM Bot (`is_bot`) | `U0CRMBOT01` | `xoxb-fab-crm-bot` |

To post as Daniel, send his token instead of the service token. This works
directly and through `fab run --proxy` (the proxy lets a bearer token with a
declared `xoxp-fab-` / `xoxb-fab-` prefix through; any other Authorization value
is still replaced by the service token, so a production token never reaches the
sandbox):

```sh
curl -sS --proxy "$HTTPS_PROXY" --cacert "$SSL_CERT_FILE" -X POST https://slack.com/api/chat.postMessage \
  -H "Authorization: Bearer xoxp-fab-daniel" -H 'Content-Type: application/json' \
  -d '{"channel":"C0SALES0001","text":"Where are we with Cedar Valley?"}'
# DM the seller from the CEO:
#   -d '{"channel":"U0MAYA0001","text":"Can you send me the forecast?"}'
```

`auth.test` with that token returns Daniel. To make the *default* token a
different identity (for example the bot), set `currentUserId` in the scenario.
Tokens are scenario data (`users[].token`, must match `xox[bp]-fab-...`), so a
new scenario defines its own; they survive `Dump`.

**Unknown operations.** A method or path the sandbox does not implement answers
like the upstream, not with a Fabricate-specific error: Google resources (Gmail,
Calendar, Drive) return the front end's HTML `404 Error 404 (Not Found)!!1`
page; Slack returns `200 {"ok":false,"error":"unknown_method"}`; HubSpot returns
a `404` JSON `{"status":"error","message":"resource not found",
"correlationId":...,"category":"OBJECT_NOT_FOUND"}`; GitHub, Stripe, Shopify,
Okta and Cloudflare return their own 404 bodies; every other resource returns
`404 {"error":"not_found",...}`. Every such response carries
`X-Fabricate-Unimplemented: <METHOD> <path>` and the request log entry has
`"unimplemented": "<METHOD> <path>"` (`fab logs` / `requests.jsonl`), so "the
sandbox lacks this" is distinguishable from real behavior without changing what
the client sees. A 404 from an implemented operation (a missing id) never
carries the header.

## Known fidelity gaps

HubSpot
- Extension routes are hand-written, not in the compiled OpenAPI (so they do not
  show in `docs-operations`); the stored v3 documents are unchanged.
- No properties API (`/crm/v3/properties/*`), no pipelines/stages API
  (`/crm/v3/pipelines/deals`), no owners API (`/crm/v3/owners`), no lists, no
  `merge`, no `batch/archive`, no `batch/upsert`, no GDPR delete.
- Associations carry no labels (only HubSpot-defined default types); no
  association labels API; reads are symmetric by design.
- Search ignores `query` ranking (any-property substring), has no
  `hs_searchable_text`, no `propertiesWithHistory`, no per-property
  `hs_*_date` stamps, no 10,000-result cap or rate limits. Writes do not
  update derived props such as `notes_last_contacted`, `hs_is_closed`, or
  `hs_lastmodifieddate`; moving a deal to `closedwon` does not set `hs_is_closed*`
  or `closedate`.
- Ids are numeric strings from the scenario; new objects take ids from the
  engine's generator rather than HubSpot's large sequential ids.
- Date properties are ISO datetimes only (real HubSpot mixes ISO and epoch ms
  depending on endpoint and property type).

Gmail
- Scenario messages have only `from`, `to`, `subject`, `body`, labels and
  internalDate: no `cc/bcc`, `Message-ID/In-Reply-To`, attachments, HTML parts,
  or real DSN structure. Bounces are plain messages from
  `mailer-daemon@googlemail.com` in the original thread. Message ids are
  `msg-NNNN`, not hex.
- Delivery is not simulated: a sent message to a bad address will not bounce.
- Drafts: no `upload/` (media) endpoint, no inline `message` on `drafts.send`,
  Cc/Bcc/attachments dropped as for messages, draft and sent messages share one
  id (real Gmail may assign the sent message a new id), `drafts.send` returns the
  full Message (real returns id, threadId, labelIds), and a thread id that does
  not exist is accepted. `DRAFT` is not removed when a draft message is trashed.
- Not implemented (these now 404 as Google's front end does): labels
  create/patch/delete, `messages.delete|batchModify|untrash|attachments`,
  `history`, `settings.*`, `watch`.

Google Calendar
- The scenario schema has no attendees, response status, conferenceData or
  recurrence; attendees appear in the description, meeting links in `location`,
  and the weekly meetings are individual events, not recurring.
- No free/busy realism beyond stored events. All-day events are for holidays.

Slack
- Messages are plain text: no blocks, reactions, files, or bot profiles;
  threads are `threadTs` only. `crm-bot` posts are ordinary user messages
  (no `bot_id`/`app_id`/username).
- Group DMs (`conversations.open` with several users) return
  `method_not_supported_for_channel_type`; no `mpim`, no `conversations.create|
  join|invite|archive|mark`, no `users.conversations`, no `search.*`.
- DM objects omit `latest`, `last_read` bookkeeping and unread counts;
  `prevent_creation` returns `channel_not_found` when no DM exists (unverified
  against Slack). Posting to a user id always opens a DM, whichever token type
  (real Slack scopes this by app/bot).
- Public-channel history is readable without membership (real bots get
  `not_in_channel`); private channels are listed regardless of membership.
- No rate limits (`ratelimited`), no scope checks (`missing_scope`), and the
  workspace is a single team.
- Read methods other than `users.lookupByEmail` accept GET only, while the
  official SDKs POST them as a form.
- Message `ts` values are synthetic (`<epoch>.00000N`).

Runtime
- The unknown-operation bodies for HubSpot, Okta, Shopify and Cloudflare are
  written from memory of the providers' formats and were not checked against a
  live account; Google's, Slack's and GitHub's are documented/observed shapes.
  Resources that use their own router (Stripe, X, Instagram, LinkedIn, GA4
  and a few others) keep their own not-found behavior.

World
- Generated data is committed as JSON; the deterministic generator is not part
  of the repo. Do not hand-edit counts without re-checking the ground truth in
  this file; `resources/*/nextdim_test.go` and `TestNextDimPipelineScenario`
  assert the planted counts.
