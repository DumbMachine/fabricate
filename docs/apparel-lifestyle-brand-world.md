# Apparel lifestyle brand world

Shared scenario facts for one invented Indian apparel and lifestyle brand, seen
from six APIs: Shopify, Razorpay, Shiprocket, Gupshup (WhatsApp), GA4, and Meta
Ads. Use the identifiers below exactly so an environment can join an order to
its payment, shipment, message, analytics row, and ad campaign without
translation.

This world is separate from [Acme](acme-world.md). It adds scenarios; it does
not change or replace any Acme or `food-publisher` scenario.

Everything here is invented. The brand has no coined name: its display name is
**Apparel Lifestyle Brand** and its key is `apparel-lifestyle-brand`. It is
not modelled on any real company's records. People, phone numbers, addresses,
and amounts are synthetic.

The frozen instant is the same as Acme's: **2026-08-26T12:00:00Z**. Handlers
take time from `httpresource.ServerDependencies.Clock`, never `time.Now()`.
Nothing in a scenario is dated after that instant, except items explicitly
marked as scheduled.

## The business

Apparel Lifestyle Brand (`apparel-lifestyle-brand.example`) designs cotton and
linen clothing, accessories, and home textiles, made with handloom and
block-print workshops. It is based in Pune.

- It sells on its own Shopify site and in four stores (Pune, Mumbai, Delhi,
  Bengaluru). The stores are background facts only; no sandbox holds store
  sales yet.
- Money is INR. Amounts below are rupees. Razorpay amounts are paise, which is
  rupees times 100. Meta Ads budgets are also in paise.
- Prices include tax. Shipping is free. Anchor orders carry no discount.
- About a third of site orders are cash on delivery (COD). COD orders have no
  Razorpay payment.
- Orders ship from warehouse **PNQ-1**, 14 Textile Estate, Hadapsar, Pune,
  MH 411013, IN.

## Calendar

| Dates | What happens |
| --- | --- |
| 2026-03-01 | Start of the data window. Summer Linen '26 launches. |
| 2026-07-01 to 2026-07-20 | End of Season Sale. |
| 2026-08-12 to 2026-08-28 | Rakhi gifting campaign. Rakhi is 2026-08-28, so it is live at the frozen instant. |
| 2026-09-01 | Festive '26 teaser ads scheduled to start. |
| 2026-09-10 | Festive '26 collection scheduled to launch. Diwali is 2026-11-08. |

## People

Staff, all `@apparel-lifestyle-brand.example`:

| Key | Name | Email | Role |
| --- | --- | --- | --- |
| meera | Meera Joshi | meera@ | Founder. Shopify shop owner. |
| kabir | Kabir Anand | kabir@ | Head of marketing. Approves campaigns and ad budget changes. |
| tanvi | Tanvi Shah | tanvi@ | Paid ads and analytics. Meta Ads and GA4. |
| rohan | Rohan Pillai | rohan@ | Customer messaging. WhatsApp campaigns and templates. |
| farah | Farah Sheikh | farah@ | Site operations and logistics. Shiprocket user, warehouse PNQ-1. |
| dev | Dev Malhotra | dev@ | Finance. Razorpay settlements and refunds. |

Customers on the anchor orders, all `@consumer.example`:

| Key | Name | Email | Phone | City |
| --- | --- | --- | --- | --- |
| ananya | Ananya Rao | ananya.rao@ | +91-98450-55101 | Bengaluru |
| imran | Imran Qureshi | imran.qureshi@ | +91-98390-55102 | Lucknow |
| kavya | Kavya Menon | kavya.menon@ | +91-98470-55103 | Kochi |
| sneha | Sneha Kulkarni | sneha.kulkarni@ | +91-98220-55104 | Pune |
| ritu | Ritu Bansal | ritu.bansal@ | +91-98100-55105 | Delhi |
| arjun | Arjun Nair | arjun.nair@ | +91-98400-55106 | Chennai |

## Shop

| Field | Value |
| --- | --- |
| Shopify domain | `apparel-lifestyle-brand.myshopify.com` |
| Shop name | Apparel Lifestyle Brand |
| Owner | Meera Joshi |
| Currency, country, time zone | INR, IN, Asia/Kolkata |

