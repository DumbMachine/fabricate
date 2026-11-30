#!/usr/bin/env python3
"""Rebuild the apparel-lifestyle-brand scenarios, without starting any services.

Facts come from docs/apparel-lifestyle-brand-world.md. This script writes two
scenarios for each of six resources:

  <resource>.apparel-lifestyle-brand.v1        the six anchor orders only
  <resource>.apparel-lifestyle-brand-scale.v1  six months of history around them

Every record is derived from one list of orders, so an order's payment,
shipment, message, analytics row and ad campaign agree by construction. The
small scenario is a subset of the scale one: same ids, same values.

    python3 examples/apparel-lifestyle-brand/build_dataset.py          # write
    python3 examples/apparel-lifestyle-brand/build_dataset.py --check  # fail on drift
"""
import argparse
import datetime as dt
import json
import random
from pathlib import Path

parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
parser.add_argument("--check", action="store_true", help="fail on drift instead of writing")
args = parser.parse_args()

ROOT = Path(__file__).resolve().parents[2]
KEY = "apparel-lifestyle-brand"
NAME = "Apparel Lifestyle Brand"
SHOP = KEY + ".myshopify.com"
DOMAIN = KEY + ".example"
UTC = dt.timezone.utc
IST = dt.timezone(dt.timedelta(hours=5, minutes=30))
FROZEN = dt.datetime(2026, 8, 26, 12, 0, tzinfo=UTC)
START = dt.date(2026, 3, 1)
LAST_FULL_DAY = dt.date(2026, 8, 25)
SEED = 20500


def utc(text):
    return dt.datetime.strptime(text, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=UTC)


def iso(moment):
    return moment.astimezone(UTC).strftime("%Y-%m-%dT%H:%M:%SZ")


def day(text):
    return dt.date.fromisoformat(text)


def days(first, last):
    return [first + dt.timedelta(days=i) for i in range((last - first).days + 1)]


def rupees(amount):
    return f"{amount}.00"


# ---------------------------------------------------------------- catalog

WOMEN = ["XS", "S", "M", "L", "XL"]
MEN = ["S", "M", "L", "XL", "XXL"]
ONE = [""]
WOMEN_WEIGHTS = [10, 25, 30, 22, 13]
MEN_WEIGHTS = [10, 30, 32, 20, 8]

# code, title, product type, collection, rupees, sizes, status, created
STYLES = [
    ("ALB-KUR-101", "Linen Straight Kurta", "Women", "Summer Linen '26", 2990, WOMEN, "active", "2026-02-15"),
    ("ALB-KUR-102", "Block Print Cotton Kurta", "Women", "Everyday Cotton", 2490, WOMEN, "active", "2025-10-01"),
    ("ALB-DRS-110", "Indigo Tiered Dress", "Women", "Indigo Edit", 4490, WOMEN, "active", "2025-11-10"),
    ("ALB-TOP-115", "Cotton Camp Shirt", "Women", "Everyday Cotton", 1990, WOMEN, "active", "2025-10-01"),
    ("ALB-PNT-120", "Linen Wide-Leg Pants", "Women", "Summer Linen '26", 2790, WOMEN, "active", "2026-02-15"),
    ("ALB-SHT-201", "Men's Linen Shirt", "Men", "Summer Linen '26", 2890, MEN, "active", "2026-02-15"),
    ("ALB-KUR-205", "Men's Short Kurta", "Men", "Everyday Cotton", 2290, MEN, "active", "2025-10-01"),
    ("ALB-STL-301", "Handwoven Cotton Stole", "Accessories", "Indigo Edit", 1490, ONE, "active", "2025-11-10"),
    ("ALB-TOT-305", "Canvas Tote", "Accessories", "Everyday Cotton", 990, ONE, "active", "2025-10-01"),
    ("ALB-CUS-401", "Block Print Cushion Covers, set of 2", "Home", "Home", 1290, ONE, "active", "2025-12-05"),
    ("ALB-TBL-405", "Block Print Table Runner", "Home", "Home", 1590, ONE, "active", "2025-12-05"),
    ("ALB-FES-501", "Chanderi Festive Kurta Set", "Women", "Festive '26", 6990, WOMEN, "draft", "2026-08-20"),
]
APPAREL = {"Women", "Men"}
STOCK = {
    "ALB-KUR-101-XS": 6, "ALB-KUR-101-S": 4, "ALB-KUR-101-M": 0, "ALB-KUR-101-L": 0, "ALB-KUR-101-XL": 9,
    "ALB-DRS-110-L": 3, "ALB-STL-301": 140, "ALB-TOT-305": 210,
}
# Sizes M and L of the Linen Straight Kurta sell out on this day.
KURTA_SOLD_OUT_FROM = day("2026-08-20")

VARIANTS = {}  # sku -> details
PRODUCTS = []
for index, (code, title, kind, collection, price, sizes, status, created) in enumerate(STYLES):
    product_id = 1101 + index
    variants = []
    for size_index, size in enumerate(sizes):
        sku = f"{code}-{size}" if size else code
        variant_id = product_id * 10 + size_index + 1
        stock = STOCK.get(sku, 24 + (product_id * 7 + size_index * 11) % 30)
        VARIANTS[sku] = {"variantId": variant_id, "productId": product_id, "code": code, "title": title,
                         "size": size, "price": price, "kind": kind}
        variants.append({"id": variant_id, "title": size or "Default Title", "sku": sku,
                         "price": rupees(price), "inventoryQuantity": stock})
    PRODUCTS.append({"id": product_id, "shop": SHOP, "title": title, "vendor": NAME, "productType": kind,
                     "status": status, "createdAt": created + "T00:00:00Z", "variants": variants})


def line_title(sku):
    v = VARIANTS[sku]
    return v["title"]


def order_total(order):
    return sum(VARIANTS[sku]["price"] * qty for sku, qty in order["lines"])


# ---------------------------------------------------------------- campaigns

