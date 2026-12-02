package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestBundleRewritesCrossFileRefs(t *testing.T) {
	modules := map[string]string{
		"Ticket.json": `{"openapi":"3.1.0","info":{"title":"t"},"paths":{"/tickets":{"get":{"operationId":"getTickets",
			"parameters":[{"$ref":"./Common.json#/components/parameters/OrgId"}],
			"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/Ticket"}}}}}}}},
			"components":{"schemas":{"Ticket":{"type":"object","properties":{"contact":{"$ref":"./Contact.json#/components/schemas/Contact"}}},
			"Error":{"type":"string"}},"securitySchemes":{"cookie":{"$ref":"./Common.json#/components/securitySchemes/cookie"},"oauth":{"type":"oauth2","flows":{"authorizationCode":{"scopes":{"Desk.tickets.READ":"read tickets"}}}}}}}`,
		"Thread.json": `{"paths":{"/threads":{"get":{"operationId":"getThreads","responses":{"200":{"description":"ok"}}}}},
			"components":{"schemas":{"Error":{"type":"integer"},"Ticket_Same":{"type":"string"}},"securitySchemes":{"oauth":{"type":"oauth2","flows":{"authorizationCode":{"scopes":{"Desk.threads.READ":"read threads"}}}}}}}`,
		"Contact.json": `{"components":{"schemas":{"Contact":{"type":"object","properties":{"self":{"$ref":"#/components/schemas/Contact"},"org":{"$ref":"./Common.json#/components/parameters/OrgId"}}}}}}`,
		"Common.json":  `{"components":{"parameters":{"OrgId":{"name":"orgId","in":"header","schema":{"type":"string"}}},"securitySchemes":{"cookie":{"type":"apiKey","in":"cookie","name":"c"}}}}`,
	}
	b := newBundler(func(name string) (map[string]any, error) {
		raw, ok := modules[name]
		if !ok {
			return nil, fmt.Errorf("no module %s", name)
		}
		var doc map[string]any
		return doc, json.Unmarshal([]byte(raw), &doc)
	})
	doc, err := b.bundle([]string{"Ticket.json", "Thread.json"})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(doc)
	text := string(encoded)
	if strings.Contains(text, ".json#") {
		t.Fatalf("cross-file refs remain: %s", text)
	}
	components := doc["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	for _, name := range []string{"Ticket", "Contact", "Error", "Thread_Error"} {
		if _, ok := schemas[name]; !ok {
			t.Fatalf("schema %s missing: %v", name, schemas)
		}
	}
	if cookie := components["securitySchemes"].(map[string]any)["cookie"].(map[string]any); cookie["type"] != "apiKey" {
		t.Fatalf("aliased scheme was not resolved: %v", cookie)
	}
	if len(components["securitySchemes"].(map[string]any)) != 2 {
		t.Fatalf("security schemes were duplicated: %v", components["securitySchemes"])
	}
	if !strings.Contains(text, "Desk.threads.READ") || !strings.Contains(text, "Desk.tickets.READ") {
		t.Fatalf("scopes were not merged: %v", components["securitySchemes"])
	}
	if _, ok := components["parameters"].(map[string]any)["OrgId"]; !ok {
		t.Fatal("parameter OrgId missing")
	}
	if len(doc["paths"].(map[string]any)) != 2 || doc["openapi"] != "3.1.0" {
		t.Fatalf("paths or header lost: %v", doc)
	}
}

func TestBundleFailsOnMissingComponent(t *testing.T) {
	b := newBundler(func(name string) (map[string]any, error) {
		var doc map[string]any
		_ = json.Unmarshal([]byte(`{"paths":{"/x":{"get":{"responses":{"200":{"$ref":"./Common.json#/components/responses/Nope"}}}}}}`), &doc)
		if name == "Common.json" {
			return map[string]any{"components": map[string]any{}}, nil
		}
		return doc, nil
	})
	if _, err := b.bundle([]string{"X.json"}); err == nil || !strings.Contains(err.Error(), "does not define") {
		t.Fatalf("err = %v", err)
	}
}
