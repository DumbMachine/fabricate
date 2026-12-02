package main

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestStripCodegenIncompatibilities(t *testing.T) {
	doc := map[string]any{
		"info": map[string]any{"title": "Example", "x-internal": true},
		"components": map[string]any{
			"schemas": map[string]any{
				"Task": map[string]any{
					"type":     "object",
					"readOnly": true,
					"properties": map[string]any{
						"gid": map[string]any{"type": "string", "readOnly": true, "writeOnly": false},
					},
				},
			},
		},
	}
	stripCodegenIncompatibilities(doc, false)
	info := doc["info"].(map[string]any)
	if _, ok := info["x-internal"]; ok {
		t.Fatal("x- keys should be stripped")
	}
	task := doc["components"].(map[string]any)["schemas"].(map[string]any)["Task"].(map[string]any)
	if _, ok := task["readOnly"]; ok {
		t.Fatal("readOnly should be stripped")
	}
	gid := task["properties"].(map[string]any)["gid"].(map[string]any)
	if _, ok := gid["readOnly"]; ok {
		t.Fatal("nested readOnly should be stripped")
	}
	if _, ok := gid["writeOnly"]; ok {
		t.Fatal("writeOnly should be stripped")
	}
	if got := info["title"]; got != "Example" {
		t.Fatalf("title = %v", got)
	}
}

func TestNormalizeNullableTypes(t *testing.T) {
	doc := map[string]any{
		"type": []any{"string", "null"},
		"properties": map[string]any{
			"active_until": map[string]any{"type": []any{"string", "null"}},
			"id":           map[string]any{"type": []any{"integer", "string"}},
			"tags":         map[string]any{"type": []any{"array"}},
			"limit":        map[string]any{"type": []any{"string", "integer"}, "default": float64(10), "maximum": float64(100)},
		},
	}
	normalizeNullableTypes(doc)
	if doc["type"] != "string" || doc["nullable"] != true {
		t.Fatalf("root = %#v", doc)
	}
	prop := doc["properties"].(map[string]any)["active_until"].(map[string]any)
	if prop["type"] != "string" || prop["nullable"] != true {
		t.Fatalf("prop = %#v", prop)
	}
	props := doc["properties"].(map[string]any)
	if id := props["id"].(map[string]any); id["type"] != "string" || id["nullable"] != nil {
		t.Fatalf("multi-type id = %#v", id)
	}
	if limit := props["limit"].(map[string]any); limit["type"] != "integer" {
		t.Fatalf("bounded multi-type = %#v", limit)
	}
	if tags := props["tags"].(map[string]any); tags["type"] != "array" {
		t.Fatalf("single-element type = %#v", tags)
	}
}

func TestAssignOperationIDs(t *testing.T) {
	doc := map[string]any{
		"paths": map[string]any{
			"/v2/objects/{object}/records": map[string]any{
				"get":  map[string]any{"summary": "Get"},
				"post": map[string]any{"operationId": "createRecord"},
			},
		},
	}
	assignOperationIDs(doc)
	ops := doc["paths"].(map[string]any)["/v2/objects/{object}/records"].(map[string]any)
	if ops["get"].(map[string]any)["operationId"] != "get_v2_objects_object_records" {
		t.Fatalf("assigned id = %v", ops["get"].(map[string]any)["operationId"])
	}
	if ops["post"].(map[string]any)["operationId"] != "createRecord" {
		t.Fatal("existing operationId should be kept")
	}
}

func TestDropMatchingPaths(t *testing.T) {
	doc := map[string]any{
		"paths": map[string]any{
			"/repos/{owner}/{repo}/issues":          map[string]any{"get": map[string]any{"operationId": "issues"}},
			"/repos/{owner}/{repo}/git/blobs":       map[string]any{"get": map[string]any{"operationId": "blobs"}},
			"/repos/{owner}/{repo}/contents/{path}": map[string]any{"get": map[string]any{"operationId": "contents"}},
		},
	}
	dropMatchingPaths(doc, []string{"/git/", "/contents"})
	paths := doc["paths"].(map[string]any)
	if _, ok := paths["/repos/{owner}/{repo}/issues"]; !ok {
		t.Fatal("issues should be kept")
	}
	if _, ok := paths["/repos/{owner}/{repo}/git/blobs"]; ok {
		t.Fatal("git blobs should be dropped")
	}
	if _, ok := paths["/repos/{owner}/{repo}/contents/{path}"]; ok {
		t.Fatal("contents should be dropped")
	}
}