ACCOUNT = "act_20500"
PROPERTY = "409820500"
# id, name, key, status, source, first day, last day
CAMPAIGNS = [
    ("220001", "Summer Linen · Prospecting", "summer-linen-prospecting", "ACTIVE", "facebook", "2026-03-01", None),
    ("220002", "Summer Linen · Retargeting", "summer-linen-retargeting", "ACTIVE", "facebook", "2026-03-15", None),
    ("220003", "Men's Linen · Reels", "mens-linen-reels", "ACTIVE", "instagram", "2026-04-15", None),
    ("220004", "Rakhi Gifting", "rakhi-gifting-ads", "ACTIVE", "facebook", "2026-08-12", None),
    ("220005", "End of Season Sale", "eoss-july", "PAUSED", "facebook", "2026-07-01", "2026-07-20"),
    ("220006", "Festive '26 · Teasers", "festive-26-teasers", "PAUSED", "facebook", None, None),
]
CAMPAIGN_BY_KEY = {c[2]: c for c in CAMPAIGNS}
# id, campaign, name, status, daily budget in rupees, first day, last day, base frequency, in the small scenario
ADSETS = [
    ("230001", "220001", "ALB-KUR-101 · Linen Straight Kurta · women 25–44", "ACTIVE", 6000, "2026-03-01", None, 1.9, True),
    ("230002", "220002", "ALB-KUR-101 · site visitors, last 7 days", "ACTIVE", 2500, "2026-03-15", None, 2.6, True),
    ("230003", "220003", "ALB-SHT-201 · Men's Linen Shirt · reels", "ACTIVE", 4000, "2026-04-15", None, 1.6, True),
    ("230004", "220004", "ALB-STL-301 · Rakhi gifts · women 25–54", "ACTIVE", 3000, "2026-08-12", None, 1.4, True),
    ("230005", "220001", "ALB-PNT-120 · Linen Wide-Leg Pants · women 25–44", "ACTIVE", 3500, "2026-03-01", None, 1.7, False),
    ("230006", "220001", "ALB-KUR-102 · Block Print Cotton Kurta · lookalike buyers", "ACTIVE", 3000, "2026-05-01", None, 1.5, False),
    ("230007", "220002", "ALB-DRS-110 · cart viewers, last 14 days", "ACTIVE", 1500, "2026-03-15", None, 2.8, False),
    ("230008", "220003", "ALB-KUR-205 · Men's Short Kurta · reels", "ACTIVE", 2000, "2026-06-01", None, 1.8, False),
    ("230009", "220004", "ALB-TOT-305 · Rakhi gifts · men 25–44", "ACTIVE", 2000, "2026-08-12", None, 1.3, False),
    ("230010", "220005", "ALB-KUR-102 · End of Season Sale · women", "PAUSED", 8000, "2026-07-01", "2026-07-20", 2.2, False),
    ("230011", "220005", "ALB-SHT-201 · End of Season Sale · men", "PAUSED", 5000, "2026-07-01", "2026-07-20", 2.0, False),
    ("230012", "220005", "ALB-CUS-401 · End of Season Sale · home", "PAUSED", 3000, "2026-07-01", "2026-07-20", 1.8, False),
    ("230013", "220006", "ALB-FES-501 · Festive '26 teaser · women 25–44", "PAUSED", 5000, None, None, 0, False),
    ("230014", "220006", "ALB-FES-501 · Festive '26 teaser · past buyers", "PAUSED", 2500, None, None, 0, False),
]


def adset_days(adset, first=START):
    start, end = adset[5], adset[6]
    if start is None:
        return []
    return days(max(day(start), first), day(end) if end else LAST_FULL_DAY)


def frequency(adset, on):
    adset_id, base = adset[0], adset[7]
    running = (on - day(adset[5])).days
    if adset_id == "230003":
        # People keep seeing the same reel: slow drift, then a steep August.
        if on < day("2026-08-01"):
            return base + 0.012 * running
        return 2.9 + 0.08 * (on - day("2026-08-01")).days
    return base + min(0.6, 0.004 * running)


def insight(adset, on):
    rng = random.Random(f"{SEED}-insight-{adset[0]}-{on}")
    spend = round(adset[4] * rng.uniform(0.86, 1.0))
    impressions = round(spend / rng.uniform(130, 210) * 1000)
    clicks = round(impressions * rng.uniform(0.009, 0.018))
    return {"id": f"{adset[0]}-{on}", "account_id": ACCOUNT, "campaign_id": adset[1], "adset_id": adset[0],
            "date_start": str(on), "date_stop": str(on), "impressions": str(impressions), "clicks": str(clicks),
            "spend": rupees(spend), "frequency": f"{frequency(adset, on):.2f}"}


def campaign_running(key, on):
    campaign = CAMPAIGN_BY_KEY[key]
    if campaign[5] is None or on < day(campaign[5]):
        return False
    return campaign[6] is None or on <= day(campaign[6])


# ---------------------------------------------------------------- people

STAFF = {
    "meera": ("Meera", "Joshi", "+91-20-4123-0501"), "kabir": ("Kabir", "Anand", "+91-20-4123-0502"),
    "tanvi": ("Tanvi", "Shah", "+91-20-4123-0503"), "rohan": ("Rohan", "Pillai", "+91-20-4123-0504"),
    "farah": ("Farah", "Sheikh", "+91-20-4123-0505"), "dev": ("Dev", "Malhotra", "+91-20-4123-0506"),
}
WAREHOUSE = {"location": "PNQ-1", "address": "14 Textile Estate", "address2": "Hadapsar", "city": "Pune",
             "state": "MH", "pincode": "411013"}
WHATSAPP_PHONE = "912041230500"
COURIERS = {"Bluedart": 1, "Delhivery": 10, "Xpressbees": 33}


def customer(customer_id, first, last, phone):
    return {"id": customer_id, "first": first, "last": last, "phone": phone,
            "email": f"{first}.{last}@consumer.example".lower()}


ANCHOR_CUSTOMERS = {
    "sneha": customer(3004, "Sneha", "Kulkarni", "+91-98220-55104"),
    "kavya": customer(3003, "Kavya", "Menon", "+91-98470-55103"),
    "ananya": customer(3001, "Ananya", "Rao", "+91-98450-55101"),
    "imran": customer(3002, "Imran", "Qureshi", "+91-98390-55102"),
    "ritu": customer(3005, "Ritu", "Bansal", "+91-98100-55105"),
    "arjun": customer(3006, "Arjun", "Nair", "+91-98400-55106"),
}


def whatsapp_number(phone):
    return "+" + "".join(ch for ch in phone if ch.isdigit())


# ---------------------------------------------------------------- anchor orders
# These six are the facts in docs/apparel-lifestyle-brand-world.md. Do not
# change an id, a time, or an amount here without changing that document.

def anchor(order_id, at, who, address, lines, pay, ga, **extra):
    order = {"id": order_id, "at": utc(at), "customer": ANCHOR_CUSTOMERS[who], "address": address,
             "lines": lines, "pay": pay, "ga": ga, "ship": None, "courier": "", "shipped": None,
             "delivered": None, "ndr": None, "refund": None, "return": None, "note": "", "anchor": True}
    order.update(extra)
    return order


