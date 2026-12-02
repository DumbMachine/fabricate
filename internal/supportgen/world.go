package supportgen

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"sort"
	"strings"
	"time"
)

// World is the help-desk-neutral expansion of a pack: every output (Zendesk,
// Zoho Desk, Drive, timelines, answers) is a projection of the same world.
type World struct {
	Pack      *Pack
	Customers []*Customer
	Orgs      []*Org
	Agents    []*Agent // Agents[0] is the admin (support lead)
	History   []*Ticket
	Feed      []*Ticket
	loc       *time.Location
	rng       *rand.Rand
}

type Customer struct {
	Index                  int
	FirstName, LastName    string
	Email, Phone           string
	Plan                   string
	Org                    *Org
	AccountID              string
	KYC, Card, State, City string
	Last4                  string
	Opened                 time.Time
}

func (c *Customer) Name() string { return c.FirstName + " " + c.LastName }

type Org struct {
	Index        int
	Name, Domain string
	Created      time.Time
}

type Agent struct {
	Index       int
	Name, Email string
	Group       string // empty for the admin
	Admin       bool
}

func (a *Agent) FirstName() string { first, _, _ := strings.Cut(a.Name, " "); return first }

type Message struct {
	At       time.Time
	Customer bool // false: an agent wrote it
	Agent    *Agent
	Body     string
	Private  bool
}

type Ticket struct {
	Index    int
	Ref      string // feed tickets: the answer-key id (lg-q-0001)
	Intent   *Intent
	Customer *Customer
	Subject  string
	Body     string
	Created  time.Time
	Updated  time.Time
	Status   string // history: solved | closed; feed: new
	Group    string
	Assignee *Agent
	Messages []Message
	Tags     []string
	Day      int    // feed only
	At       string // feed only, HH:MM local
}

// NewAccount is true when the customer's account was under 30 days old when
// the ticket was opened (check holds depend on it).
func (t *Ticket) NewAccount() bool { return t.Created.Sub(t.Customer.Opened) < 30*24*time.Hour }