func TestKeepOperations(t *testing.T) {
	doc := map[string]any{
		"paths": map[string]any{
			"/emails": map[string]any{
				"get":  map[string]any{"operationId": "emails/list"},
				"post": map[string]any{"operationId": "emails/send"},
			},
			"/webhooks": map[string]any{
				"post": map[string]any{"operationId": "webhook"},
			},
		},
	}
	keepOperations(doc, []string{"emails/send", "emails/list"})
	paths := doc["paths"].(map[string]any)
	if _, ok := paths["/webhooks"]; ok {
		t.Fatal("unwanted path should be dropped")
	}
	emails := paths["/emails"].(map[string]any)
	if emails["get"].(map[string]any)["operationId"] != "emails/list" {
		t.Fatal("kept get")
	}
	if emails["post"].(map[string]any)["operationId"] != "emails/send" {
		t.Fatal("kept post")
	}
}

func TestFillEmptyJSONResponses(t *testing.T) {
	doc := map[string]any{
		"paths": map[string]any{
			"/me/": map[string]any{
				"get": map[string]any{
					"responses": map[string]any{
						"200": map[string]any{
							"content": map[string]any{
								"application/json": map[string]any{"example": map[string]any{"id": "1"}},
							},
						},
					},
				},
			},
		},
	}
	fillEmptyJSONResponses(doc)
	schema := doc["paths"].(map[string]any)["/me/"].(map[string]any)["get"].(map[string]any)["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if schema["type"] != "object" {
		t.Fatalf("schema = %#v", schema)
	}
}

func TestEnsureParameterSchemas(t *testing.T) {
	doc := map[string]any{
		"parameters": []any{
			map[string]any{"name": "id", "in": "path", "type": "string"},
			map[string]any{"name": "q", "in": "query"},
		},
		"properties": map[string]any{
			"in": map[string]any{"type": "string", "description": "JSON pointer into the body"},
		},
	}
	ensureParameterSchemas(doc)
	pathParam := doc["parameters"].([]any)[0].(map[string]any)
	schema, _ := pathParam["schema"].(map[string]any)
	if schema["type"] != "string" {
		t.Fatalf("swagger-style path param schema = %#v", pathParam["schema"])
	}
	queryParam := doc["parameters"].([]any)[1].(map[string]any)
	schema, _ = queryParam["schema"].(map[string]any)
	if schema["type"] != "string" {
		t.Fatalf("missing schema default = %#v", queryParam["schema"])
	}
	prop := doc["properties"].(map[string]any)["in"].(map[string]any)
	if _, ok := prop["schema"]; ok {
		t.Fatalf("schema property named in must not be treated as a parameter: %#v", prop)
	}
}

func TestDropSwaggerBodyParameters(t *testing.T) {
	doc := map[string]any{
		"parameters": []any{
			map[string]any{"in": "path", "name": "id"},
			map[string]any{"in": "body", "name": "body"},
		},
	}
	dropSwaggerBodyParameters(doc)
	params := doc["parameters"].([]any)
	if len(params) != 1 || params[0].(map[string]any)["in"] != "path" {
		t.Fatalf("params = %#v", params)
	}
}

func TestStripExamples(t *testing.T) {
	doc := map[string]any{"schema": map[string]any{"type": "object", "example": "not-an-object"}}
	stripCodegenIncompatibilities(doc, true)
	if _, ok := doc["schema"].(map[string]any)["example"]; ok {
		t.Fatal("examples should be stripped")
	}
}

// HighLevel's documents put an `examples` object on schemas and use
// `type: any`; neither is OpenAPI, and kin-openapi refuses both.
func TestStripsSchemaExamplesObjectsAndTypeAny(t *testing.T) {
	doc := map[string]any{
		"schema":    map[string]any{"type": "object", "examples": map[string]any{"a": 1}},
		"listed":    map[string]any{"type": "string", "examples": []any{"x"}},
		"parameter": map[string]any{"in": "query", "name": "q", "examples": map[string]any{"a": map[string]any{"value": 1}}, "schema": map[string]any{"type": "any"}},
	}
	stripCodegenIncompatibilities(doc, true)
	if _, ok := doc["schema"].(map[string]any)["examples"]; ok {
		t.Fatal("a schema's examples object should be stripped")
	}
	if _, ok := doc["listed"].(map[string]any)["examples"]; !ok {
		t.Fatal("a schema's examples array is valid and should stay")
	}
	parameter := doc["parameter"].(map[string]any)
	if _, ok := parameter["examples"]; !ok {
		t.Fatal("a parameter's examples map is valid and should stay")
	}
	if _, ok := parameter["schema"].(map[string]any)["type"]; ok {
		t.Fatal("type: any should be dropped")
	}

	kept := map[string]any{"schema": map[string]any{"type": "object", "examples": map[string]any{"a": 1}}}
	stripCodegenIncompatibilities(kept, false)
	if _, ok := kept["schema"].(map[string]any)["examples"]; !ok {
		t.Fatal("without -strip-examples the document should be left alone")
	}
}