ANCHORS = [
    anchor(20310, "2026-08-10T15:30:00Z", "sneha", ("9 Baner Road", "Pune", "MH", "Maharashtra", "411045"),
           [("ALB-CUS-401", 1), ("ALB-TBL-405", 1)], "card", ("google", "organic", ""),
           ship="delivered", courier="Delhivery", shipped=utc("2026-08-11T06:00:00Z"), delivered=day("2026-08-12"),
           refund={"lines": [0], "at": utc("2026-08-13T09:20:00Z"), "note": "Cushion covers arrived damaged",
                   "restock": "no_restock"}),
    anchor(20350, "2026-08-14T10:20:00Z", "kavya", ("5 Marine Drive", "Kochi", "KL", "Kerala", "682031"),
           [("ALB-DRS-110-M", 1)], "card", ("google", "organic", ""),
           ship="delivered", courier="Bluedart", shipped=utc("2026-08-15T05:30:00Z"), delivered=day("2026-08-17"),
           note="Exchange requested for size L. Shiprocket return RET-20350.",
           **{"return": {"lines": [0], "open": True}}),
    anchor(20395, "2026-08-18T07:42:00Z", "ananya",
           ("88 Indiranagar 12th Main", "Bengaluru", "KA", "Karnataka", "560038"),
           [("ALB-KUR-101-S", 1), ("ALB-STL-301", 1)], "upi", ("facebook", "paid_social", "summer-linen-prospecting"),
           ship="delivered", courier="Delhivery", shipped=utc("2026-08-19T05:00:00Z"), delivered=day("2026-08-21")),
    anchor(20410, "2026-08-19T13:05:00Z", "imran", ("21 Hazratganj", "Lucknow", "UP", "Uttar Pradesh", "226001"),
           [("ALB-SHT-201-L", 1)], "cod", ("instagram", "paid_social", "mens-linen-reels"),
           ship="ndr", courier="Xpressbees", shipped=utc("2026-08-20T06:15:00Z"), ndr=("Customer refused", 2)),
    anchor(20475, "2026-08-24T18:12:00Z", "ritu", ("C-14 Greater Kailash I", "New Delhi", "DL", "Delhi", "110048"),
           [("ALB-STL-301", 1), ("ALB-TOT-305", 1)], "upi", ("whatsapp", "gupshup", "rakhi-gifting"),
           ship="in_transit", courier="Bluedart", shipped=utc("2026-08-25T06:40:00Z")),
    anchor(20492, "2026-08-26T06:10:00Z", "arjun",
           ("30 Besant Nagar 4th Avenue", "Chennai", "TN", "Tamil Nadu", "600090"),
           [("ALB-KUR-205-M", 1), ("ALB-SHT-201-M", 1)], "card", ("facebook", "paid_social", "summer-linen-retargeting")),
]
ANCHOR_TOTALS = {20310: 2880, 20350: 4490, 20395: 4480, 20410: 2890, 20475: 2480, 20492: 5180}
for order in ANCHORS:
    assert order_total(order) == ANCHOR_TOTALS[order["id"]], order["id"]

TEMPLATES = [
    {"id": "tpl_order_status", "elementName": "order_status", "category": "UTILITY", "status": "APPROVED",
     "languageCode": "en", "templateType": "TEXT", "data": "Order {{1}} update: {{2}}"},
    {"id": "tpl_delivery_confirm", "elementName": "delivery_confirm", "category": "UTILITY", "status": "APPROVED",
     "languageCode": "en", "templateType": "TEXT",
     "data": "We tried to deliver order {{1}}. Reply YES to confirm delivery, or tell us a better time."},
    {"id": "tpl_rakhi_gifting_2026", "elementName": "rakhi_gifting_2026", "category": "MARKETING",
     "status": "APPROVED", "languageCode": "en", "templateType": "TEXT",
     "data": "Rakhi is on 28 August. Our handwoven cotton stole (₹1,490) and canvas tote (₹990) make a thoughtful "
             "pair. Order by 25 August for delivery in time. {{1}} Apparel Lifestyle Brand"},
    {"id": "tpl_festive_preview_2026", "elementName": "festive_preview_2026", "category": "MARKETING",
     "status": "PENDING", "languageCode": "en", "templateType": "TEXT",
     "data": "Festive '26 arrives on 10 September: Chanderi kurta sets, woven by hand. See it first. {{1}} "
             "Apparel Lifestyle Brand"},
]
RAKHI_LINK = f"https://{DOMAIN}/rakhi?utm_source=whatsapp&utm_medium=gupshup&utm_campaign=rakhi-gifting"
RAKHI_TEXT = TEMPLATES[2]["data"].replace("{{1}}", RAKHI_LINK)


def message(message_id, at, text, *, to=None, sender=None, kind="text", status="delivered", context=""):
    inbound = sender is not None
    return {"messageId": message_id, "direction": "inbound" if inbound else "outbound",
            "source": whatsapp_number(sender["phone"]) if inbound else WHATSAPP_PHONE,
            "destination": WHATSAPP_PHONE if inbound else whatsapp_number(to["phone"]),
            "type": kind, "text": text, "status": "received" if inbound else status,
            "senderName": f"{sender['first']} {sender['last']}" if inbound else "", "contextGsId": context,
            "read": status == "read" and not inbound, "timestamp": int(at.timestamp() * 1000)}


C = ANCHOR_CUSTOMERS
ANCHOR_MESSAGES = [
    message("msg_20310", utc("2026-08-13T09:25:00Z"),
            "Your refund rfnd_ALB20310 of ₹1,290 for order 20310 has been issued. It reaches your card in 5 to 7 "
            "working days.", to=C["sneha"]),
    message("msg_20350_in", utc("2026-08-18T05:10:00Z"),
            "The dress is lovely but M is tight. Can I exchange for L?", sender=C["kavya"]),
    message("msg_20350", utc("2026-08-18T05:40:00Z"),
            "Of course. We have booked pickup RET-20350 for order 20350 and will send size L once it is collected.",
            to=C["kavya"], status="read", context="msg_20350_in"),
    message("msg_20395", utc("2026-08-21T09:30:00Z"), "Order 20395 update: delivered on 21 August.",
            to=C["ananya"], kind="template"),
    message("msg_20410", utc("2026-08-23T07:00:00Z"),
            "We tried to deliver order 20410. Reply YES to confirm delivery, or tell us a better time.",
            to=C["imran"], kind="template", status="read"),
    message("msg_camp_rakhi_ritu", utc("2026-08-24T12:30:00Z"), RAKHI_TEXT, to=C["ritu"], kind="template",
            status="read"),
    message("msg_20475", utc("2026-08-25T06:45:00Z"),
            "Order 20475 update: in transit with Bluedart. AWB SR20475AWB.", to=C["ritu"], kind="template"),
]

# ---------------------------------------------------------------- history

FIRST_NAMES = ["Aarav", "Aditi", "Akash", "Alia", "Amrita", "Anil", "Anjali", "Arnav", "Bhavna", "Chirag", "Deepa",
               "Divya", "Esha", "Farhan", "Gauri", "Harsh", "Ishaan", "Isha", "Jaya", "Karan", "Kiran", "Lakshmi",
               "Madhav", "Mahira", "Manish", "Nandini", "Neha", "Nikhil", "Pooja", "Pranav", "Rahul", "Rekha", "Riya",
               "Sahil", "Sana", "Shreya", "Siddharth", "Simran", "Tara", "Uma", "Varun", "Vidya", "Yash", "Zoya"]
LAST_NAMES = ["Agarwal", "Bhatt", "Chopra", "Das", "Fernandes", "Ghosh", "Gupta", "Hegde", "Iyer", "Jain", "Kapoor",
              "Khan", "Kumar", "Mehta", "Mishra", "Naidu", "Patel", "Reddy", "Saxena", "Sethi", "Sharma", "Singh",
              "Sinha", "Thomas", "Varma", "Verma"]
