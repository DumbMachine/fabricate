package all

import "testing"

func TestRegistryContainsOfficialResources(t *testing.T) {
	registry := Registry()
	want := []string{"airbyte", "asana", "attio", "bamboohr", "canny", "carta", "chargebee", "close", "cloudflare", "datadog", "digitalocean", "docusign", "freshdesk", "ga4", "gainsight", "github", "gmail", "googlecalendar", "googledrive", "greenhouse", "gupshup", "helpscout", "highlevel", "hubspot", "impact", "instagram", "intercom", "ironclad", "jsm", "linkedin", "mailchimp", "mailgun", "meta-ads", "monid", "okta", "outreach", "pipedrive", "razorpay", "redshift", "resend", "search-console", "sendgrid", "serp", "shiprocket", "shopify", "slack", "statuspage", "stripe", "vanta", "wordpress", "x", "zendesk", "zohobooks", "zohodesk", "zohoinventory"}
	for _, id := range want {
		if _, ok := registry.Get(id); !ok {
			t.Fatalf("%s is not registered", id)
		}
	}
	descriptors := registry.Descriptors()
	if len(descriptors) != len(want) {
		t.Fatalf("descriptor count = %d, want %d (%+v)", len(descriptors), len(want), descriptors)
	}
	for i, id := range want {
		if descriptors[i].ID != id {
			t.Fatalf("descriptors[%d] = %s, want %s", i, descriptors[i].ID, id)
		}
	}
}
