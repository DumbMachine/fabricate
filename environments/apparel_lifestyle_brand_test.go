package environments_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/environments"
	"github.com/dumbmachine/fabricate/resources/all"
	"github.com/dumbmachine/fabricate/scenario"

	_ "modernc.org/sqlite"
)

// The apparel-lifestyle-brand world is one brand seen from six APIs. These
// tests hold the facts in docs/apparel-lifestyle-brand-world.md: every
// scenario loads, an order joins across services, and the scale scenarios
// only add to the small ones.

type apparelState map[string]map[string]json.RawMessage

func loadApparelEnvironment(t *testing.T, name string) apparelState {
	t.Helper()
	spec, err := environments.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Services) != 6 {
		t.Fatalf("%s has %d services, want 6", name, len(spec.Services))
	}
	registry := all.Registry()
	out := apparelState{}
	for service, declared := range spec.Services {
		resource, ok := registry.Get(declared.Resource)
		if !ok {
			t.Fatalf("%s: unknown resource %q", name, declared.Resource)
		}
		doc, err := resource.Scenario(declared.Scenario)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		ctx := context.Background()
		codec := resource.Scenarios()
		if err := codec.Validate(ctx, doc); err != nil {
			t.Fatalf("%s: %s: %v", name, declared.Scenario, err)
		}
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), service+".db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if err := codec.Initialize(ctx, db); err != nil {
			t.Fatalf("%s: %s: initialize: %v", name, declared.Scenario, err)
		}
		if err := codec.Load(ctx, db, doc); err != nil {
			t.Fatalf("%s: %s: load: %v", name, declared.Scenario, err)
		}
		dumped, err := codec.Dump(ctx, db, doc.Metadata())
		if err != nil {
			t.Fatalf("%s: %s: dump: %v", name, declared.Scenario, err)
		}
		before, err := scenario.CanonicalJSON(doc)
		if err != nil {
			t.Fatal(err)
		}
		after, err := scenario.CanonicalJSON(dumped)
		if err != nil {
			t.Fatal(err)
		}
		if string(before) != string(after) {
			t.Fatalf("%s: %s does not round trip through the database", name, declared.Scenario)
		}
		var state map[string]json.RawMessage
		if err := json.Unmarshal(doc.State, &state); err != nil {
			t.Fatal(err)
		}
		out[service] = state
	}
	return out
}

func apparelRows(t *testing.T, state apparelState, service, collection string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal(state[service][collection], &rows); err != nil {
		t.Fatalf("%s.%s: %v", service, collection, err)
	}
	return rows
}

func apparelRow(t *testing.T, state apparelState, service, collection, key string, value any) map[string]any {
	t.Helper()
	for _, row := range apparelRows(t, state, service, collection) {
		if reflect.DeepEqual(row[key], value) {
			return row
		}
	}
	t.Fatalf("%s.%s has no row with %s = %v", service, collection, key, value)
	return nil
}

