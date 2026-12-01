// Command bundle joins vendor OpenAPI modules (JSON or YAML) that reference each other by
// file (`./Common.json#/components/schemas/X`, as zoho/zohodesk-oas does)
// into one self-contained document. Paths come from the entry modules;
// every component reachable through a cross-file reference is copied into
// the bundle's components and the reference is rewritten to a local one.
//
//	go run ./internal/openapi/bundle -dir specs/ -out openapi.json Ticket.json Thread.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

func main() {
	dir := flag.String("dir", ".", "directory holding the modules")
	out := flag.String("out", "", "bundled JSON path")
	flag.Parse()
	if *out == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: bundle -dir <modules> -out <bundle.json> Entry.json [More.json ...]")
		os.Exit(2)
	}
	b := newBundler(func(name string) (map[string]any, error) { return readJSON(filepath.Join(*dir, name)) })
	doc, err := b.bundle(flag.Args())
	if err != nil {
		fmt.Fprintf(os.Stderr, "bundle: %v\n", err)
		os.Exit(1)
	}
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "bundle: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, append(encoded, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "bundle: %v\n", err)
		os.Exit(1)
	}
}

// readJSON reads a JSON or YAML module as JSON values.
func readJSON(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var decoded any
	if err := yaml.Unmarshal(raw, &decoded); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	doc, ok := jsonable(decoded).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: document must be an object", path)
	}
	return doc, nil
}

// jsonable turns YAML-decoded values into what encoding/json would produce.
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
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case uint64:
		return float64(typed)
	}
	return value
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type bundler struct {
	load    func(string) (map[string]any, error)
	modules map[string]map[string]any
	out     map[string]any
	// names maps "File.json#/components/kind/Name" to the bundled name.
	names map[string]string
}

func newBundler(load func(string) (map[string]any, error)) *bundler {
	return &bundler{load: load, modules: map[string]map[string]any{}, names: map[string]string{}}
}

func (b *bundler) module(name string) (map[string]any, error) {
	if doc, ok := b.modules[name]; ok {
		return doc, nil
	}
	doc, err := b.load(name)
	if err != nil {
		return nil, err
	}
	b.modules[name] = doc
	return doc, nil
}

func (b *bundler) bundle(entries []string) (map[string]any, error) {
	b.out = map[string]any{"paths": map[string]any{}, "components": map[string]any{}}
	paths := b.out["paths"].(map[string]any)
	for i, entry := range entries {
		doc, err := b.module(entry)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			for _, key := range []string{"openapi", "info", "servers", "security", "tags"} {
				if value, ok := doc[key]; ok {
					b.out[key] = value
				}
			}
		}
		// The entry's own components are bundled under their own names.
		if components, ok := doc["components"].(map[string]any); ok {
			for _, kind := range sortedKeys(components) {
				items, _ := components[kind].(map[string]any)
				for _, name := range sortedKeys(items) {
					if _, err := b.component(entry, kind, name); err != nil {
						return nil, err
					}
				}
			}
		}
		docPaths, _ := doc["paths"].(map[string]any)
		keys := make([]string, 0, len(docPaths))
		for key := range docPaths {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, path := range keys {
			if _, exists := paths[path]; exists {
				return nil, fmt.Errorf("path %s is defined by more than one entry module", path)
			}
			rewritten, err := b.rewrite(entry, docPaths[path])
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", entry, path, err)
			}
			paths[path] = rewritten
		}
	}
	return b.out, nil
}

