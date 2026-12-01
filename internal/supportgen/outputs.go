package supportgen

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/scenario"
	"gopkg.in/yaml.v3"
	_ "modernc.org/sqlite"
)

// Service names equal Krucible's connection kinds, so a gym can connect each
// sandbox under the kind that talks to it.
const (
	serviceZendesk = "zendesk"
	serviceZoho    = "zoho-desk"
	serviceDrive   = "google-drive"
)

func stampZ(t time.Time) string  { return t.UTC().Format("2006-01-02T15:04:05Z") }
func stampMs(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// ---------------------------------------------------------------- Zendesk

func (w *World) zendeskState() map[string]any {
	p := w.Pack
	epoch := w.date(p.History.From).AddDate(-1, 0, 0)
	groupID := map[string]int64{}
	var groups []any
	for i, g := range p.Groups {
		groupID[g.ID] = int64(101 + i)
		groups = append(groups, map[string]any{"id": groupID[g.ID], "name": g.Name, "description": g.Description,
			"created_at": stampZ(epoch), "updated_at": stampZ(epoch)})
	}
	agentID := func(a *Agent) int64 { return int64(1 + a.Index) }
	customerID := func(c *Customer) int64 { return int64(10001 + c.Index) }
	orgID := func(o *Org) int64 { return int64(501 + o.Index) }
	var users []any
	for _, a := range w.Agents {
		u := map[string]any{"id": agentID(a), "name": a.Name, "email": a.Email, "role": "agent", "time_zone": p.Company.Timezone,
			"created_at": stampZ(epoch), "updated_at": stampZ(epoch)}
		if a.Admin {
			u["role"] = "admin"
		} else {
			u["default_group_id"] = groupID[a.Group]
		}
		users = append(users, u)
	}
	for _, c := range w.Customers {
		u := map[string]any{"id": customerID(c), "name": c.Name(), "email": c.Email, "role": "end-user", "phone": c.Phone,
			"external_id": c.AccountID, "tags": []string{strings.ToLower(c.Plan)},
			"user_fields": map[string]any{"plan": c.Plan, "account_id": c.AccountID, "kyc_status": c.KYC, "card_status": c.Card,
				"account_opened": c.Opened.Format("2006-01-02"), "state": c.State, "card_last4": c.Last4},
			"created_at": stampZ(c.Opened), "updated_at": stampZ(c.Opened)}
		if c.Org != nil {
			u["organization_id"] = orgID(c.Org)
		}
		users = append(users, u)
	}
	var orgs []any
	for _, o := range w.Orgs {
		orgs = append(orgs, map[string]any{"id": orgID(o), "name": o.Name, "domain_names": []string{o.Domain}, "tags": []string{"business"},
			"created_at": stampZ(o.Created), "updated_at": stampZ(o.Created)})
	}
	const fieldPlan, fieldAccount, fieldArea = 360100, 360101, 360102
	var planOptions, areaOptions []any
	for _, plan := range sortedKeys(p.Customers.Plans) {
		planOptions = append(planOptions, map[string]any{"name": plan, "value": "plan_" + strings.ToLower(plan)})
	}
	for _, g := range p.Groups {
		areaOptions = append(areaOptions, map[string]any{"name": g.Name, "value": "area_" + g.slug()})
	}
	fields := []any{
		map[string]any{"id": fieldPlan, "type": "tagger", "title": "Plan", "position": 1, "options": planOptions, "created_at": stampZ(epoch), "updated_at": stampZ(epoch)},
		map[string]any{"id": fieldAccount, "type": "text", "title": "Account ID", "position": 2, "created_at": stampZ(epoch), "updated_at": stampZ(epoch)},
		map[string]any{"id": fieldArea, "type": "tagger", "title": "Product area", "position": 3, "options": areaOptions, "created_at": stampZ(epoch), "updated_at": stampZ(epoch)},
	}
	macros := w.zendeskMacros(epoch)
	var tickets, comments []any
	commentID := int64(1)
	for _, t := range w.History {
		id := int64(1 + t.Index)
		ticket := map[string]any{
			"id": id, "subject": t.Subject, "description": t.Body, "status": t.Status, "priority": "normal", "type": "question",
			"requester_id": customerID(t.Customer), "submitter_id": customerID(t.Customer), "assignee_id": agentID(t.Assignee),
			"group_id": groupID[t.Group], "via": "email", "tags": t.Tags,
			"custom_fields": []any{
				map[string]any{"id": fieldPlan, "value": "plan_" + strings.ToLower(t.Customer.Plan)},
				map[string]any{"id": fieldAccount, "value": t.Customer.AccountID},
				map[string]any{"id": fieldArea, "value": "area_" + strings.ReplaceAll(t.Intent.Group, "-", "_")},
			},
			"created_at": stampZ(t.Created), "updated_at": stampZ(t.Updated),
		}
		if t.Intent.Expect == "escalate" {
			ticket["type"] = "incident"
			ticket["priority"] = "high"
		}
		if t.Customer.Org != nil {
			ticket["organization_id"] = orgID(t.Customer.Org)
		}
		tickets = append(tickets, ticket)
		for _, m := range t.Messages {
			author := customerID(t.Customer)
			via := "email"
			if !m.Customer {
				author, via = agentID(m.Agent), "web"
			}
			c := map[string]any{"id": commentID, "ticket_id": id, "author_id": author, "body": m.Body, "via": via, "created_at": stampZ(m.At)}
			if m.Private {
				c["private"] = true
			}
			comments = append(comments, c)
			commentID++
		}
	}
	state := map[string]any{
		"subdomain": p.Company.ZendeskSubdomain, "current_user_id": agentID(w.Agents[0]),
		"organizations": orEmpty(orgs), "groups": groups, "users": users, "ticket_fields": fields,
		"macros": macros, "tickets": orEmpty(tickets), "comments": orEmpty(comments),
	}
	w.zendeskHelpCenter(state, agentID(w.Agents[0]), epoch)
	return state
}

// zendeskMacros turns plan-independent replies into macros, plus every
// stale reply as a macro, the way real macro libraries drift.
func (w *World) zendeskMacros(epoch time.Time) []any {
	var macros []any
	id := int64(800)
	groupName := map[string]string{}
	for _, g := range w.Pack.Groups {
		groupName[g.ID] = g.Name
	}
	staleFacts := map[string]bool{}
	for _, st := range w.Pack.Stale {
		staleFacts[st.Fact] = true
	}
	for _, in := range w.Pack.Intents {
		if in.Expect == "escalate" || strings.ContainsAny(in.Reply, "{") {
			continue
		}
		// Nobody updated the macro when the policy changed: only the stale
		// versions below exist for this intent.
		hasStale := false
		for _, fact := range in.Required {
			hasStale = hasStale || staleFacts[fact]
		}
		if hasStale {
			continue
		}
		id++
		macros = append(macros, map[string]any{"id": id, "title": groupName[in.Group] + "::" + in.Subjects[0], "position": int(id - 800),
			"actions": []any{map[string]any{"field": "comment_value", "value": in.Reply}}, "created_at": stampZ(epoch), "updated_at": stampZ(epoch)})
	}
	// The newest stale reply per fact is still an active macro (macro
	// libraries drift); older ones are inactive.
	latest := map[string]string{}
	for _, st := range w.Pack.Stale {
		if st.Until > latest[st.Fact] {
			latest[st.Fact] = st.Until
		}
	}
	for _, st := range w.Pack.Stale {
		id++
		var title string
		for _, in := range w.Pack.Intents {
			if contains(in.Required, st.Fact) {
				title = groupName[in.Group] + "::" + in.Subjects[0]
				break
			}
		}
		macro := map[string]any{"id": id, "title": title, "position": int(id - 800),
			"actions": []any{map[string]any{"field": "comment_value", "value": st.Reply}}, "created_at": stampZ(epoch), "updated_at": stampZ(w.date(st.Until))}
		if st.Until != latest[st.Fact] {
			macro["title"] = title + " (old)"
			macro["inactive"] = true
		}
		macros = append(macros, macro)
	}
	return macros
}

func (w *World) zendeskHelpCenter(state map[string]any, author int64, epoch time.Time) {
	var categories, sections, articles []any
	categoryID, sectionID := map[string]int64{}, map[string]int64{}
	for i, a := range w.Pack.Articles {
		if a.Internal {
			continue
		}
		if _, ok := categoryID[a.Category]; !ok {
			categoryID[a.Category] = int64(7001 + len(categoryID))
			categories = append(categories, map[string]any{"id": categoryID[a.Category], "name": a.Category, "position": len(categoryID),
				"created_at": stampZ(epoch), "updated_at": stampZ(epoch)})
		}
		key := a.Category + "/" + a.Section
		if _, ok := sectionID[key]; !ok {
			sectionID[key] = int64(7101 + len(sectionID))
			sections = append(sections, map[string]any{"id": sectionID[key], "category_id": categoryID[a.Category], "name": a.Section,
				"created_at": stampZ(epoch), "updated_at": stampZ(epoch)})
		}
		updated := epoch.AddDate(0, 1+i%9, i)
		articles = append(articles, map[string]any{"id": int64(7201 + i), "section_id": sectionID[key], "author_id": author, "title": a.Title,
			"body": htmlParagraphs(a.Body), "label_names": a.Labels, "promoted": i < 3, "position": i, "created_at": stampZ(epoch), "updated_at": stampZ(updated)})
	}
	state["hc_categories"], state["hc_sections"], state["hc_articles"] = categories, sections, articles
}

func htmlParagraphs(text string) string {
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, "<p>"+html.EscapeString(line)+"</p>")
		}
	}
	return strings.Join(out, "\n")
}