ROADS = ["MG Road", "Station Road", "Park Street", "Lake View Road", "Temple Street", "Garden Lane", "Hill Road",
         "Market Road", "Ring Road", "College Road", "Nehru Nagar", "Gandhi Marg"]
# city, state code, state, pincode, weight, is a metro
CITIES = [
    ("Mumbai", "MH", "Maharashtra", "400050", 14, True), ("New Delhi", "DL", "Delhi", "110017", 13, True),
    ("Bengaluru", "KA", "Karnataka", "560034", 13, True), ("Pune", "MH", "Maharashtra", "411004", 9, True),
    ("Hyderabad", "TG", "Telangana", "500034", 8, True), ("Chennai", "TN", "Tamil Nadu", "600017", 7, True),
    ("Kolkata", "WB", "West Bengal", "700019", 6, True), ("Ahmedabad", "GJ", "Gujarat", "380009", 5, True),
    ("Gurugram", "HR", "Haryana", "122002", 5, True), ("Jaipur", "RJ", "Rajasthan", "302001", 3, False),
    ("Lucknow", "UP", "Uttar Pradesh", "226010", 3, False), ("Kochi", "KL", "Kerala", "682016", 3, False),
    ("Chandigarh", "CH", "Chandigarh", "160017", 2, False), ("Indore", "MP", "Madhya Pradesh", "452001", 2, False),
    ("Nagpur", "MH", "Maharashtra", "440010", 2, False), ("Coimbatore", "TN", "Tamil Nadu", "641002", 2, False),
    ("Guwahati", "AS", "Assam", "781001", 1, False), ("Bhopal", "MP", "Madhya Pradesh", "462001", 1, False),
    ("Patna", "BR", "Bihar", "800001", 1, False), ("Dehradun", "UK", "Uttarakhand", "248001", 1, False),
]
# key, source, medium, campaign key, order weight, cash-on-delivery share
CHANNELS = [
    ("prospecting", "facebook", "paid_social", "summer-linen-prospecting", 22, 0.36),
    ("retargeting", "facebook", "paid_social", "summer-linen-retargeting", 13, 0.25),
    ("reels", "instagram", "paid_social", "mens-linen-reels", 13, 0.64),
    ("eoss", "facebook", "paid_social", "eoss-july", 34, 0.40),
    ("rakhi-ads", "facebook", "paid_social", "rakhi-gifting-ads", 14, 0.30),
    ("rakhi-whatsapp", "whatsapp", "gupshup", "rakhi-gifting", 22, 0.12),
    ("search", "google", "organic", "", 24, 0.28),
    ("direct", "(direct)", "(none)", "", 16, 0.22),
    ("social", "instagram", "organic_social", "", 6, 0.40),
]
RAKHI_SENDS = [utc("2026-08-14T06:30:00Z"), utc("2026-08-24T12:30:00Z")]
PICKS = {
    "prospecting": [("ALB-KUR-101", 50), ("ALB-PNT-120", 25), ("ALB-KUR-102", 15), (None, 10)],
    "retargeting": [("ALB-KUR-101", 35), ("ALB-DRS-110", 25), (None, 40)],
    "reels": [("ALB-SHT-201", 65), ("ALB-KUR-205", 30), (None, 5)],
    "eoss": [("ALB-KUR-102", 30), ("ALB-SHT-201", 20), ("ALB-TOP-115", 20), ("ALB-CUS-401", 15), (None, 15)],
    "rakhi-ads": [("ALB-STL-301", 45), ("ALB-TOT-305", 40), ("ALB-CUS-401", 15)],
    "rakhi-whatsapp": [("ALB-STL-301", 45), ("ALB-TOT-305", 40), ("ALB-CUS-401", 15)],
}
ACTIVE_CODES = [s[0] for s in STYLES if s[6] == "active"]
SIZES = {s[0]: s[5] for s in STYLES}
NDR_REASONS = ["Customer not available", "Customer refused", "Address incomplete", "Customer asked for a later date"]
# Orders that must sit between two anchors, so order numbers stay in time order.
GAPS = [(ANCHORS[i]["at"], ANCHORS[i + 1]["at"], ANCHORS[i + 1]["id"] - ANCHORS[i]["id"] - 1) for i in range(5)]
GAPS.append((ANCHORS[5]["at"], FROZEN - dt.timedelta(minutes=30), 2))


def channel_active(key, at):
    on = at.astimezone(IST).date()
    if key == "rakhi-whatsapp":
        return any(send <= at <= send + dt.timedelta(hours=60) for send in RAKHI_SENDS)
    campaign = {c[0]: c[3] for c in CHANNELS}[key]
    return campaign == "" or campaign_running(campaign, on)


def pick_sku(rng, code, at):
    sizes = SIZES[code]
    if sizes == ONE:
        return code
    weights = MEN_WEIGHTS if sizes == MEN else WOMEN_WEIGHTS
    while True:
        size = rng.choices(sizes, weights)[0]
        sold_out = code == "ALB-KUR-101" and size in ("M", "L") and at.astimezone(IST).date() >= KURTA_SOLD_OUT_FROM
        if not sold_out:
            return f"{code}-{size}"


def history_times(rng):
    times = []
    first_anchor = ANCHORS[0]["at"]
    span = (LAST_FULL_DAY - START).days
    for index, on in enumerate(days(START, first_anchor.date())):
        volume = 7.5 + 2.0 * index / span
        if on.weekday() >= 5:
            volume *= 1.2
        if day("2026-07-01") <= on <= day("2026-07-20"):
            volume *= 1.9
        for _ in range(round(volume * rng.uniform(0.7, 1.3))):
            # Most orders arrive in the Indian evening.
            hour = rng.choices(range(24), [1, 1, 0, 0, 0, 0, 1, 2, 3, 4, 5, 6, 6, 6, 5, 5, 5, 6, 7, 8, 9, 9, 7, 4])[0]
            at = dt.datetime(on.year, on.month, on.day, hour, rng.randrange(60), tzinfo=IST).astimezone(UTC)
            if at < first_anchor:
                times.append(at)
    for start, end, count in GAPS:
        seconds = int((end - start).total_seconds())
        for _ in range(count):
            at = start + dt.timedelta(seconds=rng.randrange(60, seconds - 60))
            times.append(at.replace(second=0))
    return sorted(times)


