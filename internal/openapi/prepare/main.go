package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func main() {
	var ins stringList
	out := flag.String("out", "", "prepared JSON path for oapi-codegen")
	stripExamples := flag.Bool("strip-examples", false, "drop example keys that vendor documents often leave invalid")
	assignIDs := flag.Bool("assign-operation-ids", false, "fill missing operationId values from method+path")
	opaqueResponses := flag.Bool("opaque-responses", false, "replace response body schemas with free-form ones, for resources whose handlers write the vendor's JSON directly")
	dropUnionQuery := flag.Bool("drop-union-query-params", false, "drop query parameters whose schema is oneOf/anyOf (oapi-codegen cannot bind them); the resource reads them from the raw query")
	openapiVersion := flag.String("openapi-version", "", "rewrite the openapi version (use 3.0.3 for OAS 3.1 vendor docs)")
	var keepIDs stringList
	var dropPaths stringList
	flag.Var(&keepIDs, "keep-operation-ids", "drop operations whose operationId is not in this list; repeat as needed")
	flag.Var(&dropPaths, "drop-path", "drop path templates that contain this substring; repeat as needed")
	flag.Var(&ins, "in", "source OpenAPI file (YAML or JSON); repeat to merge")
	var extendEnums stringList
	flag.Var(&extendEnums, "extend-enum", "operationId.param=v1,v2: values a vendor documents for a parameter but leaves out of its enum (cite the vendor page in UPSTREAM.md); repeat as needed")
	flag.Parse()
	if len(ins) == 0 || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: prepare -in openapi.yaml [-in more.json] -out generated/openapi.prepared.json")
		os.Exit(2)
	}
	merged, err := loadAndMerge(ins)
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi prepare: %v\n", err)
		os.Exit(1)
	}
	typed, ok := jsonable(merged).(map[string]any)
	if !ok {
		fmt.Fprintln(os.Stderr, "openapi prepare: document must be an object")
		os.Exit(1)
	}
	merged = typed
	if *openapiVersion != "" {
		merged["openapi"] = *openapiVersion
		normalizeNullableTypes(merged)
	}
	if *assignIDs {
		assignOperationIDs(merged)
	}
	if len(keepIDs) > 0 {
		keepOperations(merged, keepIDs)
		delete(merged, "webhooks")
	}
	if len(dropPaths) > 0 {
		dropMatchingPaths(merged, dropPaths)
	}
	for _, spec := range extendEnums {
		if err := extendEnum(merged, spec); err != nil {
			fmt.Fprintf(os.Stderr, "openapi prepare: -extend-enum %s: %v\n", spec, err)
			os.Exit(1)
		}
	}
	_, isSwagger := merged["swagger"]
	// Full OAS 3 catalogs (HubSpot, Asana, Intercom) already have parameter
	// schemas. Walking every map looking for {"in": ...} mutates unrelated
	// schema properties and churns generated bindings. Only the subsetted
	// vendor docs and Swagger 2 catalogs need this repair.
	if len(keepIDs) > 0 || isSwagger {
		ensureParameterSchemas(merged)
	}
	if len(keepIDs) > 0 {
		fillEmptyJSONResponses(merged)
	}
	if isSwagger {
		dropSwaggerBodyParameters(merged)
	}
	if *dropUnionQuery {
		dropUnionQueryParameters(merged)
	}
	if *opaqueResponses {
		makeResponsesOpaque(merged)
	}
	stripCodegenIncompatibilities(merged, *stripExamples)
	repairSchemaValues(merged)
	// After stripping: vendor x- keys are removed, ours must survive.
	dedupeParameterGoNames(merged)
	dedupeComponentGoNames(merged)
	encoded, err := json.Marshal(merged)
	if err != nil {
		fmt.Fprintf(os.Stderr, "openapi prepare: marshal: %v\n", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o700); err != nil {
		fmt.Fprintf(os.Stderr, "openapi prepare: mkdir: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, encoded, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "openapi prepare: write %s: %v\n", *out, err)
		os.Exit(1)
	}
}

func loadAndMerge(paths []string) (map[string]any, error) {
	var merged map[string]any
	for i, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		var doc any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		typed, ok := doc.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: document must be an object", path)
		}
		if i == 0 {
			merged = typed
			continue
		}
		if err := mergeOpenAPI(merged, typed, path); err != nil {
			return nil, err
		}
	}
	return merged, nil
}

