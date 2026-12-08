package console

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dumbmachine/fabricate/resources/all"
)

func TestScenarioViewSummarizesSeedData(t *testing.T) {
	manager := New(all.Registry())

	minimal, err := manager.Scenario("gmail.minimal.v1")
	if err != nil {
		t.Fatal(err)
	}
	if minimal.DisplayName != "Gmail" || minimal.Resource != "gmail" || scalarValue(minimal, "emailAddress") != "me@acme.example" {
		t.Fatalf("minimal view: %#v", minimal)
	}
	if !containsHost(minimal.ProviderHosts, "gmail.googleapis.com") {
		t.Fatalf("hosts: %#v", minimal.ProviderHosts)
	}
	if !minimal.Runnable || minimal.AppName != "Gmail" || minimal.AppURL != "/apps/gmail/gmail.minimal.v1/" {
		t.Fatalf("gmail product screen: %#v", minimal)
	}
	labels := collectionByKey(t, minimal, "labels")
	messages := collectionByKey(t, minimal, "messages")
	if labels.Total != 0 || messages.Total != 0 || labels.Shown != 0 || len(labels.Rows) != 0 {
		t.Fatalf("empty collections: labels %#v messages %#v", labels, messages)
	}

	acme, err := manager.Scenario("gmail.acme-corp.v1")
	if err != nil {
		t.Fatal(err)
	}
	if scalarValue(acme, "emailAddress") != "support@acme.example" {
		t.Fatalf("acme scalar: %#v", acme.Scalars)
	}
	acmeLabels := collectionByKey(t, acme, "labels")
	if acmeLabels.Total != 6 || acmeLabels.Shown != 6 || acmeLabels.Rows[0]["name"] != "Billing" || acmeLabels.Rows[0]["id"] != "Label_billing" {
		t.Fatalf("labels: %#v", acmeLabels)
	}
	acmeMessages := collectionByKey(t, acme, "messages")
	if acmeMessages.Total != 28 || acmeMessages.Shown != scenarioRowLimit || len(acmeMessages.Rows) != scenarioRowLimit {
		t.Fatalf("messages cap: total %d shown %d rows %d", acmeMessages.Total, acmeMessages.Shown, len(acmeMessages.Rows))
	}
	first := acmeMessages.Rows[0]
	if first["id"] != "msg-0001" || first["subject"] != "Charged twice for August invoice INV-4812" {
		t.Fatalf("first message: %#v", first)
	}
	if first["internalDate"] != "1787469300000" {
		t.Fatalf("internalDate: %q", first["internalDate"])
	}
	if utf8.RuneCountInString(first["body"]) > scenarioCellLimit || !strings.Contains(first["body"], "…") {
		t.Fatalf("body preview: %q", first["body"])
	}

	zones, err := manager.Scenario("cloudflare.acme-zones.v1")
	if err != nil {
		t.Fatal(err)
	}
	dns := collectionByKey(t, zones, "dns_records")
	if dns.Total != 213 || dns.Shown != scenarioRowLimit || len(dns.Columns) > scenarioColumnLimit {
		t.Fatalf("dns cap: %#v columns %d", dns.Total, len(dns.Columns))
	}

	crm, err := manager.Scenario("zohocrm.acme-pipeline.v1")
	if err != nil {
		t.Fatal(err)
	}
	if crm.Runnable || crm.DisplayName != "Zoho CRM" || crm.AppURL != "/apps/zohocrm/zohocrm.acme-pipeline.v1/" {
		t.Fatalf("crm view: %#v", crm)
	}
	leads := collectionByKey(t, crm, "leads")
	if leads.Total != 5 {
		t.Fatalf("crm leads: %#v", leads)
	}

	for _, id := range []string{"gmail.missing.v1", "not-a-scenario", ""} {
		_, err := manager.Scenario(id)
		var unknown unknownScenarioError
		if !errors.As(err, &unknown) {
			t.Fatalf("scenario %q error: %v", id, err)
		}
	}
}