def build_history():
    rng = random.Random(SEED)
    times = history_times(rng)
    before_first = sum(1 for at in times if at < ANCHORS[0]["at"])
    next_id = ANCHORS[0]["id"] - before_first
    anchor_ids = {order["id"] for order in ANCHORS}
    customers, orders, used_emails = [], [], {c["email"] for c in ANCHOR_CUSTOMERS.values()}
    for at in times:
        while next_id in anchor_ids:
            next_id += 1
        order_id, next_id = next_id, next_id + 1
        if customers and rng.random() < 0.24:
            buyer = rng.choice(customers)
        else:
            first, last = rng.choice(FIRST_NAMES), rng.choice(LAST_NAMES)
            email, serial = f"{first}.{last}@consumer.example".lower(), 1
            while email in used_emails:
                serial += 1
                email = f"{first}.{last}{serial}@consumer.example".lower()
            used_emails.add(email)
            city = rng.choices(CITIES, [c[4] for c in CITIES])[0]
            buyer = {"id": 3101 + len(customers), "first": first, "last": last, "email": email,
                     "phone": f"+91-9{rng.randrange(7000, 9999)}-{rng.randrange(10000, 99999)}",
                     "address": (f"{rng.randrange(1, 240)} {rng.choice(ROADS)}", city[0], city[1], city[2], city[3]),
                     "metro": city[5]}
            customers.append(buyer)
        open_channels = [c for c in CHANNELS if channel_active(c[0], at)]
        channel = rng.choices(open_channels, [c[4] for c in open_channels])[0]
        lines, seen = [], set()
        for position in range(rng.choices([1, 2, 3], [60, 30, 10])[0]):
            picks = PICKS.get(channel[0], [(None, 1)]) if position == 0 else [(None, 1)]
            code = rng.choices([p[0] for p in picks], [p[1] for p in picks])[0] or rng.choice(ACTIVE_CODES)
            sku = pick_sku(rng, code, at)
            if sku not in seen:
                seen.add(sku)
                lines.append((sku, 2 if rng.random() < 0.05 else 1))
        cod = rng.random() < channel[5]
        order = {"id": order_id, "at": at, "customer": buyer, "address": buyer["address"], "lines": lines,
                 "pay": "cod" if cod else rng.choices(["upi", "card", "netbanking"], [62, 30, 8])[0],
                 "ga": (channel[1], channel[2], channel[3]), "ship": None, "courier": "", "shipped": None,
                 "delivered": None, "ndr": None, "refund": None, "return": None, "note": "", "anchor": False}
        settle(order, rng, buyer["metro"])
        orders.append(order)
    return orders


def settle(order, rng, metro):
    """Decide what has happened to an order by the frozen instant."""
    age = (FROZEN - order["at"]).total_seconds() / 3600
    cod = order["pay"] == "cod"
    if age < 20:
        return
    order["courier"] = rng.choice(list(COURIERS))
    order["shipped"] = (order["at"] + dt.timedelta(hours=rng.randrange(12, 20))).replace(second=0)
    if age < 40:
        order["ship"] = "ready_to_ship"
        return
    transit = dt.timedelta(days=rng.randrange(2, 4) if metro else rng.randrange(3, 6))
    arrival = order["shipped"] + transit
    failed = rng.random() < (0.22 if cod else 0.03)
    if failed and age >= 60:
        if age < 24 * 9:
            order["ship"] = rng.choice(["ndr", "rto_initiated"])
            if order["ship"] == "ndr":
                order["ndr"] = (rng.choice(NDR_REASONS), rng.randrange(1, 3))
        else:
            order["ship"] = "rto_delivered"
            if not cod:
                order["refund"] = {"lines": list(range(len(order["lines"]))), "restock": "cancel",
                                   "at": arrival + dt.timedelta(days=rng.randrange(6, 10)),
                                   "note": "Returned to warehouse undelivered"}
        return
    if arrival > FROZEN - dt.timedelta(hours=4):
        order["ship"] = "in_transit"
        return
    order["ship"] = "delivered"
    order["delivered"] = arrival.astimezone(IST).date()
    apparel = [i for i, (sku, _) in enumerate(order["lines"]) if VARIANTS[sku]["kind"] in APPAREL]
    if apparel and rng.random() < 0.12:
        line = rng.choice(apparel)
        exchange = rng.random() < 0.45
        if (FROZEN.date() - order["delivered"]).days <= 8:
            order["return"] = {"lines": [line], "open": True}
            order["note"] = ("Exchange requested for another size." if exchange else "Return requested.") + \
                f" Shiprocket return RET-{order['id']}."
        elif exchange:
            order["note"] = "Exchanged for another size."
        else:
            order["refund"] = {"lines": [line], "restock": "return", "note": "Returned: size did not fit",
                               "at": arrival + dt.timedelta(days=rng.randrange(3, 7), hours=rng.randrange(1, 9))}
    elif not apparel and rng.random() < 0.02:
        order["refund"] = {"lines": [0], "restock": "no_restock", "note": "Arrived damaged",
                           "at": arrival + dt.timedelta(days=rng.randrange(1, 4), hours=rng.randrange(1, 9))}


# ---------------------------------------------------------------- per-service records

def awb(order):
    return f"SR{order['id']}AWB"


def refund_amount(order):
    return sum(VARIANTS[order["lines"][i][0]]["price"] * order["lines"][i][1] for i in order["refund"]["lines"])