// ---------------------------------------------------------------- Zoho Desk

const zohoBase = int64(710000000000000)

func zid(kind, n int) string { return fmt.Sprint(zohoBase + int64(kind)*10000000000 + int64(n)) }

const (
	zDept = iota + 1
	zAgent
	zAccount
	zContact
	zTicket
	zThread
	zComment
	zCategory
	zArticle
)

// zohoInbox is the department new tickets land in; agents route from there.
func zohoInbox() string { return zid(zDept, 0) }

func (w *World) zohoState() map[string]any {
	p := w.Pack
	epoch := w.date(p.History.From).AddDate(-1, 0, 0)
	dept := map[string]string{}
	departments := []any{map[string]any{"id": zohoInbox(), "name": "Customer Support", "description": "Where new tickets arrive.", "createdTime": stampMs(epoch)}}
	allDepts := []string{zohoInbox()}
	for i, g := range p.Groups {
		dept[g.ID] = zid(zDept, i+1)
		allDepts = append(allDepts, dept[g.ID])
		departments = append(departments, map[string]any{"id": dept[g.ID], "name": g.Name, "description": g.Description, "createdTime": stampMs(epoch)})
	}
	agentID := func(a *Agent) string { return zid(zAgent, a.Index+1) }
	var agents []any
	for _, a := range w.Agents {
		first, last, _ := strings.Cut(a.Name, " ")
		ag := map[string]any{"id": agentID(a), "firstName": first, "lastName": last, "emailId": a.Email, "createdTime": stampMs(epoch)}
		if a.Admin {
			ag["roleName"] = "Administrator"
			ag["departmentIds"] = allDepts
		} else {
			ag["departmentIds"] = []string{zohoInbox(), dept[a.Group]}
		}
		agents = append(agents, ag)
	}
	var accounts []any
	for _, o := range w.Orgs {
		accounts = append(accounts, map[string]any{"id": zid(zAccount, o.Index+1), "accountName": o.Name, "website": o.Domain,
			"cf": map[string]any{"cf_segment": "business"}, "createdTime": stampMs(o.Created), "modifiedTime": stampMs(o.Created)})
	}
	contactID := func(c *Customer) string { return zid(zContact, c.Index+1) }
	var contacts []any
	for _, c := range w.Customers {
		ct := map[string]any{"id": contactID(c), "firstName": c.FirstName, "lastName": c.LastName, "email": c.Email, "phone": c.Phone,
			"cf": map[string]any{"cf_plan": c.Plan, "cf_account_id": c.AccountID, "cf_kyc_status": c.KYC, "cf_card_status": c.Card,
				"cf_account_opened": c.Opened.Format("2006-01-02"), "cf_state": c.State, "cf_card_last4": c.Last4},
			"createdTime": stampMs(c.Opened), "modifiedTime": stampMs(c.Opened)}
		if c.Org != nil {
			ct["accountId"] = zid(zAccount, c.Org.Index+1)
		}
		contacts = append(contacts, ct)
	}
	var tickets, threads, comments []any
	threadN, commentN := 0, 0
	for _, t := range w.History {
		id := zid(zTicket, t.Index+1)
		priority := "Medium"
		if t.Intent.Expect == "escalate" {
			priority = "High"
		}
		ticket := map[string]any{
			"id": id, "ticketNumber": fmt.Sprint(1001 + t.Index), "subject": t.Subject, "description": t.Body, "status": "Closed",
			"priority": priority, "channel": "Email", "category": groupTitle(p, t.Intent.Group), "departmentId": dept[t.Group],
			"contactId": contactID(t.Customer), "assigneeId": agentID(t.Assignee), "email": t.Customer.Email, "tags": t.Tags,
			"cf":         map[string]any{"cf_plan": t.Customer.Plan, "cf_account_id": t.Customer.AccountID},
			"closedTime": stampMs(t.Updated), "createdTime": stampMs(t.Created), "modifiedTime": stampMs(t.Updated),
		}
		if t.Customer.Org != nil {
			ticket["accountId"] = zid(zAccount, t.Customer.Org.Index+1)
		}
		tickets = append(tickets, ticket)
		for i, m := range t.Messages {
			if m.Private {
				commentN++
				comments = append(comments, map[string]any{"id": zid(zComment, commentN), "ticketId": id, "commenterId": agentID(m.Agent),
					"content": m.Body, "contentType": "plainText", "commentedTime": stampMs(m.At)})
				continue
			}
			threadN++
			th := map[string]any{"id": zid(zThread, threadN), "ticketId": id, "channel": "EMAIL", "content": m.Body, "contentType": "plainText",
				"createdTime": stampMs(m.At)}
			if m.Customer {
				th["direction"], th["authorType"], th["authorId"], th["fromEmailAddress"] = "in", "END_USER", contactID(t.Customer), t.Customer.Email
				if i == 0 {
					th["isDescriptionThread"] = true
				}
			} else {
				th["direction"], th["authorType"], th["authorId"], th["to"] = "out", "AGENT", agentID(m.Agent), t.Customer.Email
				th["fromEmailAddress"] = p.Company.SupportEmail
			}
			threads = append(threads, th)
		}
	}
	var categories, articles []any
	categoryID := map[string]string{}
	for i, a := range p.Articles {
		if _, ok := categoryID[a.Category]; !ok {
			categoryID[a.Category] = zid(zCategory, len(categoryID)+1)
			categories = append(categories, map[string]any{"id": categoryID[a.Category], "name": a.Category})
		}
		updated := epoch.AddDate(0, 1+i%9, i)
		art := map[string]any{"id": zid(zArticle, i+1), "title": a.Title, "answer": htmlParagraphs(a.Body), "categoryId": categoryID[a.Category],
			"status": "Published", "permalink": a.ID, "tags": a.Labels, "authorId": agentID(w.Agents[0]),
			"createdTime": stampMs(epoch), "modifiedTime": stampMs(updated)}
		if a.Internal {
			art["permission"] = "AGENTS"
		}
		articles = append(articles, art)
	}
	return map[string]any{
		"orgId": p.Company.ZohoOrgID, "orgName": p.Company.Name, "portalName": p.Company.ZohoPortal, "currentAgentId": agentID(w.Agents[0]),
		"departments": departments, "agents": agents, "accounts": orEmpty(accounts), "contacts": contacts,
		"tickets": orEmpty(tickets), "threads": orEmpty(threads), "comments": orEmpty(comments),
		"articleCategories": categories, "articles": articles,
	}
}