func TestApparelLifestyleBrandOrderJoinsAcrossServices(t *testing.T) {
	for _, name := range []string{"apparel-lifestyle-brand", "apparel-lifestyle-brand-scale"} {
		t.Run(name, func(t *testing.T) {
			state := loadApparelEnvironment(t, name)

			order := apparelRow(t, state, "shopify", "orders", "id", float64(20395))
			if order["totalPrice"] != "4480.00" || order["financialStatus"] != "paid" || order["gateway"] != "razorpay" {
				t.Fatalf("shopify order 20395 = %v", order)
			}
			payment := apparelRow(t, state, "razorpay", "payments", "id", "pay_ALB20395")
			if payment["amount"] != float64(448000) || payment["method"] != "upi" || payment["orderId"] != "order_ALB20395" {
				t.Fatalf("razorpay payment = %v", payment)
			}
			shipment := apparelRow(t, state, "shiprocket", "orders", "awb", "SR20395AWB")
			if shipment["channelOrderId"] != "20395" || shipment["status"] != "delivered" || shipment["courierName"] != "Delhivery" {
				t.Fatalf("shiprocket shipment = %v", shipment)
			}
			sent := apparelRow(t, state, "gupshup", "messages", "messageId", "msg_20395")
			if !strings.Contains(sent["text"].(string), "20395") {
				t.Fatalf("gupshup message = %v", sent)
			}
			purchase := apparelRow(t, state, "ga4", "events", "transactionId", "20395")
			if purchase["sessionCampaignName"] != "summer-linen-prospecting" || purchase["purchaseRevenue"] != float64(4480) {
				t.Fatalf("ga4 purchase = %v", purchase)
			}
			campaign := apparelRow(t, state, "meta-ads", "campaigns", "id", "220001")
			if campaign["name"] != "Summer Linen · Prospecting" || campaign["status"] != "ACTIVE" {
				t.Fatalf("meta campaign = %v", campaign)
			}

			// Cash on delivery never reaches the payment gateway.
			cod := apparelRow(t, state, "shopify", "orders", "id", float64(20410))
			if cod["gateway"] != "cash_on_delivery" || cod["financialStatus"] != "pending" {
				t.Fatalf("shopify order 20410 = %v", cod)
			}
			for _, row := range apparelRows(t, state, "razorpay", "payments") {
				if row["id"] == "pay_ALB20410" {
					t.Fatal("cash on delivery order 20410 has a Razorpay payment")
				}
			}
			ndr := apparelRow(t, state, "shiprocket", "orders", "awb", "SR20410AWB")
			if ndr["status"] != "ndr" || ndr["paymentMethod"] != "COD" || ndr["ndrAttempts"] != float64(2) {
				t.Fatalf("shiprocket shipment 20410 = %v", ndr)
			}

			// The advertised kurta is sold out in two core sizes.
			product := apparelRow(t, state, "shopify", "products", "title", "Linen Straight Kurta")
			stock := map[string]float64{}
			for _, variant := range product["variants"].([]any) {
				fields := variant.(map[string]any)
				stock[fields["sku"].(string)] = fields["inventoryQuantity"].(float64)
			}
			if stock["ALB-KUR-101-M"] != 0 || stock["ALB-KUR-101-L"] != 0 || stock["ALB-KUR-101-S"] != 4 {
				t.Fatalf("kurta stock = %v", stock)
			}
			adset := apparelRow(t, state, "meta-ads", "adsets", "id", "230001")
			if !strings.HasPrefix(adset["name"].(string), "ALB-KUR-101 ") || adset["status"] != "ACTIVE" || adset["daily_budget"] != "600000" {
				t.Fatalf("meta ad set = %v", adset)
			}
		})
	}
}

func TestApparelLifestyleBrandScaleOnlyAddsToSmall(t *testing.T) {
	small := loadApparelEnvironment(t, "apparel-lifestyle-brand")
	scale := loadApparelEnvironment(t, "apparel-lifestyle-brand-scale")
	for service, collections := range small {
		for collection, raw := range collections {
			var rows []json.RawMessage
			if json.Unmarshal(raw, &rows) != nil {
				// A single object, such as the Shopify current shop, must be identical.
				if string(raw) != string(scale[service][collection]) {
					t.Errorf("%s.%s differs between small and scale", service, collection)
				}
				continue
			}
			var scaleRows []json.RawMessage
			if err := json.Unmarshal(scale[service][collection], &scaleRows); err != nil {
				t.Fatalf("%s.%s: %v", service, collection, err)
			}
			present := make(map[string]struct{}, len(scaleRows))
			for _, row := range scaleRows {
				present[string(row)] = struct{}{}
			}
			for _, row := range rows {
				if _, ok := present[string(row)]; !ok {
					t.Errorf("%s.%s: scale is missing or changed %s", service, collection, row)
				}
			}
			if len(scaleRows) < len(rows) {
				t.Errorf("%s.%s: scale has %d rows, small has %d", service, collection, len(scaleRows), len(rows))
			}
		}
	}
	if orders := len(apparelRows(t, scale, "shopify", "orders")); orders < 1500 {
		t.Fatalf("scale has %d orders, want at least 1500", orders)
	}
}

func TestApparelLifestyleBrandScenariosMatchGenerator(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	out, err := exec.Command(python, filepath.Join("..", "examples", "apparel-lifestyle-brand", "build_dataset.py"), "--check").CombinedOutput()
	if err != nil {
		t.Fatalf("committed scenarios differ from the generator; run examples/apparel-lifestyle-brand/build_dataset.py\n%s", out)
	}
}