def shopify_state(orders):
    customers, seen, out_orders, fulfillments, refunds = [], set(), [], [], []
    for order in orders:
        buyer, total = order["customer"], order_total(order)
        if buyer["id"] not in seen:
            seen.add(buyer["id"])
            customers.append({"id": buyer["id"], "shop": SHOP, "email": buyer["email"], "firstName": buyer["first"],
                              "lastName": buyer["last"], "phone": buyer["phone"], "createdAt": iso(order["at"])})
        cod, ship, refund = order["pay"] == "cod", order["ship"], order["refund"]
        if refund:
            financial = "refunded" if refund_amount(order) == total else "partially_refunded"
        elif cod:
            financial = "paid" if ship == "delivered" else "voided" if ship == "rto_delivered" else "pending"
        else:
            financial = "paid"
        record = {"id": order["id"], "shop": SHOP, "name": f"#{order['id']}", "email": buyer["email"],
                  "phone": buyer["phone"], "createdAt": iso(order["at"]), "currency": "INR",
                  "financialStatus": financial}
        if ship == "rto_delivered":
            record["fulfillmentStatus"] = "restocked"
        elif ship:
            record["fulfillmentStatus"] = "fulfilled"
        record.update({"totalPrice": rupees(total), "subtotalPrice": rupees(total), "customerId": buyer["id"],
                       "gateway": "cash_on_delivery" if cod else "razorpay"})
        if order["note"]:
            record["note"] = order["note"]
        if not cod:
            record["noteAttributes"] = [
                {"name": "razorpay_order_id", "value": f"order_ALB{order['id']}"},
                {"name": "razorpay_payment_id", "value": f"pay_ALB{order['id']}"}]
        record["lineItems"] = [
            {"id": order["id"] * 10 + i + 1, "variantId": VARIANTS[sku]["variantId"],
             "productId": VARIANTS[sku]["productId"], "title": line_title(sku), "sku": sku, "quantity": qty,
             "price": rupees(VARIANTS[sku]["price"])} for i, (sku, qty) in enumerate(order["lines"])]
        street, city, code, state, pincode = order["address"]
        record["shippingAddress"] = {"firstName": buyer["first"], "lastName": buyer["last"], "address1": street,
                                     "city": city, "province": state, "provinceCode": code, "country": "India",
                                     "countryCode": "IN", "zip": pincode, "phone": buyer["phone"]}
        out_orders.append(record)
        if ship:
            shipment = {"ready_to_ship": "label_printed", "in_transit": "in_transit", "delivered": "delivered",
                        "ndr": "attempted_delivery", "rto_initiated": "failure", "rto_delivered": "failure"}[ship]
            fulfillments.append({"id": order["id"] + 30000, "shop": SHOP, "orderId": order["id"],
                                 "status": "failure" if ship.startswith("rto") else "success",
                                 "shipmentStatus": shipment, "trackingCompany": order["courier"],
                                 "trackingNumber": awb(order), "createdAt": iso(order["shipped"])})
        if refund:
            reference = "" if cod else f"rfnd_ALB{order['id']}"
            refunds.append({"id": order["id"] * 100 + 1, "shop": SHOP, "orderId": order["id"],
                            "createdAt": iso(refund["at"]), "note": refund["note"], "currency": "INR",
                            "gateway": "cash_on_delivery" if cod else "razorpay",
                            **({"authorization": reference} if reference else {}),
                            "amount": rupees(refund_amount(order)),
                            "lineItems": [{"id": order["id"] * 100 + 11 + n, "lineItemId": order["id"] * 10 + i + 1,
                                           "quantity": order["lines"][i][1], "restockType": refund["restock"],
                                           "subtotal": rupees(VARIANTS[order["lines"][i][0]]["price"] *
                                                              order["lines"][i][1])}
                                          for n, i in enumerate(refund["lines"])]})
    founder = STAFF["meera"]
    shop = {"id": 520, "name": NAME, "email": f"meera@{DOMAIN}", "domain": SHOP, "myshopifyDomain": SHOP,
            "currency": "INR", "country": "IN", "countryCode": "IN", "countryName": "India",
            "province": "Maharashtra", "provinceCode": "MH", "city": "Pune", "address1": WAREHOUSE["address"],
            "zip": WAREHOUSE["pincode"], "phone": founder[2], "shopOwner": f"{founder[0]} {founder[1]}",
            "ianaTimezone": "Asia/Kolkata", "timezone": "(GMT+05:30) Asia/Kolkata", "moneyFormat": "₹{{amount}}",
            "primaryLocale": "en", "weightUnit": "kg", "createdAt": "2025-09-01T00:00:00Z"}
    return {"currentShop": SHOP, "shops": [shop], "products": PRODUCTS, "customers": customers,
            "orders": out_orders, "fulfillments": fulfillments, "refunds": refunds}


def razorpay_state(orders):
    out_orders, payments, refunds = [], [], []
    for order in orders:
        if order["pay"] == "cod":
            continue
        paise, stamp, buyer = order_total(order) * 100, int(order["at"].timestamp()), order["customer"]
        notes = {"shop": KEY, "order_id": str(order["id"])}
        refunded = refund_amount(order) * 100 if order["refund"] else 0
        out_orders.append({"id": f"order_ALB{order['id']}", "amount": paise, "amountPaid": paise, "amountDue": 0,
                           "currency": "INR", "receipt": str(order["id"]), "status": "paid", "attempts": 1,
                           "notes": notes, "createdAt": stamp})
        payments.append({"id": f"pay_ALB{order['id']}", "amount": paise, "currency": "INR",
                         "status": "refunded" if refunded == paise else "captured",
                         "orderId": f"order_ALB{order['id']}", "method": order["pay"], "amountRefunded": refunded,
                         "refundStatus": "" if not refunded else "full" if refunded == paise else "partial",
                         "captured": True, "description": f"{NAME} order {order['id']}", "email": buyer["email"],
                         "contact": buyer["phone"], "vpa": "", "notes": notes, "fee": 0, "tax": 0,
                         "international": False, "createdAt": stamp + 45})
        if refunded:
            refunds.append({"id": f"rfnd_ALB{order['id']}", "paymentId": f"pay_ALB{order['id']}",
                            "amount": refunded, "currency": "INR", "status": "processed",
                            "speedRequested": "normal", "speedProcessed": "normal", "receipt": "",
                            "notes": {"order_id": str(order["id"]), "reason": order["refund"]["note"]},
                            "createdAt": int(order["refund"]["at"].timestamp())})
    return {"orders": out_orders, "payments": payments, "refunds": refunds, "paymentLinks": []}


def shiprocket_items(order, indexes):
    return [{"name": line_title(order["lines"][i][0]), "sku": order["lines"][i][0], "units": order["lines"][i][1],
             "sellingPrice": VARIANTS[order["lines"][i][0]]["price"]} for i in indexes]


def shiprocket_state(orders):
    farah = STAFF["farah"]
    out_orders, returns = [], []
    for order in orders:
        if not order["ship"]:
            continue
        buyer = order["customer"]
        street, city, code, _, pincode = order["address"]
        person = {"customerName": f"{buyer['first']} {buyer['last']}", "customerEmail": buyer["email"],
                  "customerPhone": buyer["phone"], "address": street, "address2": "", "city": city, "state": code,
                  "pincode": pincode, "country": "IN", "pickupLocation": WAREHOUSE["location"]}
        cod = order["pay"] == "cod"
        placed = order["at"].strftime("%Y-%m-%d %H:%M")
        out_orders.append({
            "id": str(order["id"]), "channelOrderId": str(order["id"]), "channelName": NAME,
            "status": order["ship"], "awb": awb(order), "courierId": COURIERS[order["courier"]],
            "courierName": order["courier"], "shipmentId": str(order["id"] + 10000), **person,
            "paymentMethod": "COD" if cod else "Prepaid",
            "paymentStatus": "pending" if cod and order["ship"] != "delivered" else "paid",
            "subTotal": order_total(order), "orderDate": placed,
            "ndrReason": order["ndr"][0] if order["ndr"] else "", "ndrAttempts": order["ndr"][1] if order["ndr"] else 0,
            "items": shiprocket_items(order, range(len(order["lines"])))})
        if order["return"]:
            items = shiprocket_items(order, order["return"]["lines"])
            returns.append({"id": f"RET-{order['id']}", "orderId": str(order["id"]),
                            "shipmentId": str(order["id"] + 50000), "channelName": NAME, "status": "initiated",
                            "forwardShipmentStatus": "", **person,
                            "subTotal": sum(i["units"] * i["sellingPrice"] for i in items), "orderDate": placed,
                            "awb": "", "courierName": "", "items": items})
    return {"companyId": 2050001,
            "user": {"id": 2050002, "firstName": farah[0], "lastName": farah[1], "email": f"farah@{DOMAIN}",
                     "createdAt": "2025-09-01 09:00:00"},
            "couriers": [{"id": number, "name": name} for name, number in COURIERS.items()],
            "pickups": [{"id": "pickup-pnq-1", "location": WAREHOUSE["location"], "name": f"{farah[0]} {farah[1]}",
                         "email": f"farah@{DOMAIN}", "phone": farah[2], "address": WAREHOUSE["address"],
                         "address2": WAREHOUSE["address2"], "city": WAREHOUSE["city"], "state": WAREHOUSE["state"],
                         "country": "IN", "pincode": WAREHOUSE["pincode"]}],
            "orders": out_orders, "returns": returns}