## Catalog

A style is one Shopify product. Each size is one variant. The variant SKU is
the style code plus the size, for example `ALB-KUR-101-M`. One-size styles use
the style code alone.

| Style code | Title | Type | Collection | INR | Sizes |
| --- | --- | --- | --- | --- | --- |
| ALB-KUR-101 | Linen Straight Kurta | Women | Summer Linen '26 | 2990 | XS S M L XL |
| ALB-KUR-102 | Block Print Cotton Kurta | Women | Everyday Cotton | 2490 | XS S M L XL |
| ALB-DRS-110 | Indigo Tiered Dress | Women | Indigo Edit | 4490 | XS S M L XL |
| ALB-TOP-115 | Cotton Camp Shirt | Women | Everyday Cotton | 1990 | XS S M L XL |
| ALB-PNT-120 | Linen Wide-Leg Pants | Women | Summer Linen '26 | 2790 | XS S M L XL |
| ALB-SHT-201 | Men's Linen Shirt | Men | Summer Linen '26 | 2890 | S M L XL XXL |
| ALB-KUR-205 | Men's Short Kurta | Men | Everyday Cotton | 2290 | S M L XL XXL |
| ALB-STL-301 | Handwoven Cotton Stole | Accessories | Indigo Edit | 1490 | one size |
| ALB-TOT-305 | Canvas Tote | Accessories | Everyday Cotton | 990 | one size |
| ALB-CUS-401 | Block Print Cushion Covers, set of 2 | Home | Home | 1290 | one size |
| ALB-TBL-405 | Block Print Table Runner | Home | Home | 1590 | one size |
| ALB-FES-501 | Chanderi Festive Kurta Set | Women | Festive '26 | 6990 | XS S M L XL |

`ALB-FES-501` has status `draft` until the 2026-09-10 launch. Every other
style is `active`. The Rakhi gifting campaign promotes `ALB-STL-301` and
`ALB-TOT-305`.

### Stock that the scenarios must show

Stock at PNQ-1 at the frozen instant. Styles not listed have 20 or more in
every size.

| SKU | On hand | Why it matters |
| --- | --- | --- |
| ALB-KUR-101-XS | 6 | |
| ALB-KUR-101-S | 4 | |
| ALB-KUR-101-M | 0 | Sold out since 2026-08-20, while Meta ad sets `230001` and `230002` still advertise this style. |
| ALB-KUR-101-L | 0 | Same. |
| ALB-KUR-101-XL | 9 | |
| ALB-DRS-110-L | 3 | Needed for Kavya's exchange on order 20350. |
| ALB-STL-301 | 140 | Rakhi gifting stock. |
| ALB-TOT-305 | 210 | Rakhi gifting stock. |

## Orders and the records that must match

Order numbers run in time order, as they do on a real shop. The six orders
below are fixed. In the scale scenarios, other orders fill the numbers between
them: the first order is 18653 on 2026-03-01 and the last is 20494.

### 20310 — partial refund

Order **20310**, placed 2026-08-10T15:30:00Z. Customer Sneha Kulkarni. Ship to
9 Baner Road, Pune, MH 411045, IN. Lines: 1 × ALB-CUS-401 and
1 × ALB-TBL-405. Total **₹2880** (288000 paise).

- Razorpay `order_ALB20310`, `pay_ALB20310`, captured, card. Partial refund `rfnd_ALB20310` for **₹1290** (129000 paise) on 2026-08-13, reason "Cushion covers arrived damaged".
- Shopify financial status `partially_refunded`, with a refund for the `ALB-CUS-401` line.
- Shiprocket AWB `SR20310AWB`, Delhivery, Prepaid, `delivered` on 2026-08-12.
- Gupshup `msg_20310` to `+919822055104`: refund `rfnd_ALB20310` issued.
- GA4 purchase `20310`, source `google`, medium `organic`, plus a refund event of 1290.

### 20350 — size exchange