func mergeOpenAPI(dst, src map[string]any, source string) error {
	if err := mergeNamedMap(dst, src, "paths", source); err != nil {
		return err
	}
	dstComponents, _ := dst["components"].(map[string]any)
	srcComponents, _ := src["components"].(map[string]any)
	if srcComponents == nil {
		return nil
	}
	if dstComponents == nil {
		dst["components"] = srcComponents
		return nil
	}
	for _, section := range []string{"schemas", "responses", "parameters", "requestBodies", "headers", "securitySchemes", "examples", "links", "callbacks"} {
		if err := mergeNamedMap(dstComponents, srcComponents, section, source); err != nil {
			return err
		}
	}
	return nil
}

func mergeNamedMap(dst, src map[string]any, key, source string) error {
	srcMap, _ := src[key].(map[string]any)
	if len(srcMap) == 0 {
		return nil
	}
	dstMap, _ := dst[key].(map[string]any)
	if dstMap == nil {
		dst[key] = srcMap
		return nil
	}
	for name, value := range srcMap {
		if _, exists := dstMap[name]; exists {
			continue
		}
		dstMap[name] = value
	}
	_ = source
	return nil
}

func jsonable(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			out[key] = jsonable(child)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			out[fmt.Sprint(key)] = jsonable(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			out[i] = jsonable(child)
		}
		return out
	default:
		return value
	}
}

func assignOperationIDs(doc map[string]any) {
	paths, _ := doc["paths"].(map[string]any)
	for path, item := range paths {
		ops, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for method, op := range ops {
			switch strings.ToLower(method) {
			case "get", "post", "put", "patch", "delete", "head", "options":
			default:
				continue
			}
			opMap, ok := op.(map[string]any)
			if !ok {
				continue
			}
			if id, _ := opMap["operationId"].(string); strings.TrimSpace(id) != "" {
				continue
			}
			opMap["operationId"] = operationIDFrom(method, path)
		}
	}
}

func dropMatchingPaths(doc map[string]any, needles []string) {
	paths, _ := doc["paths"].(map[string]any)
	for path := range paths {
		for _, needle := range needles {
			if strings.Contains(path, needle) {
				delete(paths, path)
				break
			}
		}
	}
}

func keepOperations(doc map[string]any, ids []string) {
	wanted := map[string]struct{}{}
	for _, id := range ids {
		wanted[id] = struct{}{}
	}
	paths, _ := doc["paths"].(map[string]any)
	for path, item := range paths {
		ops, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for method, op := range ops {
			if !isHTTPMethod(method) {
				continue
			}
			opMap, ok := op.(map[string]any)
			if !ok {
				delete(ops, method)
				continue
			}
			id, _ := opMap["operationId"].(string)
			if _, keep := wanted[id]; !keep {
				delete(ops, method)
			}
		}
		if !pathHasOperation(ops) {
			delete(paths, path)
		}
	}
}

func isHTTPMethod(method string) bool {
	switch strings.ToLower(method) {
	case "get", "post", "put", "patch", "delete", "head", "options":
		return true
	default:
		return false
	}
}

func pathHasOperation(ops map[string]any) bool {
	for method := range ops {
		if isHTTPMethod(method) {
			return true
		}
	}
	return false
}

func fillEmptyJSONResponses(doc map[string]any) {
	paths, _ := doc["paths"].(map[string]any)
	for _, item := range paths {
		ops, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for method, op := range ops {
			if !isHTTPMethod(method) {
				continue
			}
			opMap, ok := op.(map[string]any)
			if !ok {
				continue
			}
			responses, _ := opMap["responses"].(map[string]any)
			for _, resp := range responses {
				respMap, ok := resp.(map[string]any)
				if !ok {
					continue
				}
				content, _ := respMap["content"].(map[string]any)
				jsonContent, _ := content["application/json"].(map[string]any)
				if jsonContent == nil {
					continue
				}
				schema, _ := jsonContent["schema"].(map[string]any)
				if len(schema) == 0 {
					jsonContent["schema"] = map[string]any{"type": "object", "additionalProperties": true}
				}
			}
		}
	}
}

func dropSwaggerBodyParameters(value any) {
	switch typed := value.(type) {
	case map[string]any:
		if params, ok := typed["parameters"].([]any); ok {
			filtered := make([]any, 0, len(params))
			for _, param := range params {
				item, ok := param.(map[string]any)
				if !ok {
					filtered = append(filtered, param)
					continue
				}
				in, _ := item["in"].(string)
				if strings.ToLower(in) == "body" {
					continue
				}
				filtered = append(filtered, param)
			}
			typed["parameters"] = filtered
		}
		for _, child := range typed {
			dropSwaggerBodyParameters(child)
		}
	case []any:
		for _, child := range typed {
			dropSwaggerBodyParameters(child)
		}
	}
}

