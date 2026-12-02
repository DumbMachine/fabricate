// Package timeline moves an environment's world forward. A timeline is a file
// of dated events; each event is an ordinary provider API call made against
// one of the environment's running services as one of its identities. No
// backdoors: whatever a test needs to happen must be something the provider's
// own API can do.
package timeline

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	APIVersion = "fabricate.dev/v1alpha1"
	Kind       = "Timeline"
)

// Timeline is the parsed timeline file.
type Timeline struct {
	APIVersion string  `yaml:"apiVersion" json:"apiVersion"`
	Kind       string  `yaml:"kind" json:"kind"`
	Events     []Event `yaml:"events" json:"events"`
}

// Event is one dated provider API call.
type Event struct {
	ID      string  `yaml:"id" json:"id"`
	Day     int     `yaml:"day" json:"day"`
	At      string  `yaml:"at" json:"at"`
	Service string  `yaml:"service" json:"service"`
	As      string  `yaml:"as,omitempty" json:"as,omitempty"`
	Request Request `yaml:"request" json:"request"`
	Note    string  `yaml:"note" json:"note"`
}

// Request is the provider call. Path is the provider's own path, exactly as the
// service serves it (for example /gmail/v1/users/me/messages).
type Request struct {
	Method string         `yaml:"method" json:"method"`
	Path   string         `yaml:"path" json:"path"`
	Query  map[string]any `yaml:"query,omitempty" json:"query,omitempty"`
	Body   any            `yaml:"body,omitempty" json:"body,omitempty"`
}