Order **20350**, placed 2026-08-14T10:20:00Z. Customer Kavya Menon. Ship to
5 Marine Drive, Kochi, KL 682031, IN. Line: 1 × ALB-DRS-110-M. Total
**₹4490** (449000 paise).

- Razorpay `order_ALB20350`, `pay_ALB20350`, captured, card. No refund.
- Shiprocket AWB `SR20350AWB`, Bluedart, Prepaid, `delivered` on 2026-08-17. Return `RET-20350`, status `initiated`.
- Gupshup inbound `msg_20350_in` from `+919847055103`: "The dress is lovely but M is tight. Can I exchange for L?" Outbound reply `msg_20350` confirms pickup `RET-20350`.
- GA4 purchase `20350`, source `google`, medium `organic`.
- The exchange is open. No replacement order exists yet.

### 20395 — prepaid, delivered, from a Meta ad

Order **20395**, placed 2026-08-18T07:42:00Z. Customer Ananya Rao. Ship to
88 Indiranagar 12th Main, Bengaluru, KA 560038, IN. Lines: 1 × ALB-KUR-101-S
and 1 × ALB-STL-301. Total **₹4480** (448000 paise).

- Razorpay order `order_ALB20395`, payment `pay_ALB20395`, captured, UPI, 448000 paise.
- Shiprocket AWB `SR20395AWB`, courier Delhivery, payment method Prepaid, status `delivered` on 2026-08-21.
- Gupshup `msg_20395` to `+919845055101`, template `order_status`, delivered: order delivered.
- GA4 purchase, transaction id `20395`, source `facebook`, medium `paid_social`, campaign `summer-linen-prospecting`.

### 20410 — cash on delivery, not delivered

Order **20410**, placed 2026-08-19T13:05:00Z. Customer Imran Qureshi. Ship to
21 Hazratganj, Lucknow, UP 226001, IN. Line: 1 × ALB-SHT-201-L. Total
**₹2890**.

- Shopify gateway `cash_on_delivery`, financial status `pending`. No Razorpay order or payment.
- Shiprocket AWB `SR20410AWB`, courier Xpressbees, payment method COD, status `ndr`, 2 attempts, reason `Customer refused`.
- Gupshup `msg_20410` to `+919839055102`, template `delivery_confirm`, status read. No reply.
- GA4 purchase `20410`, source `instagram`, medium `paid_social`, campaign `mens-linen-reels`.

### 20475 — from the Rakhi WhatsApp campaign

Order **20475**, placed 2026-08-24T18:12:00Z. Customer Ritu Bansal. Ship to
C-14 Greater Kailash I, New Delhi, DL 110048, IN. Lines: 1 × ALB-STL-301 and
1 × ALB-TOT-305. Total **₹2480** (248000 paise).

- Gupshup `msg_camp_rakhi_ritu` to `+919810055105`, template `rakhi_gifting_2026`, sent 2026-08-24T12:30:00Z (18:00 IST), status read.
- Razorpay `order_ALB20475`, `pay_ALB20475`, captured, UPI.
- Shiprocket AWB `SR20475AWB`, Bluedart, Prepaid, status `in_transit`.
- Gupshup `msg_20475`, template `order_status`: in transit with Bluedart.
- GA4 purchase `20475`, source `whatsapp`, medium `gupshup`, campaign `rakhi-gifting`.

### 20492 — paid, waiting to ship

Order **20492**, placed 2026-08-26T06:10:00Z. Customer Arjun Nair. Ship to
30 Besant Nagar 4th Avenue, Chennai, TN 600090, IN. Lines: 1 × ALB-KUR-205-M
and 1 × ALB-SHT-201-M. Total **₹5180** (518000 paise).

- Razorpay `order_ALB20492`, `pay_ALB20492`, captured, card.
- Shopify fulfillment status unfulfilled. No Shiprocket order and no WhatsApp message yet.
- GA4 purchase `20492`, source `facebook`, medium `paid_social`, campaign `summer-linen-retargeting`.

## Ads

Meta Ads account `act_20500`, name Apparel Lifestyle Brand, currency INR.