// component copies File.json#/components/kind/name into the bundle once and
// returns its bundled name. A name already taken by a different module's
// component is prefixed with the module name.
func (b *bundler) component(file, kind, name string) (string, error) {
	key := file + "#/components/" + kind + "/" + name
	if bundled, ok := b.names[key]; ok {
		return bundled, nil
	}
	doc, err := b.module(file)
	if err != nil {
		return "", err
	}
	components, _ := doc["components"].(map[string]any)
	group, _ := components[kind].(map[string]any)
	value, ok := group[name]
	if !ok {
		return "", fmt.Errorf("%s does not define components.%s.%s", file, kind, name)
	}
	// A component that only aliases another module's component of the same
	// name (`cookie-auth: {$ref: ./Common.json#/.../cookie-auth}`) is that
	// component.
	if alias, ok := value.(map[string]any); ok && len(alias) == 1 {
		if ref, ok := alias["$ref"].(string); ok {
			target, pointer, _ := strings.Cut(ref, "#")
			target = filepath.Base(strings.TrimPrefix(target, "./"))
			parts := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
			if target != "" && target != file && len(parts) == 3 && parts[1] == kind && unescapePointer(parts[2]) == name {
				bundled, err := b.component(target, kind, name)
				if err != nil {
					return "", err
				}
				b.names[key] = bundled
				return bundled, nil
			}
		}
	}
	outComponents := b.out["components"].(map[string]any)
	outGroup, _ := outComponents[kind].(map[string]any)
	if outGroup == nil {
		outGroup = map[string]any{}
		outComponents[kind] = outGroup
	}
	bundled := name
	if existing, taken := outGroup[bundled]; taken && kind == "securitySchemes" {
		// Operations name security schemes rather than $ref them, so one
		// scheme per name must remain; modules differ only in OAuth scopes.
		mergeScopes(existing, value)
		b.names[key] = bundled
		return bundled, nil
	}
	if existing, taken := outGroup[bundled]; taken {
		// Modules repeat leaf components (security schemes, enums); an
		// identical one without references is shared, not duplicated.
		if !hasRef(value) && reflect.DeepEqual(existing, value) {
			b.names[key] = bundled
			return bundled, nil
		}
		bundled = moduleName(file) + "_" + name
	}
	b.names[key] = bundled
	outGroup[bundled] = nil // reserve before recursing (cycles)
	rewritten, err := b.rewrite(file, value)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	outGroup[bundled] = rewritten
	return bundled, nil
}

// rewrite deep-copies value, turning every $ref into a local reference.
func (b *bundler) rewrite(file string, value any) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		// Sorted, so which of two colliding names keeps the bare name does
		// not depend on map order.
		for _, key := range sortedKeys(typed) {
			child := typed[key]
			if ref, ok := child.(string); ok && key == "$ref" {
				local, err := b.localRef(file, ref)
				if err != nil {
					return nil, err
				}
				out[key] = local
				continue
			}
			rewritten, err := b.rewrite(file, child)
			if err != nil {
				return nil, err
			}
			out[key] = rewritten
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			rewritten, err := b.rewrite(file, child)
			if err != nil {
				return nil, err
			}
			out[i] = rewritten
		}
		return out, nil
	}
	return value, nil
}

func (b *bundler) localRef(file, ref string) (string, error) {
	target, pointer, found := strings.Cut(ref, "#")
	if !found {
		return "", fmt.Errorf("unsupported $ref %q", ref)
	}
	if target == "" {
		target = file
	}
	target = filepath.Base(strings.TrimPrefix(target, "./"))
	parts := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	if len(parts) != 3 || parts[0] != "components" {
		return "", fmt.Errorf("unsupported $ref %q (only #/components/<kind>/<name>)", ref)
	}
	name, err := b.component(target, parts[1], unescapePointer(parts[2]))
	if err != nil {
		return "", err
	}
	return "#/components/" + parts[1] + "/" + escapePointer(name), nil
}

func unescapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
}

func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

func hasRef(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		if _, ok := typed["$ref"]; ok {
			return true
		}
		for _, child := range typed {
			if hasRef(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if hasRef(child) {
				return true
			}
		}
	}
	return false
}

func mergeScopes(dst, src any) {
	d, _ := dst.(map[string]any)
	s, _ := src.(map[string]any)
	dFlows, _ := d["flows"].(map[string]any)
	sFlows, _ := s["flows"].(map[string]any)
	for name, rawFlow := range sFlows {
		sFlow, _ := rawFlow.(map[string]any)
		dFlow, _ := dFlows[name].(map[string]any)
		if dFlow == nil {
			if dFlows != nil {
				dFlows[name] = rawFlow
			}
			continue
		}
		dScopes, _ := dFlow["scopes"].(map[string]any)
		sScopes, _ := sFlow["scopes"].(map[string]any)
		if dScopes == nil {
			dScopes = map[string]any{}
			dFlow["scopes"] = dScopes
		}
		for scope, description := range sScopes {
			if _, ok := dScopes[scope]; !ok {
				dScopes[scope] = description
			}
		}
	}
}

func moduleName(file string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(file, ".json"), ".yaml"), ".yml")
}