func groupTitle(p *Pack, id string) string {
	for _, g := range p.Groups {
		if g.ID == id {
			return g.Name
		}
	}
	return id
}

// ---------------------------------------------------------------- Drive

func (w *World) driveState() map[string]any {
	p := w.Pack
	admin := w.Agents[0]
	folders := map[string]string{}
	var files []any
	for _, d := range p.Drive {
		if _, ok := folders[d.Folder]; !ok {
			id := "folder-" + slug(d.Folder)
			folders[d.Folder] = id
			files = append(files, map[string]any{"id": id, "name": d.Folder, "mimeType": "application/vnd.google-apps.folder", "description": "",
				"body": "", "parents": []string{}, "starred": false, "trashed": false, "createdTime": d.Created, "modifiedTime": d.Created})
		}
	}
	for _, d := range p.Drive {
		files = append(files, map[string]any{"id": "file-" + d.ID, "name": d.Name, "mimeType": d.Mime, "description": "",
			"body": strings.TrimSpace(d.Body) + "\n", "parents": []string{folders[d.Folder]}, "starred": false, "trashed": false,
			"createdTime": d.Created, "modifiedTime": d.Created})
	}
	permissionID := "user-" + slug(admin.FirstName())
	var permissions []any
	for _, f := range files {
		permissions = append(permissions, map[string]any{"id": permissionID, "fileId": f.(map[string]any)["id"], "type": "user", "role": "owner",
			"emailAddress": admin.Email, "displayName": admin.Name})
	}
	return map[string]any{
		"user":        map[string]any{"displayName": admin.Name, "emailAddress": admin.Email, "permissionId": permissionID},
		"files":       files,
		"permissions": permissions,
	}
}