func operationIDFrom(method, path string) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(method))
	for _, r := range path {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() == 0 || b.String()[b.Len()-1] == '_' {
				continue
			}
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func ensureParameterSchemas(value any) {
	switch typed := value.(type) {
	case map[string]any:
		if name, ok := typed["name"].(string); ok && name != "" {
			if in, ok := typed["in"].(string); ok && isParameterIn(in) {
				if _, hasSchema := typed["schema"]; !hasSchema {
					if _, hasContent := typed["content"]; !hasContent {
						if _, hasType := typed["type"]; hasType {
							schema := map[string]any{}
							for _, key := range []string{"type", "format", "items", "enum", "default"} {
								if child, ok := typed[key]; ok {
									schema[key] = child
								}
							}
							if len(schema) > 0 {
								typed["schema"] = schema
							}
						} else {
							typed["schema"] = map[string]any{"type": "string"}
						}
					}
				}
			}
		}
		for _, child := range typed {
			ensureParameterSchemas(child)
		}
	case []any:
		for _, child := range typed {
			ensureParameterSchemas(child)
		}
	}
}

func isParameterIn(in string) bool {
	switch strings.ToLower(in) {
	case "query", "header", "path", "cookie", "body":
		return true
	default:
		return false
	}
}

// normalizeNullableTypes rewrites OAS 3.1 type arrays for OAS 3.0 codegen:
// ["x", "null"] becomes x + nullable, ["x"] becomes x, and a multi-type
// array (Zoho Desk's ["string", "integer"]) becomes the numeric type when
// the schema has numeric bounds or a numeric default, else string when
// allowed, else the first type.
func normalizeNullableTypes(value any) {
	switch typed := value.(type) {
	case map[string]any:
		if types, ok := typed["type"].([]any); ok {
			var names []string
			null := false
			for _, item := range types {
				name, _ := item.(string)
				if name == "null" {
					null = true
					continue
				}
				if name != "" {
					names = append(names, name)
				}
			}
			switch {
			case len(names) == 1:
				typed["type"] = names[0]
			case len(names) > 1:
				typed["type"] = pickType(names, typed)
			}
			if null && len(names) > 0 {
				typed["nullable"] = true
			}
		}
		for _, child := range typed {
			normalizeNullableTypes(child)
		}
	case []any:
		for _, child := range typed {
			normalizeNullableTypes(child)
		}
	}
}

func stripCodegenIncompatibilities(value any, stripExamples bool) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if key == "readOnly" || key == "writeOnly" || (len(key) > 1 && key[0] == 'x' && key[1] == '-') {
				delete(typed, key)
				continue
			}
			if key == "example" && (stripExamples || child == nil) {
				delete(typed, key)
				continue
			}
			// `type: any` is not a JSON Schema type; vendors (HighLevel) mean
			// an unconstrained value, which is a schema without a type.
			if key == "type" && child == "any" {
				delete(typed, key)
				continue
			}
			// A schema's `examples` must be an array; vendors (HighLevel)
			// leave an object there, which kin-openapi refuses to load.
			if key == "examples" && stripExamples && isSchemaNode(typed) {
				if _, isArray := child.([]any); !isArray {
					delete(typed, key)
					continue
				}
			}
			stripCodegenIncompatibilities(child, stripExamples)
		}
	case []any:
		for _, child := range typed {
			stripCodegenIncompatibilities(child, stripExamples)
		}
	}
}

// isSchemaNode reports whether an object looks like a JSON Schema rather than
// a media type or parameter, which may carry an `examples` map.
func isSchemaNode(node map[string]any) bool {
	if _, ok := node["in"]; ok {
		return false
	}
	if _, ok := node["schema"]; ok {
		return false
	}
	for _, key := range []string{"type", "properties", "items", "allOf", "oneOf", "anyOf", "enum"} {
		if _, ok := node[key]; ok {
			return true
		}
	}
	return false
}

// operationParameters yields every parameter object an operation sees (path
// item plus operation level), with $refs resolved to the shared component
// object so an annotation applies wherever the component is used.
func forEachOperation(doc map[string]any, visit func(pathItem, op map[string]any)) {
	paths, _ := doc["paths"].(map[string]any)
	for _, rawItem := range paths {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		for method, rawOp := range item {
			if !isHTTPMethod(method) {
				continue
			}
			if op, ok := rawOp.(map[string]any); ok {
				visit(item, op)
			}
		}
	}
}