func TestScenarioRouteAndResourceIcons(t *testing.T) {
	manager := New(all.Registry())
	server := httptest.NewServer(manager.Handler())
	t.Cleanup(server.Close)

	response := get(t, server.URL+"/api/scenarios/gmail.acme-corp.v1")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", response.StatusCode, readBody(t, response))
	}
	var view ScenarioView
	decodeJSON(t, response, &view)
	if view.ID != "gmail.acme-corp.v1" || len(view.Collections) == 0 {
		t.Fatalf("view: %#v", view)
	}

	missing := get(t, server.URL+"/api/scenarios/gmail.missing.v1")
	missingBody := readBody(t, missing)
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing status %d: %s", missing.StatusCode, missingBody)
	}

	for _, path := range []string{"/integrations/gmail.svg", "/integrations/slack.svg", "/integrations/shiprocket.png"} {
		icon := get(t, server.URL+path)
		body := readBody(t, icon)
		if icon.StatusCode != http.StatusOK || strings.Contains(body, "<html") {
			t.Fatalf("%s status %d: %s", path, icon.StatusCode, body[:min(80, len(body))])
		}
		if strings.HasSuffix(path, ".svg") && !strings.Contains(body, "<svg") {
			t.Fatalf("%s is not an svg", path)
		}
	}

	desk := get(t, server.URL+"/apps/zohodesk/zohodesk.acme-desk.v1/")
	deskBody := readBody(t, desk)
	if desk.StatusCode != http.StatusOK || !strings.Contains(deskBody, `"scenario":"zohodesk.acme-desk.v1"`) || !strings.Contains(deskBody, "/apps/assets/") {
		t.Fatalf("desk screen status %d: %s", desk.StatusCode, deskBody[:min(180, len(deskBody))])
	}
	crmDoc := get(t, server.URL+"/api/scenarios/zohocrm.acme-pipeline.v1/document")
	crmBody := readBody(t, crmDoc)
	if crmDoc.StatusCode != http.StatusOK || !strings.Contains(crmBody, "Northwind renewal") {
		t.Fatalf("crm document status %d: %s", crmDoc.StatusCode, crmBody[:min(180, len(crmBody))])
	}
	mail := get(t, server.URL+"/apps/gmail/gmail.acme-corp.v1/")
	mailBody := readBody(t, mail)
	if mail.StatusCode != http.StatusOK || !strings.Contains(mailBody, `"scenario":"gmail.acme-corp.v1"`) || !strings.Contains(mailBody, "/apps/assets/") {
		t.Fatalf("gmail screen status %d: %s", mail.StatusCode, mailBody[:min(180, len(mailBody))])
	}
	missingApp := get(t, server.URL+"/apps/slack/slack.missing.v1/")
	missingApp.Body.Close()
	if missingApp.StatusCode != http.StatusNotFound {
		t.Fatalf("slack screen status %d", missingApp.StatusCode)
	}

	page := get(t, server.URL+"/environments")
	pageBody := readBody(t, page)
	if page.StatusCode != http.StatusOK || !strings.Contains(pageBody, "Fabricate") {
		t.Fatalf("environments page status %d", page.StatusCode)
	}
}

func TestHubSpotProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("hubspot.acme-pipeline.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "HubSpot" || view.AppURL != "/apps/hubspot/hubspot.acme-pipeline.v1/" {
		t.Fatalf("hubspot product screen: %#v", view)
	}
}

func TestPipedriveProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("pipedrive.acme-pipeline.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Pipedrive" || view.AppURL != "/apps/pipedrive/pipedrive.acme-pipeline.v1/" {
		t.Fatalf("pipedrive product screen: %#v", view)
	}
}

func TestCloseProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("close.acme-pipeline.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Close" || view.AppURL != "/apps/close/close.acme-pipeline.v1/" {
		t.Fatalf("close product screen: %#v", view)
	}
}

func TestAttioProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("attio.acme-workspace.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Attio" || view.AppURL != "/apps/attio/attio.acme-workspace.v1/" {
		t.Fatalf("attio product screen: %#v", view)
	}
}

func TestIntercomProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("intercom.acme-inbox.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Intercom" || view.AppURL != "/apps/intercom/intercom.acme-inbox.v1/" {
		t.Fatalf("intercom product screen: %#v", view)
	}
}

func TestMailgunProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("mailgun.acme-outbox.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Mailgun" || view.AppURL != "/apps/mailgun/mailgun.acme-outbox.v1/" {
		t.Fatalf("mailgun product screen: %#v", view)
	}
}

func TestMailchimpProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("mailchimp.acme-audience.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Mailchimp" || view.AppURL != "/apps/mailchimp/mailchimp.acme-audience.v1/" {
		t.Fatalf("mailchimp product screen: %#v", view)
	}
}

func TestResendProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("resend.acme-outbox.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Resend" || view.AppURL != "/apps/resend/resend.acme-outbox.v1/" {
		t.Fatalf("resend product screen: %#v", view)
	}
}

func TestSendGridProductScreen(t *testing.T) {
	manager := New(all.Registry())
	for _, id := range []string{"sendgrid.acme-outbox.v1", "sendgrid.acme-deliverability.v1"} {
		view, err := manager.Scenario(id)
		if err != nil {
			t.Fatal(err)
		}
		if !view.Runnable || view.AppName != "SendGrid" || view.AppURL != "/apps/sendgrid/"+id+"/" {
			t.Fatalf("sendgrid product screen: %#v", view)
		}
	}
}

func TestCloudflareProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("cloudflare.acme-zones.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Cloudflare" || view.AppURL != "/apps/cloudflare/cloudflare.acme-zones.v1/" {
		t.Fatalf("cloudflare product screen: %#v", view)
	}
}

func TestDigitalOceanProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("digitalocean.acme-droplets.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "DigitalOcean" || view.AppURL != "/apps/digitalocean/digitalocean.acme-droplets.v1/" {
		t.Fatalf("digitalocean product screen: %#v", view)
	}
}

func TestAsanaProductScreen(t *testing.T) {
	manager := New(all.Registry())
	view, err := manager.Scenario("asana.acme-sprint.v1")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Runnable || view.AppName != "Asana" || view.AppURL != "/apps/asana/asana.acme-sprint.v1/" {
		t.Fatalf("asana product screen: %#v", view)
	}
}

func collectionByKey(t *testing.T, view ScenarioView, key string) ScenarioCollection {
	t.Helper()
	for _, collection := range view.Collections {
		if collection.Key == key {
			return collection
		}
	}
	t.Fatalf("missing collection %s in %#v", key, view.Collections)
	return ScenarioCollection{}
}

func scalarValue(view ScenarioView, key string) string {
	for _, scalar := range view.Scalars {
		if scalar.Key == key {
			return scalar.Value
		}
	}
	return ""
}