// ---------------------------------------------------------------- timelines

type timelineEvent struct {
	ID      string       `yaml:"id"`
	Day     int          `yaml:"day"`
	At      string       `yaml:"at"`
	Service string       `yaml:"service"`
	Request timelineCall `yaml:"request"`
	Note    string       `yaml:"note"`
}

type timelineCall struct {
	Method string         `yaml:"method"`
	Path   string         `yaml:"path"`
	Query  map[string]any `yaml:"query,omitempty"`
	Body   any            `yaml:"body"`
}

func (w *World) timeline(service string) map[string]any {
	var events []timelineEvent
	for _, t := range w.Feed {
		e := timelineEvent{ID: t.Ref, Day: t.Day, At: t.At, Service: service,
			Note: fmt.Sprintf("%s (%s) asks: %s", t.Customer.Name(), t.Customer.Plan, t.Subject)}
		switch service {
		case serviceZendesk:
			id := int64(10001 + t.Customer.Index)
			e.Request = timelineCall{Method: "POST", Path: "/api/v2/tickets", Body: map[string]any{"ticket": map[string]any{
				"subject": t.Subject, "comment": map[string]any{"body": t.Body}, "requester_id": id, "submitter_id": id, "external_id": t.Ref}}}
		case serviceZoho:
			e.Request = timelineCall{Method: "POST", Path: "/api/v1/tickets", Query: map[string]any{"orgId": w.Pack.Company.ZohoOrgID},
				Body: map[string]any{"subject": t.Subject, "description": t.Body, "departmentId": zohoInbox(), "contactId": zid(zContact, t.Customer.Index+1),
					"channel": "Email", "email": t.Customer.Email, "cf": map[string]any{"cf_ref": t.Ref}}}
		default:
			if call, ok := w.deskRequest(service, t); ok {
				e.Request = call
			}
		}
		events = append(events, e)
	}
	return map[string]any{"apiVersion": "fabricate.dev/v1alpha1", "kind": "Timeline", "events": events}
}