func resolveParameter(doc map[string]any, raw any) map[string]any {
	param, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	ref, _ := param["$ref"].(string)
	if ref == "" {
		return param
	}
	const prefix = "#/components/parameters/"
	if !strings.HasPrefix(ref, prefix) {
		return nil
	}
	components, _ := doc["components"].(map[string]any)
	params, _ := components["parameters"].(map[string]any)
	resolved, _ := params[strings.TrimPrefix(ref, prefix)].(map[string]any)
	return resolved
}

// dropUnionQueryParameters removes query parameters whose schema is a
// oneOf/anyOf (Zendesk's dual offset/cursor `page`). oapi-codegen emits
// references to undefined variant types for them.
func dropUnionQueryParameters(doc map[string]any) {
	isUnion := func(param map[string]any) bool {
		if param == nil || param["in"] != "query" {
			return false
		}
		schema, _ := param["schema"].(map[string]any)
		_, oneOf := schema["oneOf"]
		_, anyOf := schema["anyOf"]
		return oneOf || anyOf
	}
	filter := func(owner map[string]any) {
		list, ok := owner["parameters"].([]any)
		if !ok {
			return
		}
		kept := list[:0]
		for _, raw := range list {
			if !isUnion(resolveParameter(doc, raw)) {
				kept = append(kept, raw)
			}
		}
		owner["parameters"] = kept
	}
	forEachOperation(doc, func(item, op map[string]any) {
		filter(item)
		filter(op)
	})
}

// dedupeParameterGoNames gives x-go-name to parameters whose names collapse
// to the same Go identifier within one operation (`role` and `role[]` both
// become Role), which otherwise fails to compile.
func dedupeParameterGoNames(doc map[string]any) {
	forEachOperation(doc, func(item, op map[string]any) {
		seen := map[string]bool{}
		// The same parameter at path and operation level is an override,
		// not a collision.
		names := map[string]string{}
		var all []any
		if list, ok := item["parameters"].([]any); ok {
			all = append(all, list...)
		}
		if list, ok := op["parameters"].([]any); ok {
			all = append(all, list...)
		}
		for _, raw := range all {
			param := resolveParameter(doc, raw)
			if param == nil {
				continue
			}
			name, _ := param["name"].(string)
			key := goParameterName(name)
			if existing, ok := param["x-go-name"].(string); ok {
				key = existing
			}
			if !seen[key] {
				seen[key] = true
				names[key] = name
				continue
			}
			if names[key] == name {
				continue
			}
			suffix := "Alt"
			if strings.HasSuffix(name, "[]") {
				suffix = "List"
			}
			candidate := key + suffix
			for n := 2; seen[candidate]; n++ {
				candidate = fmt.Sprintf("%s%s%d", key, suffix, n)
			}
			param["x-go-name"] = candidate
			seen[candidate] = true
		}
	})
}

func goParameterName(name string) string {
	var out strings.Builder
	upper := true
	for _, r := range name {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlnum {
			upper = true
			continue
		}
		if upper && r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		out.WriteRune(r)
		upper = false
	}
	return out.String()
}

// dedupeComponentGoNames gives x-go-name to component schemas whose names
// differ only in case or punctuation (Zoho Desk's contact_json and
// contactjson), which oapi-codegen refuses as duplicate type names.
func dedupeComponentGoNames(doc map[string]any) {
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	names := make([]string, 0, len(schemas))
	for name := range schemas {
		names = append(names, name)
	}
	sort.Strings(names)
	seen := map[string]int{}
	for _, name := range names {
		key := strings.ToLower(goParameterName(name))
		seen[key]++
		if seen[key] == 1 {
			continue
		}
		if schema, ok := schemas[name].(map[string]any); ok {
			schema["x-go-name"] = fmt.Sprintf("%s%d", goParameterName(name), seen[key])
		}
	}
}

// makeResponsesOpaque replaces every response body schema with a free-form
// object so oapi-codegen emits no response models (an empty schema would
// become interface{}, which cannot carry the Visit methods). Request parameters and bodies keep
// their schemas and are still validated.
func makeResponsesOpaque(doc map[string]any) {
	opaque := func(response any) {
		r, _ := response.(map[string]any)
		content, _ := r["content"].(map[string]any)
		for _, media := range content {
			if m, ok := media.(map[string]any); ok {
				m["schema"] = map[string]any{"type": "object"}
				delete(m, "examples")
				delete(m, "example")
			}
		}
	}
	forEachOperation(doc, func(_, op map[string]any) {
		responses, _ := op["responses"].(map[string]any)
		for _, response := range responses {
			opaque(response)
		}
	})
	components, _ := doc["components"].(map[string]any)
	responses, _ := components["responses"].(map[string]any)
	for _, response := range responses {
		opaque(response)
	}
}