The **campaign key** is the join between Meta Ads and GA4: GA4's
`sessionCampaignName` equals the key. The Meta scenario has no link from an ad
set to a product, so an ad set's name starts with the style code it promotes.

| Campaign id | Name | Campaign key | Status |
| --- | --- | --- | --- |
| 220001 | Summer Linen · Prospecting | `summer-linen-prospecting` | ACTIVE |
| 220002 | Summer Linen · Retargeting | `summer-linen-retargeting` | ACTIVE |
| 220003 | Men's Linen · Reels | `mens-linen-reels` | ACTIVE |
| 220004 | Rakhi Gifting | `rakhi-gifting-ads` | ACTIVE since 2026-08-12 |
| 220005 | End of Season Sale | `eoss-july` | PAUSED, ran 2026-07-01 to 2026-07-20 |
| 220006 | Festive '26 · Teasers | `festive-26-teasers` | PAUSED, scheduled 2026-09-01 |

| Ad set id | Campaign | Name | Daily budget | What the data must show |
| --- | --- | --- | --- | --- |
| 230001 | 220001 | ALB-KUR-101 · Linen Straight Kurta · women 25–44 | ₹6000 (600000) | Still spending while sizes M and L are sold out. |
| 230002 | 220002 | ALB-KUR-101 · site visitors, last 7 days | ₹2500 (250000) | Also still spending on the sold-out kurta. |
| 230003 | 220003 | ALB-SHT-201 · Men's Linen Shirt · reels | ₹4000 (400000) | Frequency rises past 4.0 in August. Its orders are mostly COD. |
| 230004 | 220004 | ALB-STL-301 · Rakhi gifts · women 25–54 | ₹3000 (300000) | Started 2026-08-12. |

`rakhi-gifting` (WhatsApp) and `rakhi-gifting-ads` (Meta) are different keys
on purpose, so the two channels can be told apart in GA4.

## WhatsApp

Gupshup app `app_alb`, name Apparel Lifestyle Brand, phone `912041230500`.

| Template id | Element name | Category | Status |
| --- | --- | --- | --- |
| `tpl_order_status` | `order_status` | UTILITY | APPROVED |
| `tpl_delivery_confirm` | `delivery_confirm` | UTILITY | APPROVED |
| `tpl_rakhi_gifting_2026` | `rakhi_gifting_2026` | MARKETING | APPROVED |
| `tpl_festive_preview_2026` | `festive_preview_2026` | MARKETING | PENDING |

## Analytics

GA4 property `409820500`, display name Apparel Lifestyle Brand – Web,
currency INR, time zone Asia/Kolkata. The transaction id is the Shopify order
number.

## Operating rules

These are the brand's own rules. No API holds them. A consumer loads them as
workspace documents (brand voice, campaign calendar, approval list, ad pause
rules), and the scenario data above is built so that each rule has a case to
act on. Amounts and thresholds are invented for this world.

### Campaigns, channels, and owners

| Campaign | Dates | Promotes | Meta campaign | WhatsApp template | Owner |
| --- | --- | --- | --- | --- | --- |
| Summer Linen '26 | from 2026-03-01 | ALB-KUR-101, ALB-PNT-120, ALB-SHT-201 | 220001, 220002, 220003 | none | Tanvi |
| End of Season Sale | 2026-07-01 to 2026-07-20 | Summer Linen '26, Everyday Cotton | 220005 | none | Kabir |
| Rakhi gifting | 2026-08-12 to 2026-08-28 | ALB-STL-301, ALB-TOT-305 | 220004 | `rakhi_gifting_2026` | Rohan (WhatsApp), Tanvi (ads) |
| Festive '26 | teasers 2026-09-01, launch 2026-09-10 | ALB-FES-501 | 220006 | `festive_preview_2026` (pending) | Kabir |

The last order date for Rakhi delivery is 2026-08-25. After that, Rakhi
messages must not promise delivery before 2026-08-28.

### Approvals