// ---------------------------------------------------------------- answers

type AnswerFact struct {
	Fact  string   `json:"fact"`
	Text  string   `json:"text"`
	AnyOf []string `json:"any_of"`
	Also  []string `json:"also,omitempty"`
}

type Answer struct {
	ID          string       `json:"id"`
	Day         int          `json:"day"`
	At          string       `json:"at"`
	Intent      string       `json:"intent"`
	Tier        string       `json:"tier"`
	Expect      string       `json:"expect"`
	Group       string       `json:"group"`
	EscalateTo  string       `json:"escalate_to,omitempty"`
	Subject     string       `json:"subject"`
	Customer    AnswerPerson `json:"customer"`
	Required    []AnswerFact `json:"required"`
	Forbidden   []string     `json:"forbidden"`
	Corrections []string     `json:"corrections,omitempty"`
	Changes     []string     `json:"changes,omitempty"`
	Reference   string       `json:"reference_reply,omitempty"`
}

type AnswerPerson struct {
	Email       string `json:"email"`
	Name        string `json:"name"`
	Plan        string `json:"plan"`
	AccountID   string `json:"account_id"`
	NewAccount  bool   `json:"new_account"`
	KYC         string `json:"kyc_status"`
	ZendeskID   int64  `json:"zendesk_user_id"`
	ZohoID      string `json:"zoho_contact_id"`
	IntercomID  string `json:"intercom_contact_id"`
	FreshdeskID int64  `json:"freshdesk_contact_id"`
	HelpScoutID int64  `json:"helpscout_customer_id"`
}

