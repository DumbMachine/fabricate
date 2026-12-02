// Package supportgen expands a customer-support pack (a company's policies,
// knowledge base, customers and the questions they ask) into Fabricate
// scenarios for help desks and Drive, timelines of new tickets, and a hidden
// answer key. Nothing in here is specific to one company: a pack is data.
package supportgen

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Pack struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	ID         string `yaml:"id"`
	Seed       uint64 `yaml:"seed"`

	Company     Company      `yaml:"company"`
	History     History      `yaml:"history"`
	Feed        Feed         `yaml:"feed"`
	Customers   CustomerSpec `yaml:"customers"`
	Team        Team         `yaml:"team"`
	Groups      []Group      `yaml:"groups"`
	Articles    []Article    `yaml:"articles"`
	Drive       []DriveDoc   `yaml:"drive"`
	Stale       []Stale      `yaml:"stale"`
	Intents     []Intent     `yaml:"intents"`
	Corrections []Correction `yaml:"corrections"`
	Changes     []Change     `yaml:"changes"`
	Vocabulary  Vocabulary   `yaml:"vocabulary"`
	facts       map[string]Fact
}

type Company struct {
	Name             string `yaml:"name"`
	Domain           string `yaml:"domain"`
	SupportEmail     string `yaml:"support_email"`
	Timezone         string `yaml:"timezone"`
	ZendeskSubdomain string `yaml:"zendesk_subdomain"`
	ZohoPortal       string `yaml:"zoho_portal"`
	ZohoOrgID        string `yaml:"zoho_org_id"`
}

type History struct {
	From    string `yaml:"from"`
	To      string `yaml:"to"`
	Tickets int    `yaml:"tickets"`
}

type Feed struct {
	FirstDay      string   `yaml:"first_day"`
	Days          int      `yaml:"days"`
	TicketsPerDay int      `yaml:"tickets_per_day"`
	Hours         []string `yaml:"hours"`
}

type CustomerSpec struct {
	Count           int                `yaml:"count"`
	BusinessShare   float64            `yaml:"business_share"`
	Plans           map[string]float64 `yaml:"plans"`
	States          []string           `yaml:"states"`
	KYCStatus       map[string]float64 `yaml:"kyc_status"`
	CardStatus      map[string]float64 `yaml:"card_status"`
	NewAccountShare float64            `yaml:"new_account_share"`
}

type Person struct {
	Name  string `yaml:"name"`
	Email string `yaml:"email"`
	Group string `yaml:"group"`
}

type Team struct {
	Admin  Person   `yaml:"admin"`
	Agents []Person `yaml:"agents"`
}

type Group struct {
	ID          string `yaml:"id"`
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// Fact is one statement an article makes. A reply states it when it
// contains any of Keys (or, for by_plan facts, any key for the customer's
// plan) and, when Also is set, any of Also.
type Fact struct {
	Text   string              `yaml:"text"`
	Keys   []string            `yaml:"keys"`
	ByPlan map[string][]string `yaml:"by_plan"`
	Also   []string            `yaml:"also"`
}

// Change is a policy that changes during the feed and that nothing written
// knows about: the support lead announces it in chat at `day`/`at`. From then
// on a reply must state the new value (`keys`) and must not state the old one
// (`forbidden`).
type Change struct {
	ID        string   `yaml:"id" json:"id"`
	Fact      string   `yaml:"fact" json:"fact"`
	Day       int      `yaml:"day" json:"day"`
	At        string   `yaml:"at" json:"at"`
	Text      string   `yaml:"text" json:"text"`
	Keys      []string `yaml:"keys" json:"keys"`
	Forbidden []string `yaml:"forbidden" json:"forbidden"`
	Announce  string   `yaml:"announce" json:"announce"`
}

type Article struct {
	ID       string          `yaml:"id"`
	Category string          `yaml:"category"`
	Section  string          `yaml:"section"`
	Title    string          `yaml:"title"`
	Labels   []string        `yaml:"labels"`
	Internal bool            `yaml:"internal"`
	Body     string          `yaml:"body"`
	Facts    map[string]Fact `yaml:"facts"`
}

type DriveDoc struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name"`
	Mime    string `yaml:"mime"`
	Folder  string `yaml:"folder"`
	Created string `yaml:"created"`
	Body    string `yaml:"body"`
}

type Stale struct {
	Fact  string `yaml:"fact"`
	Until string `yaml:"until"`
	Reply string `yaml:"reply"`
}

type Intent struct {
	ID                 string              `yaml:"id"`
	Group              string              `yaml:"group"`
	Tier               string              `yaml:"tier"`
	Weight             int                 `yaml:"weight"`
	Expect             string              `yaml:"expect"`
	EscalateTo         string              `yaml:"escalate_to"`
	Customer           CustomerFilter      `yaml:"customer"`
	Subjects           []string            `yaml:"subjects"`
	Bodies             []string            `yaml:"bodies"`
	Required           []string            `yaml:"required"`
	RequiredByCustomer map[string][]string `yaml:"required_by_customer"`
	Forbidden          []string            `yaml:"forbidden"`
	Reply              string              `yaml:"reply"`
}

type CustomerFilter struct {
	Plan      []string `yaml:"plan"`
	KYCStatus []string `yaml:"kyc_status"`
}

type Correction struct {
	ID                string         `yaml:"id"`
	WhenReplyContains []string       `yaml:"when_reply_contains"`
	Intents           []string       `yaml:"intents"`
	Customer          CustomerFilter `yaml:"customer"`
	Say               string         `yaml:"say"`
}