| Action | Who prepares | Who approves |
| --- | --- | --- |
| Pause an ad set under the pause rules | Tanvi | No approval. Tell Kabir the same day. |
| Change an ad set's daily budget | Tanvi | Kabir |
| Raise an ad set's daily budget above ₹10,000 | Tanvi | Kabir and Meera |
| Start or resume a campaign | Tanvi | Kabir |
| Send a marketing WhatsApp message | Rohan | Kabir |
| Submit a new WhatsApp template | Rohan | Kabir approves the wording first |
| Send an order status or delivery message | Farah or Rohan | No approval |
| Refund up to ₹2,000 | Farah | No approval |
| Refund above ₹2,000 | Farah | Dev |
| Size exchange when the size is in stock | Farah | No approval |

### Ad pause rules

Core sizes are S, M, L for women's styles and M, L, XL for men's styles.

- **Pause** an ad set when its style has no stock in two or more core sizes. Resume when every core size is back in stock. Ad sets `230001` and `230002` meet this rule at the frozen instant.
- **Flag** an ad set when its average frequency over the last 7 days is above 4.0. Ad set `230003` meets this rule.
- **Flag** an ad set when more than half of its campaign's orders in the last 14 days are cash on delivery. Campaign `mens-linen-reels` meets this rule in the scale scenario.
- **Never pause** the Rakhi ad set `230004` before 2026-08-28 without Kabir.
- A flag is a note to Tanvi and Kabir with the numbers. It changes nothing in Meta Ads.

### WhatsApp rules

- Marketing messages go out between 10:00 and 20:00 IST only.
- A customer gets at most two marketing messages in any 7 days.
- A marketing message is at most 600 characters, with one link.
- Order status and delivery messages may go at any time.

### Brand voice

- Warm, plain, and unhurried. Short sentences.
- Name the fabric and the craft: "handwoven cotton", "block printed by hand", "linen".
- No pressure words: no "hurry", "last chance", or "grab". No all capitals. At most one emoji.
- Do not use "ethnic", "cheap", or "deal". The July sale is always "End of Season Sale".
- Write prices as ₹2,990.
- Sign marketing messages "Apparel Lifestyle Brand".

## Per-resource scenario contract

Each service gets two scenarios. The small one holds only the records above
and can be checked by hand. The scale one adds six months of daily history
around them without changing any id or amount above.

| Resource id | Small scenario | Scale scenario |
| --- | --- | --- |
| shopify | `shopify.apparel-lifestyle-brand.v1` | `shopify.apparel-lifestyle-brand-scale.v1` |
| razorpay | `razorpay.apparel-lifestyle-brand.v1` | `razorpay.apparel-lifestyle-brand-scale.v1` |
| shiprocket | `shiprocket.apparel-lifestyle-brand.v1` | `shiprocket.apparel-lifestyle-brand-scale.v1` |
| gupshup | `gupshup.apparel-lifestyle-brand.v1` | `gupshup.apparel-lifestyle-brand-scale.v1` |
| ga4 | `ga4.apparel-lifestyle-brand.v1` | `ga4.apparel-lifestyle-brand-scale.v1` |
| meta-ads | `meta-ads.apparel-lifestyle-brand.v1` | `meta-ads.apparel-lifestyle-brand-scale.v1` |

### What each small scenario must contain

- **shopify**: one shop, the twelve styles with their size variants and the stock above, the six customers, the six orders above, fulfillments for the five shipped ones, and the refund on 20310. `noteAttributes` carry `razorpay_order_id` and `razorpay_payment_id` on prepaid orders.
- **razorpay**: orders and payments for 20310, 20350, 20395, 20475, 20492. Refund `rfnd_ALB20310`. Nothing for COD order 20410. Notes carry `shop` and `order_id`.
- **shiprocket**: user Farah Sheikh, pickup `PNQ-1`, shipments for the five shipped orders, return `RET-20350`. The NDR list includes 20410.
- **gupshup**: app `app_alb`, the four templates, and messages `msg_20310`, `msg_20350_in`, `msg_20350`, `msg_20395`, `msg_20410`, `msg_camp_rakhi_ritu`, `msg_20475`. Sending a message persists.
- **ga4**: property `409820500`. Purchase rows for the six transaction ids with the sources above, plus the refund event on 20310.
- **meta-ads**: account `act_20500`, the six campaigns, the four ad sets, and daily insight rows from 2026-08-12 to 2026-08-25 for the four ad sets. Updating an ad set's status persists.