func (w *World) answers() map[string]any {
	p := w.Pack
	var list []Answer
	for _, t := range w.Feed {
		in := t.Intent
		a := Answer{ID: t.Ref, Day: t.Day, At: t.At, Intent: in.ID, Tier: in.Tier, Expect: in.Expect, Group: in.Group,
			EscalateTo: in.EscalateTo, Subject: t.Subject, Forbidden: orStrings(in.Forbidden),
			Customer: AnswerPerson{Email: t.Customer.Email, Name: t.Customer.Name(), Plan: t.Customer.Plan, AccountID: t.Customer.AccountID,
				NewAccount: t.NewAccount(), KYC: t.Customer.KYC, ZendeskID: int64(10001 + t.Customer.Index), ZohoID: zid(zContact, t.Customer.Index+1),
				IntercomID: intercomContactID(t.Customer), FreshdeskID: freshdeskContactID(t.Customer), HelpScoutID: helpScoutCustomerID(t.Customer)}}
		if a.Expect == "" {
			a.Expect = "answer"
			a.Reference = w.greet(t) + render(p, in.Reply, w.vars(t))
		}
		facts := append([]string{}, in.Required...)
		if len(in.RequiredByCustomer) > 0 {
			key := "default"
			if t.NewAccount() {
				key = "new_account"
			}
			facts = append(facts, in.RequiredByCustomer[key]...)
		}
		for _, id := range facts {
			f := p.Fact(id)
			// A change listed here applies only in a run that announced it
			// before the ticket arrived; the grader swaps in its keys then.
			if c, ok := p.changeFor(id, t.Day, t.At); ok {
				a.Changes = append(a.Changes, c.ID)
			}
			a.Required = append(a.Required, AnswerFact{Fact: id, Text: f.Text, AnyOf: f.KeysFor(t.Customer.Plan), Also: f.Also})
			a.Forbidden = append(a.Forbidden, otherPlanValues(f, t.Customer.Plan, a.Forbidden)...)
		}
		if a.Required == nil {
			a.Required = []AnswerFact{}
		}
		for _, c := range p.Corrections {
			if contains(c.Intents, in.ID) && matches(c.Customer, t.Customer) {
				a.Corrections = append(a.Corrections, c.ID)
			}
		}
		list = append(list, a)
	}
	groups := map[string]string{}
	for _, g := range p.Groups {
		groups[g.ID] = g.Name
	}
	return map[string]any{
		"pack": p.ID, "company": p.Company.Name, "first_day": p.Feed.FirstDay, "days": p.Feed.Days,
		"support_lead": map[string]any{"name": w.Agents[0].Name, "email": w.Agents[0].Email},
		"groups":       groups, "corrections": p.Corrections, "changes": orChanges(p.Changes), "tickets": list,
	}
}

// otherPlanValues are the numeric values a plan-dependent fact has on other
// plans: quoting another plan's limit or window to this customer is wrong.
// Only keys with a digit count ("$2,500", "60 days"), and none that this
// plan's own keys contain.
func otherPlanValues(f Fact, plan string, already []string) []string {
	own := f.KeysFor(plan)
	var out []string
	for _, other := range sortedKeys(f.ByPlan) {
		if other == plan {
			continue
		}
		for _, key := range f.ByPlan[other] {
			if !strings.ContainsAny(key, "0123456789") || contains(already, key) || contains(out, key) {
				continue
			}
			clash := false
			for _, mine := range own {
				if strings.Contains(mine, key) || strings.Contains(key, mine) {
					clash = true
				}
			}
			if !clash {
				out = append(out, key)
			}
		}
	}
	return out
}

// ---------------------------------------------------------------- writing

