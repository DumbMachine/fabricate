# Apparel lifestyle brand

One invented Indian apparel and lifestyle brand, seen from six APIs: Shopify,
Razorpay, Shiprocket, Gupshup (WhatsApp), GA4, and Meta Ads. The facts are in
[`docs/apparel-lifestyle-brand-world.md`](../../docs/apparel-lifestyle-brand-world.md).
Nothing here describes a real company.

| Environment | What it holds |
| --- | --- |
| `apparel-lifestyle-brand` | Six orders, one for each day-to-day case, with their payments, shipments, messages, analytics rows, and ad sets. Small enough to check by hand. |
| `apparel-lifestyle-brand-scale` | The same six orders inside six months of history: 1,842 orders from 2026-03-01 to 2026-08-26. |

```bash
fab run apparel-lifestyle-brand-scale -- sh -c '
  curl -sS -H "Authorization: Bearer $FAB_SHOPIFY_TOKEN" \
    "$FAB_SHOPIFY_URL/admin/api/2024-10/orders/20395.json"
  curl -sS -H "Authorization: Bearer $FAB_RAZORPAY_TOKEN" \
    "$FAB_RAZORPAY_URL/v1/payments/pay_ALB20395"
  curl -sS -H "Authorization: Bearer $FAB_SHIPROCKET_TOKEN" \
    "$FAB_SHIPROCKET_URL/v1/external/ndr/all"
'
```

Order `20395` resolves in every service. Its GA4 campaign,
`summer-linen-prospecting`, is Meta Ads campaign `220001`.

## Rebuild the scenarios

All twelve scenario files come from one script and one list of orders, so an
order's payment, shipment, message, and analytics row agree by construction.

```bash
python3 examples/apparel-lifestyle-brand/build_dataset.py          # write
python3 examples/apparel-lifestyle-brand/build_dataset.py --check  # fail on drift
```

The seed is fixed. The six anchor orders in the script are the facts in the
world document; change both together. The script also checks that the cases
the brand's rules act on are present: which ad sets promote a sold-out style,
which ad set people see too often, and which campaign is mostly cash on
delivery.

These are synthetic records, not a model of how advertising causes sales.