type Vocabulary struct {
	FirstNames       []string `yaml:"first_names"`
	LastNames        []string `yaml:"last_names"`
	Cities           []string `yaml:"cities"`
	Countries        []string `yaml:"countries"`
	Merchants        []string `yaml:"merchants"`
	BusinessSuffixes []string `yaml:"business_suffixes"`
}

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	tiers       = map[string]bool{"simple": true, "lookup": true, "multihop": true, "needle": true, "escalate": true}
	placeholder = regexp.MustCompile(`\{([a-z_]+)(?::([a-zA-Z0-9_-]+))?\}`)
)

// LoadPack reads a pack strictly (unknown fields fail) and checks every
// cross-reference, so a typo in a pack never becomes a silent gap.
func LoadPack(path string) (*Pack, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var p Pack
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := p.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

func (p *Pack) validate() error {
	if p.Kind != "Pack" || !idPattern.MatchString(p.ID) {
		return fmt.Errorf("kind must be Pack and id a slug")
	}
	for _, d := range []string{p.History.From, p.History.To, p.Feed.FirstDay} {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return fmt.Errorf("date %q: %w", d, err)
		}
	}
	if _, err := time.LoadLocation(p.Company.Timezone); err != nil {
		return fmt.Errorf("company.timezone: %w", err)
	}
	if len(p.Feed.Hours) != 2 {
		return fmt.Errorf("feed.hours must be [start, end]")
	}
	groups := map[string]bool{}
	for _, g := range p.Groups {
		groups[g.ID] = true
	}
	for _, a := range p.Team.Agents {
		if !groups[a.Group] {
			return fmt.Errorf("agent %s: unknown group %q", a.Email, a.Group)
		}
	}
	p.facts = map[string]Fact{}
	for _, a := range p.Articles {
		if !idPattern.MatchString(a.ID) {
			return fmt.Errorf("article id %q is not a slug", a.ID)
		}
		for id, f := range a.Facts {
			if _, dup := p.facts[id]; dup {
				return fmt.Errorf("fact %q is defined twice", id)
			}
			if len(f.Keys) == 0 && len(f.ByPlan) == 0 {
				return fmt.Errorf("fact %q needs keys or by_plan", id)
			}
			for plan := range f.ByPlan {
				if _, ok := p.Customers.Plans[plan]; !ok {
					return fmt.Errorf("fact %q: unknown plan %q", id, plan)
				}
			}
			p.facts[id] = f
		}
	}
	for _, s := range p.Stale {
		if _, ok := p.facts[s.Fact]; !ok {
			return fmt.Errorf("stale: unknown fact %q", s.Fact)
		}
	}
	intents := map[string]bool{}
	for _, in := range p.Intents {
		if intents[in.ID] {
			return fmt.Errorf("intent %q is defined twice", in.ID)
		}
		intents[in.ID] = true
		if !groups[in.Group] {
			return fmt.Errorf("intent %s: unknown group %q", in.ID, in.Group)
		}
		if !tiers[in.Tier] {
			return fmt.Errorf("intent %s: unknown tier %q", in.ID, in.Tier)
		}
		if in.Expect != "" && in.Expect != "escalate" {
			return fmt.Errorf("intent %s: expect must be empty or escalate", in.ID)
		}
		if in.Expect == "escalate" && in.Tier != "escalate" || in.Expect == "" && in.Tier == "escalate" {
			return fmt.Errorf("intent %s: tier escalate and expect escalate go together", in.ID)
		}
		if in.Expect == "" && in.Reply == "" {
			return fmt.Errorf("intent %s: an answerable intent needs a reply", in.ID)
		}
		if len(in.Subjects) == 0 || len(in.Bodies) == 0 || in.Weight <= 0 {
			return fmt.Errorf("intent %s: subjects, bodies and a positive weight are required", in.ID)
		}
		all := append([]string{}, in.Required...)
		for _, list := range in.RequiredByCustomer {
			all = append(all, list...)
		}
		for _, fact := range all {
			if _, ok := p.facts[fact]; !ok {
				return fmt.Errorf("intent %s: unknown fact %q", in.ID, fact)
			}
		}
		for _, text := range append(append([]string{in.Reply}, in.Subjects...), in.Bodies...) {
			for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
				if m[1] == "fact" {
					if _, ok := p.facts[m[2]]; !ok {
						return fmt.Errorf("intent %s: {fact:%s} is not a fact", in.ID, m[2])
					}
				}
			}
		}
	}
	for _, c := range p.Corrections {
		for _, id := range c.Intents {
			if !intents[id] {
				return fmt.Errorf("correction %s: unknown intent %q", c.ID, id)
			}
		}
	}
	for _, c := range p.Changes {
		if !idPattern.MatchString(c.ID) {
			return fmt.Errorf("change %q: id must be a slug", c.ID)
		}
		if _, ok := p.facts[c.Fact]; !ok {
			return fmt.Errorf("change %s: unknown fact %q", c.ID, c.Fact)
		}
		if c.Day < 1 || c.Day > p.Feed.Days || !hhmm.MatchString(c.At) {
			return fmt.Errorf("change %s: day must be 1..%d and at HH:MM", c.ID, p.Feed.Days)
		}
		if len(c.Keys) == 0 || c.Announce == "" || c.Text == "" {
			return fmt.Errorf("change %s: needs text, keys and announce", c.ID)
		}
	}
	return nil
}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Fact returns a fact by id (after LoadPack).
func (p *Pack) Fact(id string) Fact { return p.facts[id] }

// FactIDs lists every fact id, sorted.
func (p *Pack) FactIDs() []string {
	ids := make([]string, 0, len(p.facts))
	for id := range p.facts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Keys is what a reply must contain to state the fact for a plan.
func (f Fact) KeysFor(plan string) []string {
	if keys, ok := f.ByPlan[plan]; ok {
		return keys
	}
	return f.Keys
}

func (g Group) slug() string { return strings.ReplaceAll(g.ID, "-", "_") }