// UnmarshalYAML decodes a request and expands the !base64url tag, which lets a
// body carry a readable RFC 2822 message where the provider wants encoded bytes.
func (r *Request) UnmarshalYAML(node *yaml.Node) error {
	var raw struct {
		Method string         `yaml:"method"`
		Path   string         `yaml:"path"`
		Query  map[string]any `yaml:"query"`
		Body   yaml.Node      `yaml:"body"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	r.Method, r.Path, r.Query = raw.Method, raw.Path, raw.Query
	if raw.Body.Kind != 0 {
		body, err := nodeValue(&raw.Body)
		if err != nil {
			return err
		}
		r.Body = body
	}
	return nil
}

func nodeValue(node *yaml.Node) (any, error) {
	switch node.Kind {
	case yaml.MappingNode:
		out := make(map[string]any, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			value, err := nodeValue(node.Content[i+1])
			if err != nil {
				return nil, err
			}
			out[node.Content[i].Value] = value
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			value, err := nodeValue(child)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	case yaml.ScalarNode:
		if node.Tag == "!base64url" {
			text := strings.ReplaceAll(node.Value, "\n", "\r\n")
			return base64.RawURLEncoding.EncodeToString([]byte(text)), nil
		}
		var value any
		if err := node.Decode(&value); err != nil {
			return nil, err
		}
		return value, nil
	case yaml.AliasNode:
		return nodeValue(node.Alias)
	}
	return nil, nil
}

// ServiceInfo is what validation needs to know about each environment service.
type ServiceInfo struct {
	// IdentityPrefixes are the credential prefixes the resource accepts from a
	// client (see httpresource.Descriptor.IdentityTokenPrefixes). Empty means
	// the service has only its owner identity.
	IdentityPrefixes []string
}

var (
	idPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	atPattern    = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	asPattern    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

// Parse decodes and structurally validates a timeline.
func Parse(raw []byte) (*Timeline, error) {
	var tl Timeline
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	if err := decoder.Decode(&tl); err != nil {
		return nil, fmt.Errorf("timeline: decode: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("timeline: multiple YAML documents are not allowed")
		}
		return nil, fmt.Errorf("timeline: trailing data: %w", err)
	}
	if err := tl.validateShape(); err != nil {
		return nil, err
	}
	return &tl, nil
}

// Load reads a timeline file.
func Load(path string) (*Timeline, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("timeline: read %s: %w", path, err)
	}
	return Parse(raw)
}

func (t *Timeline) validateShape() error {
	if t.APIVersion != APIVersion {
		return fmt.Errorf("timeline: apiVersion must be %q", APIVersion)
	}
	if t.Kind != Kind {
		return fmt.Errorf("timeline: kind must be %q", Kind)
	}
	if len(t.Events) == 0 {
		return fmt.Errorf("timeline: at least one event is required")
	}
	seen := map[string]bool{}
	for i, e := range t.Events {
		where := fmt.Sprintf("timeline: event %d", i+1)
		if e.ID != "" {
			where = fmt.Sprintf("timeline: event %q", e.ID)
		}
		if !idPattern.MatchString(e.ID) {
			return fmt.Errorf("%s: id must match %s", where, idPattern)
		}
		if seen[e.ID] {
			return fmt.Errorf("%s: duplicate id", where)
		}
		seen[e.ID] = true
		if e.Day < 1 {
			return fmt.Errorf("%s: day must be an integer >= 1 (day 0 is the seeded state), got %d", where, e.Day)
		}
		if !atPattern.MatchString(e.At) {
			return fmt.Errorf("%s: at must be a 24-hour HH:MM time, got %q", where, e.At)
		}
		if strings.TrimSpace(e.Service) == "" {
			return fmt.Errorf("%s: service is required", where)
		}
		if e.As != "" && !asPattern.MatchString(e.As) && !tokenPattern.MatchString(e.As) {
			return fmt.Errorf("%s: as %q is not an identity name or token", where, e.As)
		}
		switch e.Request.Method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return fmt.Errorf("%s: request.method must be GET, POST, PUT, PATCH or DELETE, got %q", where, e.Request.Method)
		}
		if !strings.HasPrefix(e.Request.Path, "/") || strings.ContainsAny(e.Request.Path, "?# ") {
			return fmt.Errorf("%s: request.path must start with / and carry no query (use request.query), got %q", where, e.Request.Path)
		}
		if strings.TrimSpace(e.Note) == "" {
			return fmt.Errorf("%s: note is required", where)
		}
	}
	return nil
}

// Validate checks the timeline against the environment's services: every event
// names a service in the environment and an identity that service can honor.
func (t *Timeline) Validate(services map[string]ServiceInfo) error {
	for _, e := range t.Events {
		info, ok := services[e.Service]
		if !ok {
			names := make([]string, 0, len(services))
			for name := range services {
				names = append(names, name)
			}
			sort.Strings(names)
			return fmt.Errorf("timeline: event %q: unknown service %q; the environment has: %s", e.ID, e.Service, strings.Join(names, ", "))
		}
		if _, err := ResolveIdentity(e.As, info.IdentityPrefixes, "owner-token"); err != nil {
			return fmt.Errorf("timeline: event %q: service %q: %w", e.ID, e.Service, err)
		}
	}
	return nil
}

// ResolveIdentity returns the bearer token an event uses. "" and "owner" are
// the service's own token. A string beginning with one of the resource's
// identity prefixes is used as that credential. Any other bare name becomes
// the first prefix plus the name (daniel -> xoxp-fab-daniel). A service without
// identity prefixes has no other identity, and says so.
func ResolveIdentity(as string, prefixes []string, ownerToken string) (string, error) {
	if as == "" || as == "owner" {
		return ownerToken, nil
	}
	if len(prefixes) == 0 {
		return "", fmt.Errorf("identity %q is not available: this resource has only its owner identity (use as: owner or omit as)", as)
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(as, prefix) {
			return as, nil
		}
	}
	if !asPattern.MatchString(as) {
		return "", fmt.Errorf("identity %q must be a bare name or start with one of %s", as, strings.Join(prefixes, ", "))
	}
	return prefixes[0] + as, nil
}

// Days returns the sorted distinct days that have events.
func (t *Timeline) Days() []int {
	set := map[int]bool{}
	for _, e := range t.Events {
		set[e.Day] = true
	}
	days := make([]int, 0, len(set))
	for d := range set {
		days = append(days, d)
	}
	sort.Ints(days)
	return days
}

// Sorted returns events ordered by day, then at, then file order.
func (t *Timeline) Sorted() []Event {
	out := append([]Event(nil), t.Events...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		return out[i].At < out[j].At
	})
	return out
}

// ForDay returns one day's events in application order.
func (t *Timeline) ForDay(day int) []Event {
	var out []Event
	for _, e := range t.Sorted() {
		if e.Day == day {
			out = append(out, e)
		}
	}
	return out
}