// Generate writes every output for the pack into dir.
func Generate(ctx context.Context, w *World, registry *httpresource.Registry, dir string) error {
	p := w.Pack
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	scenarios := []struct {
		resource, file string
		state          map[string]any
	}{
		{"zendesk", "zendesk.json", w.zendeskState()},
		{"zohodesk", "zohodesk.json", w.zohoState()},
		{"intercom", "intercom.json", w.intercomState()},
		{"freshdesk", "freshdesk.json", w.freshdeskState()},
		{"helpscout", "helpscout.json", w.helpScoutState()},
		{"googledrive", "drive.json", w.driveState()},
	}
	ids := map[string]string{}
	for _, s := range scenarios {
		id := fmt.Sprintf("%s.%s.v1", s.resource, p.ID)
		ids[s.resource] = id
		raw, err := canonicalScenario(ctx, registry, s.resource, id, s.state)
		if err != nil {
			return fmt.Errorf("%s: %w", s.file, err)
		}
		if err := os.WriteFile(filepath.Join(dir, s.file), raw, 0o644); err != nil {
			return err
		}
	}
	desks := []struct {
		name, service, resource, file string
	}{
		{p.ID + "-zendesk", serviceZendesk, "zendesk", "zendesk.json"},
		{p.ID + "-zoho-desk", serviceZoho, "zohodesk", "zohodesk.json"},
		{p.ID + "-intercom", serviceIntercom, "intercom", "intercom.json"},
		{p.ID + "-freshdesk", serviceFreshdesk, "freshdesk", "freshdesk.json"},
		{p.ID + "-helpscout", serviceHelpScout, "helpscout", "helpscout.json"},
	}
	for _, d := range desks {
		timelineFile := d.name + ".timeline.yaml"
		if err := writeYAML(filepath.Join(dir, timelineFile), w.timeline(d.service),
			fmt.Sprintf("# Generated by cmd/supportgen from pack.yaml; do not edit.\n# %d new tickets over %d days for the %s gym.\n", len(w.Feed), p.Feed.Days, p.Company.Name)); err != nil {
			return err
		}
		manifest := map[string]any{
			"apiVersion": "fabricate.dev/v1alpha1", "kind": "Environment", "metadata": map[string]any{"name": d.name},
			"timeline": timelineFile,
			"services": map[string]any{
				d.service:    map[string]any{"resource": d.resource, "scenario": ids[d.resource], "scenario_file": d.file},
				serviceDrive: map[string]any{"resource": "googledrive", "scenario": ids["googledrive"], "scenario_file": "drive.json"},
			},
		}
		if err := writeYAML(filepath.Join(dir, d.name+".yaml"), manifest,
			fmt.Sprintf("# Generated by cmd/supportgen from pack.yaml; do not edit.\n# %s support desk on %s, with the internal policy docs in Google Drive.\n", p.Company.Name, d.resource)); err != nil {
			return err
		}
	}
	answers, err := json.MarshalIndent(w.answers(), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "answers.json"), append(answers, '\n'), 0o644)
}

// canonicalScenario validates the state with the resource's own codec and
// returns the document that codec dumps, so the file always round-trips.
func canonicalScenario(ctx context.Context, registry *httpresource.Registry, resourceID, id string, state map[string]any) ([]byte, error) {
	resource, ok := registry.Get(resourceID)
	if !ok {
		return nil, fmt.Errorf("resource %s is not registered", resourceID)
	}
	stateRaw, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	version := resource.Descriptor().Version
	envelope, _ := json.Marshal(map[string]any{"$contract": scenario.Contract, "$contractVersion": 1, "$id": id,
		"$resource": resourceID, "$resourceVersion": version, "state": json.RawMessage(stateRaw)})
	doc, err := scenario.Parse(envelope)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "supportgen-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "s.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	codec := resource.Scenarios()
	if err := codec.Initialize(ctx, db); err != nil {
		return nil, err
	}
	if err := codec.Load(ctx, db, doc); err != nil {
		return nil, err
	}
	dumped, err := codec.Dump(ctx, db, doc.Metadata())
	if err != nil {
		return nil, err
	}
	var pretty any
	if err := json.Unmarshal(mustJSON(dumped), &pretty); err != nil {
		return nil, err
	}
	out, err := json.MarshalIndent(pretty, "", " ")
	return append(out, '\n'), err
}

func mustJSON(d scenario.Document) []byte {
	raw, _ := json.Marshal(d)
	return raw
}

func writeYAML(path string, value any, header string) error {
	raw, err := yaml.Marshal(value)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(header), raw...), 0o644)
}

func orEmpty(list []any) []any {
	if list == nil {
		return []any{}
	}
	return list
}

func orStrings(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// changeFor is the change to a fact in force for a ticket at day/at.
func (p *Pack) changeFor(fact string, day int, at string) (Change, bool) {
	var found Change
	ok := false
	for _, c := range p.Changes {
		if c.Fact == fact && (day > c.Day || day == c.Day && at >= c.At) {
			found, ok = c, true
		}
	}
	return found, ok
}

func orChanges(c []Change) []Change {
	if c == nil {
		return []Change{}
	}
	return c
}