def gupshup_state(orders, campaign_messages):
    rohan = STAFF["rohan"]
    messages = list(ANCHOR_MESSAGES) + list(campaign_messages)
    for order in orders:
        if order["anchor"] or not order["ship"] or order["ship"] == "ready_to_ship":
            continue
        buyer, number = order["customer"], order["id"]
        sent = order["shipped"] + dt.timedelta(minutes=20)
        messages.append(message(f"msg_{number}", sent,
                                f"Order {number} update: in transit with {order['courier']}. AWB {awb(order)}.",
                                to=buyer, kind="template"))
        if order["ship"] == "delivered":
            when = dt.datetime.combine(order["delivered"], dt.time(13, 0), IST).astimezone(UTC)
            messages.append(message(f"msg_{number}_delivered", when,
                                    f"Order {number} update: delivered on {order['delivered'].day} "
                                    f"{order['delivered']:%B}.", to=buyer, kind="template"))
        if order["ship"] in ("ndr", "rto_initiated", "rto_delivered"):
            messages.append(message(f"msg_{number}_confirm", order["shipped"] + dt.timedelta(days=3),
                                    f"We tried to deliver order {number}. Reply YES to confirm delivery, or tell us "
                                    "a better time.", to=buyer, kind="template",
                                    status="read" if number % 3 else "delivered"))
        if order["refund"]:
            reference = f"rfnd_ALB{number} " if order["pay"] != "cod" else ""
            messages.append(message(f"msg_{number}_refund", order["refund"]["at"] + dt.timedelta(minutes=5),
                                    f"Your refund {reference}of ₹{refund_amount(order):,} for order {number} has "
                                    "been issued.", to=buyer))
    messages.sort(key=lambda m: (m["timestamp"], m["messageId"]))
    address = {"addressLine1": WAREHOUSE["address"], "addressLine2": WAREHOUSE["address2"], "city": "Pune",
               "state": "MH", "country": "IN", "pinCode": WAREHOUSE["pincode"]}
    site = f"https://{DOMAIN}"
    app = {"id": "app_alb", "name": NAME, "phone": WHATSAPP_PHONE,
           "about": f"{NAME} order updates and new collections.",
           "business": {"name": NAME, **address, "contactName": f"{rohan[0]} {rohan[1]}", "contactNumber": rohan[2],
                        "email": f"rohan@{DOMAIN}", "website": site, "vertical": "RETAIL", "emailVerified": True,
                        "tncAccepted": True},
           "profile": {"addressLine1": address["addressLine1"], "addressLine2": address["addressLine2"],
                       "city": "Pune", "country": "IN",
                       "desc": "Cotton and linen clothing, accessories and home textiles, made with handloom and "
                               "block-print workshops.",
                       "pinCode": address["pinCode"], "profileEmail": f"rohan@{DOMAIN}", "state": "MH",
                       "vertical": "RETAIL", "website1": site, "website2": f"https://{SHOP}"}}
    return {"app": app, "templates": TEMPLATES, "messages": messages}


def rakhi_campaign_messages(orders):
    """The two Rakhi sends, to customers who had ordered before each send."""
    rng, out, ritu = random.Random(f"{SEED}-rakhi"), [], ANCHOR_CUSTOMERS["ritu"]["id"]
    for round_number, sent in enumerate(RAKHI_SENDS, start=1):
        seen = set()
        for order in orders:
            buyer = order["customer"]
            if order["at"] >= sent or buyer["id"] in seen or buyer["id"] == ritu:
                continue
            seen.add(buyer["id"])
            if rng.random() < 0.32:
                status = rng.choices(["read", "delivered", "failed"], [58, 37, 5])[0]
                out.append(message(f"msg_camp_rakhi{round_number}_{buyer['id']}",
                                   sent + dt.timedelta(seconds=len(out) % 600), RAKHI_TEXT, to=buyer,
                                   kind="template", status=status))
    return out


def purchase_events(orders):
    events = []
    for order in orders:
        source, medium, campaign = order["ga"]
        events.append({"propertyId": PROPERTY, "date": str(order["at"].astimezone(IST).date()),
                       "eventName": "purchase", "transactionId": str(order["id"]), "sessionSource": source,
                       "sessionMedium": medium, "sessionCampaignName": campaign, "eventCount": 1,
                       "transactions": 1, "purchaseRevenue": order_total(order), "itemRefundAmount": 0})
        if order["refund"]:
            events.append({"propertyId": PROPERTY, "date": str(order["refund"]["at"].astimezone(IST).date()),
                           "eventName": "refund", "transactionId": str(order["id"]), "sessionSource": "",
                           "sessionMedium": "", "sessionCampaignName": "", "eventCount": 1, "transactions": 0,
                           "purchaseRevenue": 0, "itemRefundAmount": refund_amount(order)})
    return events


def traffic_events(insights):
    """Daily visits by channel. Paid visits follow the day's ad clicks."""
    clicks = {}
    for row in insights:
        key = (row["campaign_id"], row["date_start"])
        clicks[key] = clicks.get(key, 0) + int(row["clicks"])
    events = []
    for on in days(START, LAST_FULL_DAY):
        rng = random.Random(f"{SEED}-traffic-{on}")
        weekend = 1.15 if on.weekday() >= 5 else 1.0
        for key, source, medium, campaign, _, _ in CHANNELS:
            if key == "rakhi-whatsapp":
                since = [(on - send.astimezone(IST).date()).days for send in RAKHI_SENDS]
                sessions = sum({0: 260, 1: 120, 2: 50}.get(gap, 0) for gap in since)
            elif campaign:
                sessions = round(clicks.get((CAMPAIGN_BY_KEY[campaign][0], str(on)), 0) * 0.82)
            else:
                sessions = round({"search": 380, "direct": 220, "social": 140}[key] * weekend * rng.uniform(0.85, 1.15))
            if not sessions:
                continue
            funnel = [("session_start", sessions), ("page_view", round(sessions * rng.uniform(3.0, 3.8))),
                      ("add_to_cart", round(sessions * rng.uniform(0.05, 0.09))),
                      ("begin_checkout", round(sessions * rng.uniform(0.02, 0.04)))]
            for name, count in funnel:
                events.append({"propertyId": PROPERTY, "date": str(on), "eventName": name,
                               "transactionId": f"{name}-{on}-{key}", "sessionSource": source,
                               "sessionMedium": medium, "sessionCampaignName": campaign, "eventCount": count,
                               "transactions": 0, "purchaseRevenue": 0, "itemRefundAmount": 0})
    return events