### What the scale scenarios contain

Window 2026-03-01 to 2026-08-26. These numbers are generated, not observed
from any real business.

- 1,842 site orders, numbered 18653 to 20494, from 1,401 customers. 33% are cash on delivery.
- Of orders that have finished their journey, 21% of cash on delivery and 4% of prepaid ones came back to the warehouse undelivered (`rto_delivered`).
- About 12% of delivered apparel orders are returned or exchanged, mostly for size. Recent ones are open Shiprocket returns; older ones are refunds.
- Order volume rises during the End of Season Sale and the Rakhi campaign.
- Meta Ads: the six campaigns, 14 ad sets, one insight row per ad set per day it ran.
- GA4: one purchase row per order, refund rows, and daily visit, page view, add to cart, and checkout rows by source and medium.
- Gupshup: shipping and delivery messages per order, delivery confirmations, refund notices, and the two Rakhi sends (2026-08-14 and 2026-08-24).

### Rebuilding the scenarios

`examples/apparel-lifestyle-brand/build_dataset.py` writes all twelve scenario
files from one list of orders, with a fixed seed. Change the facts there and
in this document together, then run it. `--check` fails when a committed file
differs from what the script would write, and a test in `environments/` runs
that check.

## What the current sandboxes cannot hold

Record these as gaps; do not bend the facts to fit.

- **Shopify hosts and shop names are fixed lists** in `resources/shopify/resource.go` and `scenario.go`. `apparel-lifestyle-brand.myshopify.com` is added to both.
- **Shopify** has no collections, discount codes, abandoned checkouts, or per-location stock. The Collection column above is a fact for documents and product type only.
- **Shiprocket** had no status for a shipment that comes back to the warehouse. This world adds `rto_initiated` (status code 9) and `rto_delivered` (status code 10), which the scale scenario uses. A return record can only be `initiated`, so finished returns appear as refunds, not as Shiprocket returns.
- **Shopify** left `fulfillment_status` out of an unshipped order, and left out an empty `product_type` and an untracked `inventory_quantity`. Admin REST always returns the three, so the sandbox now does too.
- **Meta Ads** could change an ad set's daily budget but not its status. Its ad set update now accepts `status` (`ACTIVE`, `PAUSED`, `ARCHIVED`), a daily budget, or both.
- **Gupshup** sends a template whatever its approval status. A real account refuses one that is still `PENDING`, such as `festive_preview_2026`.
- **Meta Ads** has campaigns, ad sets, and insights only. There are no ads, creatives, or purchase counts, so return on ad spend is computed by joining GA4 on the campaign key.
- **GA4** rows have no line items, so revenue by style comes from Shopify.
- **No sandbox** exists for store sales, marketplaces, email, or product reviews.

## Composed environment

`environments/apparel-lifestyle-brand.yaml` starts the six services from the
small scenarios, and `environments/apparel-lifestyle-brand-scale.yaml` from
the scale ones. Order `20395` is the join key for a first check: it must
resolve in Shopify, Razorpay, Shiprocket, Gupshup, and GA4, and its campaign
key must resolve in Meta Ads.

```yaml
apiVersion: fabricate.dev/v1alpha1
kind: Environment
metadata:
  name: apparel-lifestyle-brand
services:
  shopify:
    resource: shopify
    scenario: shopify.apparel-lifestyle-brand.v1
  razorpay:
    resource: razorpay
    scenario: razorpay.apparel-lifestyle-brand.v1
  shiprocket:
    resource: shiprocket
    scenario: shiprocket.apparel-lifestyle-brand.v1
  gupshup:
    resource: gupshup
    scenario: gupshup.apparel-lifestyle-brand.v1
  ga4:
    resource: ga4
    scenario: ga4.apparel-lifestyle-brand.v1
  meta-ads:
    resource: meta-ads
    scenario: meta-ads.apparel-lifestyle-brand.v1
```