func pickType(names []string, schema map[string]any) string {
	numeric := ""
	hasString := false
	for _, name := range names {
		switch name {
		case "integer", "number":
			if numeric == "" {
				numeric = name
			}
		case "string":
			hasString = true
		}
	}
	if numeric != "" {
		_, min := schema["minimum"]
		_, max := schema["maximum"]
		_, numericDefault := asNumber(schema["default"])
		if !hasString || min || max || numericDefault {
			return numeric
		}
	}
	if hasString {
		return "string"
	}
	return names[0]
}

// repairSchemaValues fixes vendor schema values that Go validators reject on
// every request: a pattern Go's regexp cannot compile (Java classes such as
// \P{InBasicLatin}) is dropped, a query parameter declared with the
// path-only style simple becomes form, and a default whose type disagrees with
// the schema (string on boolean or number, number on string) is converted.
func repairSchemaValues(value any) {
	switch typed := value.(type) {
	case map[string]any:
		// style: simple is only valid for path and header parameters.
		if typed["in"] == "query" && typed["style"] == "simple" {
			typed["style"] = "form"
		}
		if pattern, ok := typed["pattern"].(string); ok {
			if _, err := regexp.Compile(pattern); err != nil {
				delete(typed, "pattern")
			}
		}
		if def, ok := asNumber(typed["default"]); ok && typed["type"] == "string" {
			typed["default"] = strconv.FormatFloat(def, 'f', -1, 64)
		}
		if def, ok := typed["default"].(string); ok {
			switch typed["type"] {
			case "boolean":
				if b, err := strconv.ParseBool(def); err == nil {
					typed["default"] = b
				} else {
					delete(typed, "default")
				}
			case "integer", "number":
				if n, err := strconv.ParseFloat(def, 64); err == nil {
					typed["default"] = n
				} else {
					delete(typed, "default")
				}
			}
		}
		for _, child := range typed {
			repairSchemaValues(child)
		}
	case []any:
		for _, child := range typed {
			repairSchemaValues(child)
		}
	}
}

// asNumber reads a decoded JSON or YAML number.
func asNumber(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	}
	return 0, false
}

// extendEnum adds values to one parameter's enum ("op.param=v1,v2"). The
// parameter may be inline or a $ref; a component parameter is copied onto
// the operation first so other operations keep the vendor's enum. A value the
// vendor already lists is an error, so a fixed vendor document is noticed.
func extendEnum(doc map[string]any, spec string) error {
	target, values, ok := strings.Cut(spec, "=")
	opID, param, ok2 := strings.Cut(target, ".")
	if !ok || !ok2 || values == "" {
		return fmt.Errorf("want operationId.param=v1,v2")
	}
	paths, _ := doc["paths"].(map[string]any)
	for _, rawItem := range paths {
		item, _ := rawItem.(map[string]any)
		for _, rawOp := range item {
			op, _ := rawOp.(map[string]any)
			if op == nil || op["operationId"] != opID {
				continue
			}
			params, _ := op["parameters"].([]any)
			for i, rawParam := range params {
				resolved := resolveParameter(doc, rawParam)
				if resolved == nil {
					continue
				}
				// Copy, so a component other operations share keeps the vendor's enum.
				p := deepCopy(resolved).(map[string]any)
				if p["name"] != param {
					continue
				}
				schema, _ := p["schema"].(map[string]any)
				enum, hasEnum := schema["enum"].([]any)
				if !hasEnum {
					return fmt.Errorf("%s.%s has no enum", opID, param)
				}
				for _, v := range strings.Split(values, ",") {
					for _, have := range enum {
						if have == v {
							return fmt.Errorf("%s.%s already lists %q; drop the extension", opID, param, v)
						}
					}
					enum = append(enum, v)
				}
				schema["enum"] = enum
				params[i] = p
				return nil
			}
			return fmt.Errorf("%s has no parameter %s", opID, param)
		}
	}
	return fmt.Errorf("no operation %s", opID)
}

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = deepCopy(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = deepCopy(x)
		}
		return out
	}
	return v
}