def ga4_state(orders, traffic):
    events = purchase_events(orders) + traffic
    events.sort(key=lambda e: (e["date"], e["eventName"], e["transactionId"]))
    return {"properties": [{"propertyId": PROPERTY, "displayName": f"{NAME} – Web", "currencyCode": "INR",
                            "timeZone": "Asia/Kolkata"}], "events": events, "audienceExports": []}


def meta_state(adsets, first):
    insights = [insight(adset, on) for adset in adsets for on in adset_days(adset, first)]
    return {"accounts": [{"id": ACCOUNT, "name": NAME, "currency": "INR"}],
            "campaigns": [{"id": c[0], "account_id": ACCOUNT, "name": c[1], "status": c[3]} for c in CAMPAIGNS],
            "adsets": [{"id": a[0], "account_id": ACCOUNT, "campaign_id": a[1], "name": a[2], "status": a[3],
                        "daily_budget": str(a[4] * 100)} for a in adsets],
            "insights": insights}


# ---------------------------------------------------------------- write

VERSIONS = {"shopify": "2024-10", "razorpay": "v1", "shiprocket": "v1", "gupshup": "v1", "ga4": "v1beta",
            "meta-ads": "v1"}


# Each resource writes its records back in a fixed order. Scenarios are stored
# in that order so a load followed by a dump reproduces the file.
DUMP_ORDER = {
    "shopify": {k: (lambda row: row["id"]) for k in ("products", "customers", "orders", "fulfillments", "refunds")},
    "razorpay": {k: (lambda row: row["id"]) for k in ("orders", "payments", "refunds")},
    "shiprocket": {k: (lambda row: row["id"]) for k in ("couriers", "pickups", "orders", "returns")},
    "ga4": {"events": lambda row: (row["date"], row["transactionId"], row["eventName"])},
}


def save(resource, suffix, state):
    for collection, order in DUMP_ORDER.get(resource, {}).items():
        state[collection] = sorted(state[collection], key=order)
    envelope = {"$contract": "fabricate.scenario", "$contractVersion": 1,
                "$id": f"{resource}.{KEY}{suffix}.v1", "$resource": resource,
                "$resourceVersion": VERSIONS[resource]}
    # One record per line keeps large datasets inspectable without bloating them.
    lines = [json.dumps(envelope, ensure_ascii=False)[:-1] + ', "state": {']
    for index, (key, value) in enumerate(state.items()):
        tail = "," if index < len(state) - 1 else ""
        if isinstance(value, list) and value:
            rows = ",\n".join("    " + json.dumps(row, ensure_ascii=False, separators=(",", ":")) for row in value)
            lines.extend([f"  {json.dumps(key)}: [", rows, "  ]" + tail])
        else:
            lines.append(f"  {json.dumps(key)}: {json.dumps(value, ensure_ascii=False)}{tail}")
    lines.append("}}")
    path = ROOT / f"resources/{resource}/scenarios/{KEY}{suffix}.v1.json"
    content = "\n".join(lines) + "\n"
    json.loads(content)
    if args.check:
        if not path.exists() or path.read_text() != content:
            raise SystemExit(f"dataset drift: {path}")
    else:
        path.write_text(content)
    counts = {k: len(v) for k, v in state.items() if isinstance(v, list)}
    print(f"{envelope['$id']}: {counts} {len(content):,} bytes")


def check_rules(orders, meta):
    """The cases the operating rules act on must be present in the data."""
    stock = {v["sku"]: v["inventoryQuantity"] for p in PRODUCTS for v in p["variants"]}
    week = {str(d) for d in days(day("2026-08-19"), LAST_FULL_DAY)}
    for adset in meta["adsets"]:
        code = adset["name"].split(" ")[0]
        sizes = ["M", "L", "XL"] if SIZES[code] == MEN else ["S", "M", "L"] if SIZES[code] == WOMEN else []
        sold_out = sum(1 for size in sizes if stock[f"{code}-{size}"] == 0)
        assert (sold_out >= 2) == (adset["id"] in ("230001", "230002")), f"pause rule: {adset['id']}"
        rows = [float(r["frequency"]) for r in meta["insights"] if r["adset_id"] == adset["id"] and r["date_start"] in week]
        if rows:
            assert (sum(rows) / len(rows) > 4.0) == (adset["id"] == "230003"), f"frequency rule: {adset['id']}"
    cutoff = FROZEN - dt.timedelta(days=14)
    for campaign in CAMPAIGNS:
        recent = [o for o in orders if o["ga"][2] == campaign[2] and o["at"] >= cutoff]
        if recent:
            share = sum(o["pay"] == "cod" for o in recent) / len(recent)
            assert (share > 0.5) == (campaign[2] == "mens-linen-reels"), f"COD rule: {campaign[2]} {share:.2f}"
    ids = [o["id"] for o in orders]
    assert ids == sorted(ids) and len(set(ids)) == len(ids), "order numbers must be unique and in time order"
    assert [o["at"] for o in orders] == sorted(o["at"] for o in orders), "orders must be in time order"


small_adsets = [a for a in ADSETS if a[8]]
small_meta = meta_state(small_adsets, day("2026-08-12"))
save("shopify", "", shopify_state(ANCHORS))
save("razorpay", "", razorpay_state(ANCHORS))
save("shiprocket", "", shiprocket_state(ANCHORS))
save("gupshup", "", gupshup_state(ANCHORS, []))
save("ga4", "", ga4_state(ANCHORS, []))
save("meta-ads", "", small_meta)
check_rules(ANCHORS, small_meta)

history = sorted(build_history() + ANCHORS, key=lambda o: o["id"])
scale_meta = meta_state(ADSETS, START)
check_rules(history, scale_meta)
save("shopify", "-scale", shopify_state(history))
save("razorpay", "-scale", razorpay_state(history))
save("shiprocket", "-scale", shiprocket_state(history))
save("gupshup", "-scale", gupshup_state(history, rakhi_campaign_messages(history)))
save("ga4", "-scale", ga4_state(history, traffic_events(scale_meta["insights"])))
save("meta-ads", "-scale", scale_meta)

cod = [o for o in history if o["pay"] == "cod"]
prepaid = [o for o in history if o["pay"] != "cod"]
settled = [o for o in history if o["ship"] in ("delivered", "rto_delivered")]


def came_back(group):
    done = [o for o in group if o in settled]
    return sum(o["ship"] == "rto_delivered" for o in done) / max(1, len(done))


print(f"orders {len(history)} ({history[0]['id']} to {history[-1]['id']}), "
      f"cash on delivery {len(cod) / len(history):.0%}, "
      f"not delivered: COD {came_back(cod):.0%}, prepaid {came_back(prepaid):.0%}, "
      f"open NDR {sum(o['ship'] == 'ndr' for o in history)}, "
      f"returns open {sum(bool(o['return']) for o in history)}, "
      f"refunds {sum(bool(o['refund']) for o in history)}")