func TestJSONAbleConvertsYAMLMaps(t *testing.T) {
	converted := jsonable(map[string]any{
		"paths": map[any]any{
			"/tasks": []any{
				map[any]any{"gid": "1"},
			},
		},
	}).(map[string]any)
	raw, err := json.Marshal(converted)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"paths":{"/tasks":[{"gid":"1"}]}}` {
		t.Fatalf("jsonable = %s", raw)
	}
}

func TestMergeOpenAPIUnionsPaths(t *testing.T) {
	dst := map[string]any{
		"paths": map[string]any{"/contacts": map[string]any{"get": "a"}},
		"components": map[string]any{
			"schemas": map[string]any{"Shared": map[string]any{"type": "object"}},
		},
	}
	src := map[string]any{
		"paths": map[string]any{"/deals": map[string]any{"get": "b"}},
		"components": map[string]any{
			"schemas": map[string]any{
				"Shared": map[string]any{"type": "string"},
				"Deal":   map[string]any{"type": "object"},
			},
		},
	}
	if err := mergeOpenAPI(dst, src, "deals.json"); err != nil {
		t.Fatal(err)
	}
	paths := dst["paths"].(map[string]any)
	if _, ok := paths["/contacts"]; !ok {
		t.Fatal("contacts path missing")
	}
	if _, ok := paths["/deals"]; !ok {
		t.Fatal("deals path missing")
	}
	schemas := dst["components"].(map[string]any)["schemas"].(map[string]any)
	if schemas["Shared"].(map[string]any)["type"] != "object" {
		t.Fatal("first schema should win on duplicate names")
	}
	if _, ok := schemas["Deal"]; !ok {
		t.Fatal("deal schema missing")
	}
}

func TestDedupeParameterGoNames(t *testing.T) {
	doc := map[string]any{
		"components": map[string]any{"parameters": map[string]any{
			"One":  map[string]any{"name": "role", "in": "query", "schema": map[string]any{"type": "string"}},
			"Many": map[string]any{"name": "role[]", "in": "query", "schema": map[string]any{"type": "array"}},
		}},
		"paths": map[string]any{"/users": map[string]any{"get": map[string]any{
			"operationId": "ListUsers",
			"parameters": []any{
				map[string]any{"$ref": "#/components/parameters/One"},
				map[string]any{"$ref": "#/components/parameters/Many"},
				map[string]any{"name": "page_size", "in": "query"},
				map[string]any{"$ref": "#/components/parameters/One"},
			},
		}}},
	}
	dedupeParameterGoNames(doc)
	params := doc["components"].(map[string]any)["parameters"].(map[string]any)
	if _, ok := params["One"].(map[string]any)["x-go-name"]; ok {
		t.Fatal("first parameter must keep its default Go name")
	}
	if got := params["Many"].(map[string]any)["x-go-name"]; got != "RoleList" {
		t.Fatalf("role[] x-go-name = %v, want RoleList", got)
	}
}

func TestDropUnionQueryParameters(t *testing.T) {
	doc := map[string]any{
		"components": map[string]any{"parameters": map[string]any{
			"Dual": map[string]any{"name": "page", "in": "query", "schema": map[string]any{"oneOf": []any{map[string]any{"type": "integer"}, map[string]any{"type": "object"}}}},
		}},
		"paths": map[string]any{"/tickets": map[string]any{"get": map[string]any{
			"operationId": "ListTickets",
			"parameters": []any{
				map[string]any{"$ref": "#/components/parameters/Dual"},
				map[string]any{"name": "sort_by", "in": "query", "schema": map[string]any{"type": "string"}},
			},
		}}},
	}
	dropUnionQueryParameters(doc)
	params := doc["paths"].(map[string]any)["/tickets"].(map[string]any)["get"].(map[string]any)["parameters"].([]any)
	if len(params) != 1 || params[0].(map[string]any)["name"] != "sort_by" {
		t.Fatalf("parameters = %v, want only sort_by", params)
	}
}

func TestDedupeComponentGoNames(t *testing.T) {
	doc := map[string]any{"components": map[string]any{"schemas": map[string]any{
		"contact_json": map[string]any{"type": "object"},
		"contactjson":  map[string]any{"type": "object"},
		"Ticket":       map[string]any{"type": "object"},
	}}}
	dedupeComponentGoNames(doc)
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	if _, ok := schemas["contact_json"].(map[string]any)["x-go-name"]; ok {
		t.Fatal("first name must keep its default")
	}
	if got := schemas["contactjson"].(map[string]any)["x-go-name"]; got != "Contactjson2" {
		t.Fatalf("x-go-name = %v", got)
	}
	if _, ok := schemas["Ticket"].(map[string]any)["x-go-name"]; ok {
		t.Fatal("unique names stay untouched")
	}
}

func TestMakeResponsesOpaque(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"status": map[string]any{"enum": []any{"Open"}}}}
	doc := map[string]any{
		"paths": map[string]any{"/tickets": map[string]any{"get": map[string]any{
			"parameters": []any{map[string]any{"name": "status", "in": "query", "schema": map[string]any{"enum": []any{"Open"}}}},
			"responses":  map[string]any{"200": map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": schema}}}},
		}}},
		"components": map[string]any{"responses": map[string]any{"Err": map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": schema}}}}},
	}
	makeResponsesOpaque(doc)
	op := doc["paths"].(map[string]any)["/tickets"].(map[string]any)["get"].(map[string]any)
	got := op["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"]
	if fmt.Sprint(got) != "map[type:object]" {
		t.Fatalf("operation response schema = %v", got)
	}
	comp := doc["components"].(map[string]any)["responses"].(map[string]any)["Err"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"]
	if fmt.Sprint(comp) != "map[type:object]" {
		t.Fatalf("component response schema = %v", comp)
	}
	if _, ok := op["parameters"].([]any)[0].(map[string]any)["schema"].(map[string]any)["enum"]; !ok {
		t.Fatal("parameter schemas must keep validating")
	}
}

func TestRepairSchemaValues(t *testing.T) {
	doc := map[string]any{"properties": map[string]any{
		"sortBy":    map[string]any{"type": "string", "pattern": `[0-9\P{InBasicLatin}]+`},
		"ticket":    map[string]any{"type": "string", "pattern": `^[0-9]+$`},
		"isPrivate": map[string]any{"type": "boolean", "default": "false"},
		"limit":     map[string]any{"type": "integer", "default": "10"},
		"include":   map[string]any{"name": "include", "in": "query", "style": "simple"},
		"threads":   map[string]any{"type": "string", "default": 100},
	}}
	repairSchemaValues(doc)
	props := doc["properties"].(map[string]any)
	if _, ok := props["sortBy"].(map[string]any)["pattern"]; ok {
		t.Fatal("uncompilable pattern kept")
	}
	if props["ticket"].(map[string]any)["pattern"] != `^[0-9]+$` {
		t.Fatal("valid pattern dropped")
	}
	if props["threads"].(map[string]any)["default"] != "100" {
		t.Fatalf("numeric default on string = %v", props["threads"])
	}
	if props["include"].(map[string]any)["style"] != "form" {
		t.Fatal("query style simple not repaired")
	}
	if props["isPrivate"].(map[string]any)["default"] != false || props["limit"].(map[string]any)["default"] != float64(10) {
		t.Fatalf("defaults = %v", props)
	}
}

func TestExtendEnumAddsDocumentedValuesOnce(t *testing.T) {
	doc := map[string]any{
		"components": map[string]any{"parameters": map[string]any{
			"Sort": map[string]any{"name": "sortBy", "in": "query", "schema": map[string]any{"enum": []any{"createdTime"}}},
		}},
		"paths": map[string]any{
			"/tickets":  map[string]any{"get": map[string]any{"operationId": "getTickets", "parameters": []any{map[string]any{"$ref": "#/components/parameters/Sort"}}}},
			"/contacts": map[string]any{"get": map[string]any{"operationId": "getContacts", "parameters": []any{map[string]any{"$ref": "#/components/parameters/Sort"}}}},
		},
	}
	if err := extendEnum(doc, "getTickets.sortBy=-createdTime"); err != nil {
		t.Fatal(err)
	}
	tickets := doc["paths"].(map[string]any)["/tickets"].(map[string]any)["get"].(map[string]any)["parameters"].([]any)[0].(map[string]any)
	if got := tickets["schema"].(map[string]any)["enum"]; len(got.([]any)) != 2 {
		t.Fatalf("tickets enum = %v", got)
	}
	shared := doc["components"].(map[string]any)["parameters"].(map[string]any)["Sort"].(map[string]any)
	if got := shared["schema"].(map[string]any)["enum"]; len(got.([]any)) != 1 {
		t.Fatalf("the shared component changed: %v", got)
	}
	if err := extendEnum(doc, "getTickets.sortBy=createdTime"); err == nil {
		t.Fatal("a value the vendor lists must be refused")
	}
	if err := extendEnum(doc, "missing.sortBy=x"); err == nil {
		t.Fatal("an unknown operation must be refused")
	}
}