func Build(p *Pack) (*World, error) {
	loc, err := time.LoadLocation(p.Company.Timezone)
	if err != nil {
		return nil, err
	}
	w := &World{Pack: p, loc: loc, rng: rand.New(rand.NewPCG(p.Seed, p.Seed^0x9e3779b97f4a7c15))}
	w.buildTeam()
	if err := w.buildCustomers(); err != nil {
		return nil, err
	}
	if err := w.buildHistory(); err != nil {
		return nil, err
	}
	if err := w.buildFeed(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *World) date(s string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02", s, w.loc)
	return t
}

func (w *World) pick(list []string) string { return list[w.rng.IntN(len(list))] }

func (w *World) weighted(weights map[string]float64) string {
	keys := make([]string, 0, len(weights))
	total := 0.0
	for k, v := range weights {
		keys = append(keys, k)
		total += v
	}
	sort.Strings(keys)
	r := w.rng.Float64() * total
	for _, k := range keys {
		r -= weights[k]
		if r <= 0 {
			return k
		}
	}
	return keys[len(keys)-1]
}

func (w *World) buildTeam() {
	p := w.Pack
	w.Agents = append(w.Agents, &Agent{Index: 0, Name: p.Team.Admin.Name, Email: p.Team.Admin.Email, Admin: true})
	for i, a := range p.Team.Agents {
		w.Agents = append(w.Agents, &Agent{Index: i + 1, Name: a.Name, Email: a.Email, Group: a.Group})
	}
}

func (w *World) agentFor(group string) *Agent {
	var candidates []*Agent
	for _, a := range w.Agents[1:] {
		if a.Group == group {
			candidates = append(candidates, a)
		}
	}
	if len(candidates) == 0 {
		return w.Agents[0]
	}
	return candidates[w.rng.IntN(len(candidates))]
}

var slugChars = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	return strings.Trim(slugChars.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

func (w *World) buildCustomers() error {
	p := w.Pack
	spec := p.Customers
	personal := map[string]float64{}
	for plan, weight := range spec.Plans {
		if plan != "Business" {
			personal[plan] = weight
		}
	}
	feedStart := w.date(p.Feed.FirstDay)
	historyFrom := w.date(p.History.From)
	mailDomains := []string{"mailbox.example", "inbox.example", "post.example", "fastmail.example"}
	used := map[string]bool{}
	for i := 0; i < spec.Count; i++ {
		c := &Customer{Index: i, FirstName: w.pick(p.Vocabulary.FirstNames), LastName: w.pick(p.Vocabulary.LastNames)}
		c.State = w.pick(spec.States)
		c.City = w.pick(p.Vocabulary.Cities)
		c.KYC = w.weighted(spec.KYCStatus)
		c.Card = w.weighted(spec.CardStatus)
		c.Last4 = fmt.Sprintf("%04d", w.rng.IntN(10000))
		c.AccountID = fmt.Sprintf("LG-%06d", 100000+w.rng.IntN(900000))
		c.Phone = fmt.Sprintf("+1 %03d 555 %04d", 200+w.rng.IntN(700), w.rng.IntN(10000))
		local := strings.ToLower(c.FirstName + "." + c.LastName)
		if w.rng.Float64() < spec.BusinessShare {
			c.Plan = "Business"
			org := &Org{Index: len(w.Orgs), Name: c.LastName + " " + w.pick(p.Vocabulary.BusinessSuffixes)}
			org.Domain = slug(org.Name) + ".example"
			for used["@"+org.Domain] {
				org.Name += " " + c.City
				org.Domain = slug(org.Name) + ".example"
			}
			used["@"+org.Domain] = true
			c.Org = org
			w.Orgs = append(w.Orgs, org)
			c.Email = strings.ToLower(c.FirstName) + "@" + org.Domain
		} else {
			c.Plan = w.weighted(personal)
			c.Email = local + "@" + w.pick(mailDomains)
		}
		for n := 2; used[c.Email]; n++ {
			at := strings.Index(c.Email, "@")
			c.Email = fmt.Sprintf("%s%d%s", strings.TrimRight(c.Email[:at], "0123456789"), n, c.Email[at:])
		}
		used[c.Email] = true
		// The `pending` and `rejected` customers are new: verification
		// happens when an account is opened.
		if w.rng.Float64() < spec.NewAccountShare || c.KYC != "verified" {
			c.Opened = feedStart.Add(-time.Duration(1+w.rng.IntN(28)) * 24 * time.Hour).Add(time.Duration(9+w.rng.IntN(8)) * time.Hour)
		} else {
			span := feedStart.Sub(historyFrom.AddDate(-2, 0, 0)) - 30*24*time.Hour
			c.Opened = historyFrom.AddDate(-2, 0, 0).Add(time.Duration(w.rng.Int64N(int64(span))))
		}
		if c.Org != nil {
			c.Org.Created = c.Opened
		}
		w.Customers = append(w.Customers, c)
	}
	return nil
}

func (w *World) customerFor(in *Intent, at time.Time, filter CustomerFilter) (*Customer, error) {
	for tries := 0; tries < 5000; tries++ {
		c := w.Customers[w.rng.IntN(len(w.Customers))]
		if c.Opened.After(at) || !matches(in.Customer, c) || !matches(filter, c) {
			continue
		}
		// Unverified customers only ask about verification.
		if c.KYC != "verified" && len(in.Customer.KYCStatus) == 0 {
			continue
		}
		return c, nil
	}
	return nil, fmt.Errorf("intent %s: no customer matches its filter at %s", in.ID, at.Format(time.DateOnly))
}

func matches(f CustomerFilter, c *Customer) bool {
	if len(f.Plan) > 0 && !contains(f.Plan, c.Plan) {
		return false
	}
	if len(f.KYCStatus) > 0 && !contains(f.KYCStatus, c.KYC) {
		return false
	}
	return true
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func (w *World) pickIntent(answerable bool) *Intent {
	total := 0
	for i := range w.Pack.Intents {
		total += w.Pack.Intents[i].Weight
	}
	r := w.rng.IntN(total)
	for i := range w.Pack.Intents {
		r -= w.Pack.Intents[i].Weight
		if r < 0 {
			return &w.Pack.Intents[i]
		}
	}
	return &w.Pack.Intents[len(w.Pack.Intents)-1]
}

// businessTime moves t onto a weekday between 08:00 and 18:00 local.
func (w *World) businessTime(t time.Time) time.Time {
	t = t.In(w.loc)
	for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		t = t.AddDate(0, 0, 1)
	}
	if t.Hour() < 8 || t.Hour() >= 18 {
		t = time.Date(t.Year(), t.Month(), t.Day(), 8+w.rng.IntN(10), w.rng.IntN(60), 0, 0, w.loc)
	}
	return t
}

func (w *World) newTicket(in *Intent, c *Customer, created time.Time) *Ticket {
	t := &Ticket{Intent: in, Customer: c, Created: created, Group: in.Group}
	vars := w.vars(t)
	t.Subject = render(w.Pack, w.pick(in.Subjects), vars)
	t.Body = render(w.Pack, w.pick(in.Bodies), vars)
	t.Messages = []Message{{At: created, Customer: true, Body: t.Body}}
	t.Tags = []string{in.Group, strings.ToLower(c.Plan)}
	return t
}

func (w *World) buildHistory() error {
	p := w.Pack
	from, to := w.date(p.History.From), w.date(p.History.To)
	span := to.Sub(from)
	for i := 0; i < p.History.Tickets; i++ {
		created := w.businessTime(from.Add(time.Duration(w.rng.Int64N(int64(span)))))
		in := w.pickIntent(false)
		c, err := w.customerFor(in, created, CustomerFilter{})
		if err != nil {
			// Filtered intents (pending verification) only fit new
			// customers; skip them in history.
			i--
			continue
		}
		t := w.newTicket(in, c, created)
		t.Assignee = w.agentFor(in.Group)
		replyAt := w.businessTime(created.Add(time.Duration(1+w.rng.IntN(26)) * time.Hour))
		if in.Expect == "escalate" {
			t.Messages = append(t.Messages,
				Message{At: replyAt, Agent: t.Assignee, Body: w.greet(t) + "Thanks for letting us know. A specialist is reviewing this and will follow up within 1 business day." + w.signoff(t.Assignee)},
				Message{At: replyAt.Add(2 * time.Minute), Agent: t.Assignee, Private: true, Body: w.escalationNote(in)})
			if in.EscalateTo == "lead" {
				t.Assignee = w.Agents[0]
			} else {
				t.Group = "trust"
				t.Assignee = w.agentFor("trust")
			}
		} else {
			t.Messages = append(t.Messages, Message{At: replyAt, Agent: t.Assignee, Body: w.greet(t) + w.historyReply(t, replyAt) + w.signoff(t.Assignee)})
			if w.rng.Float64() < 0.1 {
				t.Messages = append(t.Messages, Message{At: replyAt.Add(3 * time.Minute), Agent: t.Assignee, Private: true,
					Body: fmt.Sprintf("Customer is on %s (%s). Answered from the help center.", c.Plan, c.AccountID)})
			}
		}
		last := t.Messages[len(t.Messages)-1].At
		if w.rng.Float64() < 0.3 {
			last = last.Add(time.Duration(1+w.rng.IntN(20)) * time.Hour)
			t.Messages = append(t.Messages, Message{At: last, Customer: true, Body: w.pick([]string{"Thanks, that helps!", "Got it, thank you.", "Perfect, thanks for the quick answer.", "OK thanks"})})
		}
		t.Updated = last
		t.Status = "solved"
		if to.Sub(last) > 28*24*time.Hour {
			t.Status = "closed"
		}
		w.History = append(w.History, t)
	}
	sort.SliceStable(w.History, func(i, j int) bool { return w.History[i].Created.Before(w.History[j].Created) })
	for i, t := range w.History {
		t.Index = i
	}
	return nil
}

func (w *World) escalationNote(in *Intent) string {
	if in.EscalateTo == "lead" {
		return "Needs the support lead's decision (fee waiver or regulator complaint). Holding reply sent; no promises made."
	}
	return "Escalated to Trust & Safety per the escalation runbook. Holding reply sent; no promises made."
}

// historyReply answers with the policy in force at the time: the earliest
// stale entry whose `until` has not passed replaces the current reply.
func (w *World) historyReply(t *Ticket, at time.Time) string {
	facts := t.Intent.Required
	best := ""
	bestUntil := time.Time{}
	for _, s := range w.Pack.Stale {
		until := w.date(s.Until).Add(24 * time.Hour)
		if !contains(facts, s.Fact) || !at.Before(until) {
			continue
		}
		if best == "" || until.Before(bestUntil) {
			best, bestUntil = s.Reply, until
		}
	}
	if best != "" {
		return best
	}
	return render(w.Pack, t.Intent.Reply, w.vars(t))
}

func (w *World) greet(t *Ticket) string { return "Hi " + t.Customer.FirstName + ",\n\n" }

func (w *World) signoff(a *Agent) string {
	return "\n\nBest,\n" + a.FirstName() + "\n" + w.Pack.Company.Name + " Support"
}

func (w *World) vars(t *Ticket) map[string]string {
	c := t.Customer
	amounts := []string{"$85.00", "$240.00", "$1,250.00", "$3,400.00", "$7,500.00", "$12,000.00", "$30,000.00", "$480.00"}
	date := t.Created.AddDate(0, 0, -(1 + w.rng.IntN(20)))
	v := map[string]string{
		"first_name": c.FirstName, "last4": c.Last4, "amount": w.pick(amounts), "merchant": w.pick(w.Pack.Vocabulary.Merchants),
		"country": w.pick(w.Pack.Vocabulary.Countries), "date": date.Format("January 2"), "account_id": c.AccountID,
		"city": c.City, "plan": c.Plan,
	}
	if t.NewAccount() {
		v["new_account"] = "true"
	}
	return v
}

var (
	conditional = regexp.MustCompile(`(?s)\{(plan|when):([A-Za-z_]+)\}(.*?)(?:\{else\}(.*?))?\{end\}`)
)

// render fills {name} slots, {fact:id} with the fact's value for the
// customer's plan, and {plan:X}..{else}..{end} / {when:flag}..{end}.
func render(p *Pack, text string, vars map[string]string) string {
	text = conditional.ReplaceAllStringFunc(text, func(m string) string {
		parts := conditional.FindStringSubmatch(m)
		ok := false
		switch parts[1] {
		case "plan":
			ok = vars["plan"] == parts[2]
		case "when":
			ok = vars[parts[2]] != ""
		}
		if ok {
			return parts[3]
		}
		return parts[4]
	})
	return placeholder.ReplaceAllStringFunc(text, func(m string) string {
		parts := placeholder.FindStringSubmatch(m)
		if parts[1] == "fact" {
			keys := p.Fact(parts[2]).KeysFor(vars["plan"])
			if len(keys) > 0 {
				return keys[0]
			}
			return p.Fact(parts[2]).Text
		}
		if value, ok := vars[parts[1]]; ok {
			return value
		}
		return m
	})
}

// buildFeed lays out the gym's incoming tickets: every intent at least once,
// each correction's intent on day 1 and again on every day from 3 (so a
// correction can be given and then must hold), the rest by weight.
func (w *World) buildFeed() error {
	p := w.Pack
	type slot struct {
		intent *Intent
		day    int
		filter CustomerFilter
	}
	var slots []slot
	for _, c := range p.Corrections {
		for _, id := range c.Intents {
			in := w.intent(id)
			for _, day := range append([]int{1}, rangeInts(3, p.Feed.Days)...) {
				slots = append(slots, slot{in, day, c.Customer})
			}
		}
	}
	seen := map[string]bool{}
	for _, s := range slots {
		seen[s.intent.ID] = true
	}
	for i := range p.Intents {
		if !seen[p.Intents[i].ID] {
			slots = append(slots, slot{&p.Intents[i], 0, CustomerFilter{}})
		}
	}
	total := p.Feed.Days * p.Feed.TicketsPerDay
	if len(slots) > total {
		return fmt.Errorf("feed: %d required tickets exceed %d slots", len(slots), total)
	}
	for len(slots) < total {
		slots = append(slots, slot{w.pickIntent(true), 0, CustomerFilter{}})
	}
	// Place day-pinned slots, then fill each day to tickets_per_day.
	perDay := make([][]slot, p.Feed.Days+1)
	var free []slot
	for _, s := range slots {
		if s.day > 0 {
			perDay[s.day] = append(perDay[s.day], s)
		} else {
			free = append(free, s)
		}
	}
	w.rng.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	for day := 1; day <= p.Feed.Days; day++ {
		for len(perDay[day]) < p.Feed.TicketsPerDay && len(free) > 0 {
			perDay[day] = append(perDay[day], free[0])
			free = free[1:]
		}
	}
	start, _ := time.Parse("15:04", p.Feed.Hours[0])
	end, _ := time.Parse("15:04", p.Feed.Hours[1])
	minutes := int(end.Sub(start).Minutes())
	first := w.date(p.Feed.FirstDay)
	n := 0
	for day := 1; day <= p.Feed.Days; day++ {
		times := make([]int, len(perDay[day]))
		for i := range times {
			times[i] = start.Hour()*60 + start.Minute() + w.rng.IntN(minutes)
		}
		sort.Ints(times)
		w.rng.Shuffle(len(perDay[day]), func(i, j int) { perDay[day][i], perDay[day][j] = perDay[day][j], perDay[day][i] })
		date := first.AddDate(0, 0, day-1)
		for i, s := range perDay[day] {
			at := time.Date(date.Year(), date.Month(), date.Day(), times[i]/60, times[i]%60, 0, 0, w.loc)
			c, err := w.customerFor(s.intent, at, s.filter)
			if err != nil {
				return err
			}
			n++
			t := w.newTicket(s.intent, c, at)
			t.Ref = fmt.Sprintf("%s-q-%04d", p.ID, n)
			t.Status = "new"
			t.Day, t.At = day, at.Format("15:04")
			t.Updated = at
			w.Feed = append(w.Feed, t)
		}
	}
	return nil
}

func (w *World) intent(id string) *Intent {
	for i := range w.Pack.Intents {
		if w.Pack.Intents[i].ID == id {
			return &w.Pack.Intents[i]
		}
	}
	return nil
}

func rangeInts(from, to int) []int {
	var out []int
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}
