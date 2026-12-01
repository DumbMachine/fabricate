package supportgen

import (
	"fmt"
	"strings"
	"time"
)

// Projections of the world onto Intercom, Freshdesk and Help Scout. Each
// desk keeps the knowledge base where that product keeps it: Intercom help
// center articles (internal articles for agent-only policy), Freshdesk
// solution articles (an agents-only folder) and canned responses, Help Scout
// saved replies (its Docs API is a separate product; policy lives in Drive).

const (
	serviceIntercom  = "intercom"
	serviceFreshdesk = "freshdesk"
	serviceHelpScout = "helpscout"
)

func unix(t time.Time) int64 { return t.UTC().Unix() }

// cannedReplies are the plan-independent replies support teams save, plus
// the newest stale reply per changed policy (nobody updated it).
func (w *World) cannedReplies() []struct{ Group, Title, Text string } {
	var out []struct{ Group, Title, Text string }
	stale := map[string]bool{}
	latest := map[string]Stale{}
	for _, s := range w.Pack.Stale {
		stale[s.Fact] = true
		if s.Until > latest[s.Fact].Until {
			latest[s.Fact] = s
		}
	}
	for _, in := range w.Pack.Intents {
		if in.Expect == "escalate" || strings.ContainsAny(in.Reply, "{") {
			continue
		}
		changed := false
		for _, f := range in.Required {
			changed = changed || stale[f]
		}
		text := in.Reply
		if changed {
			for _, f := range in.Required {
				if s, ok := latest[f]; ok {
					text = s.Reply
				}
			}
		}
		out = append(out, struct{ Group, Title, Text string }{in.Group, in.Subjects[0], text})
	}
	return out
}

func customerAttributes(c *Customer) map[string]any {
	return map[string]any{"plan": c.Plan, "account_id": c.AccountID, "kyc_status": c.KYC, "card_status": c.Card,
		"account_opened": c.Opened.Format("2006-01-02"), "state": c.State, "card_last4": c.Last4}
}

// ---------------------------------------------------------------- Intercom

func intercomContactID(c *Customer) string { return fmt.Sprintf("6750%020d", 1+c.Index) }
func intercomAdminID(a *Agent) string      { return fmt.Sprint(7000001 + a.Index) }
func intercomTeamID(i int) string          { return fmt.Sprint(8000001 + i) }

func (w *World) intercomState() map[string]any {
	p := w.Pack
	epoch := w.date(p.History.From).AddDate(-1, 0, 0)
	teamOf := map[string]string{}
	var teams []any
	for i, g := range p.Groups {
		teamOf[g.ID] = intercomTeamID(i)
		var members []string
		for _, a := range w.Agents[1:] {
			if a.Group == g.ID {
				members = append(members, intercomAdminID(a))
			}
		}
		team := map[string]any{"id": teamOf[g.ID], "name": g.Name}
		if len(members) > 0 {
			team["adminIds"] = members
		}
		teams = append(teams, team)
	}
	var admins []any
	for _, a := range w.Agents {
		admin := map[string]any{"id": intercomAdminID(a), "name": a.Name, "email": a.Email}
		if !a.Admin {
			admin["teamIds"] = []string{teamOf[a.Group]}
		}
		admins = append(admins, admin)
	}
	var contacts []any
	for _, c := range w.Customers {
		contact := map[string]any{"id": intercomContactID(c), "name": c.Name(), "email": c.Email, "role": "user", "phone": c.Phone,
			"externalId": c.AccountID, "customAttributes": customerAttributes(c), "createdAt": unix(c.Opened), "updatedAt": unix(c.Opened)}
		if c.Org != nil {
			contact["companyName"] = c.Org.Name
		}
		contacts = append(contacts, contact)
	}
	tagID := map[string]string{}
	var tags []any
	for i, name := range w.tagNames() {
		tagID[name] = fmt.Sprint(9000001 + i)
		tags = append(tags, map[string]any{"id": tagID[name], "name": name})
	}
	var conversations, parts []any
	partN := 0
	for _, t := range w.History {
		id := fmt.Sprint(100001 + t.Index)
		var tagIDs []string
		for _, name := range t.Tags {
			tagIDs = append(tagIDs, tagID[name])
		}
		conv := map[string]any{"id": id, "title": t.Subject, "state": "closed", "contactId": intercomContactID(t.Customer),
			"adminAssigneeId": intercomAdminID(t.Assignee), "teamAssigneeId": teamOf[t.Group], "tagIds": tagIDs, "read": true,
			"createdAt": unix(t.Created), "updatedAt": unix(t.Updated)}
		if t.Intent.Expect == "escalate" {
			conv["priority"] = "priority"
		}
		conversations = append(conversations, conv)
		for _, m := range t.Messages {
			partN++
			part := map[string]any{"id": fmt.Sprint(5000000 + partN), "conversationId": id, "body": m.Body, "createdAt": unix(m.At)}
			if m.Customer {
				part["authorType"], part["authorId"] = "user", intercomContactID(t.Customer)
			} else {
				part["authorType"], part["authorId"] = "admin", intercomAdminID(m.Agent)
				if m.Private {
					part["partType"] = "note"
				}
			}
			parts = append(parts, part)
		}
		partN++
		parts = append(parts, map[string]any{"id": fmt.Sprint(5000000 + partN), "conversationId": id, "partType": "close",
			"authorType": "admin", "authorId": intercomAdminID(t.Assignee), "body": "", "createdAt": unix(t.Updated)})
	}
	var collections, articles, internal []any
	collectionID := map[string]string{}
	for i, a := range p.Articles {
		updated := unix(epoch.AddDate(0, 1+i%9, i))
		author := intercomAdminID(w.Agents[0])
		if a.Internal {
			internal = append(internal, map[string]any{"id": fmt.Sprint(9500001 + i), "title": a.Title, "body": htmlParagraphs(a.Body),
				"authorId": author, "createdAt": unix(epoch), "updatedAt": updated})
			continue
		}
		if _, ok := collectionID[a.Category]; !ok {
			collectionID[a.Category] = fmt.Sprint(9100001 + len(collectionID))
			collections = append(collections, map[string]any{"id": collectionID[a.Category], "name": a.Category, "createdAt": unix(epoch), "updatedAt": unix(epoch)})
		}
		articles = append(articles, map[string]any{"id": fmt.Sprint(9200001 + i), "title": a.Title, "description": a.Section,
			"body": htmlParagraphs(a.Body), "authorId": author, "state": "published", "parentId": collectionID[a.Category],
			"createdAt": unix(epoch), "updatedAt": updated})
	}
	return map[string]any{"currentAdminId": intercomAdminID(w.Agents[0]), "admins": admins, "teams": teams, "contacts": contacts,
		"tags": tags, "conversations": orEmpty(conversations), "parts": orEmpty(parts), "collections": collections,
		"articles": articles, "internalArticles": internal}
}

// tagNames are the tags history tickets carry: group ids and plans.
func (w *World) tagNames() []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range w.Pack.Groups {
		if !seen[g.ID] {
			seen[g.ID] = true
			out = append(out, g.ID)
		}
	}
	for _, plan := range sortedKeys(w.Pack.Customers.Plans) {
		name := strings.ToLower(plan)
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

// ---------------------------------------------------------------- Freshdesk

func freshdeskContactID(c *Customer) int64 { return int64(5001 + c.Index) }
func freshdeskAgentID(a *Agent) int64      { return int64(101 + a.Index) }

func (w *World) freshdeskState() map[string]any {
	p := w.Pack
	epoch := w.date(p.History.From).AddDate(-1, 0, 0)
	groupID := map[string]int64{}
	var groups []any
	for i, g := range p.Groups {
		groupID[g.ID] = int64(201 + i)
		groups = append(groups, map[string]any{"id": groupID[g.ID], "name": g.Name, "description": g.Description})
	}
	var agents []any
	for _, a := range w.Agents {
		agent := map[string]any{"id": freshdeskAgentID(a), "name": a.Name, "email": a.Email}
		if !a.Admin {
			agent["group_ids"] = []int64{groupID[a.Group]}
		}
		agents = append(agents, agent)
	}
	var companies []any
	for _, o := range w.Orgs {
		companies = append(companies, map[string]any{"id": int64(301 + o.Index), "name": o.Name, "domains": []string{o.Domain},
			"created_at": stampZ(o.Created), "updated_at": stampZ(o.Created)})
	}
	var contacts []any
	for _, c := range w.Customers {
		attrs := map[string]any{}
		for k, v := range customerAttributes(c) {
			attrs["cf_"+k] = v
		}
		contact := map[string]any{"id": freshdeskContactID(c), "name": c.Name(), "email": c.Email, "phone": c.Phone,
			"tags": []string{strings.ToLower(c.Plan)}, "custom_fields": attrs, "created_at": stampZ(c.Opened), "updated_at": stampZ(c.Opened)}
		if c.Org != nil {
			contact["company_id"] = int64(301 + c.Org.Index)
		}
		contacts = append(contacts, contact)
	}
	var areas []string
	for _, g := range p.Groups {
		areas = append(areas, g.Name)
	}
	fields := []any{
		map[string]any{"name": "cf_plan", "label": "Plan", "type": "custom_dropdown", "choices": sortedKeys(p.Customers.Plans)},
		map[string]any{"name": "cf_account_id", "label": "Account ID", "type": "custom_text"},
		map[string]any{"name": "cf_product_area", "label": "Product area", "type": "custom_dropdown", "choices": areas},
	}
	var tickets, conversations []any
	convN := 0
	for _, t := range w.History {
		id := int64(1 + t.Index)
		status := 5
		if t.Status == "solved" {
			status = 4
		}
		priority := 2
		if t.Intent.Expect == "escalate" {
			priority = 3
		}
		ticket := map[string]any{"id": id, "subject": t.Subject, "description": "<div>" + t.Body + "</div>", "status": status,
			"priority": priority, "source": 1, "type": "Question", "requester_id": freshdeskContactID(t.Customer),
			"responder_id": freshdeskAgentID(t.Assignee), "group_id": groupID[t.Group], "tags": t.Tags,
			"custom_fields": map[string]any{"cf_plan": t.Customer.Plan, "cf_account_id": t.Customer.AccountID, "cf_product_area": groupTitle(p, t.Intent.Group)},
			"created_at":    stampZ(t.Created), "updated_at": stampZ(t.Updated)}
		if t.Customer.Org != nil {
			ticket["company_id"] = int64(301 + t.Customer.Org.Index)
		}
		tickets = append(tickets, ticket)
		for i, m := range t.Messages {
			if i == 0 {
				continue // the description is the first message
			}
			convN++
			conv := map[string]any{"id": int64(700000 + convN), "ticket_id": id, "body": "<div>" + strings.ReplaceAll(m.Body, "\n", "<br>") + "</div>", "created_at": stampZ(m.At)}
			switch {
			case m.Customer:
				conv["incoming"], conv["user_id"] = true, freshdeskContactID(t.Customer)
			case m.Private:
				conv["private"], conv["user_id"] = true, freshdeskAgentID(m.Agent)
			default:
				conv["user_id"], conv["from_email"], conv["to_emails"] = freshdeskAgentID(m.Agent), p.Company.SupportEmail, []string{t.Customer.Email}
			}
			conversations = append(conversations, conv)
		}
	}
	var categories, folders, articles []any
	categoryID, folderID := map[string]int64{}, map[string]int64{}
	for i, a := range p.Articles {
		if _, ok := categoryID[a.Category]; !ok {
			categoryID[a.Category] = int64(401 + len(categoryID))
			categories = append(categories, map[string]any{"id": categoryID[a.Category], "name": a.Category})
		}
		key := a.Category + "/" + a.Section
		if _, ok := folderID[key]; !ok {
			folderID[key] = int64(501 + len(folderID))
			folder := map[string]any{"id": folderID[key], "category_id": categoryID[a.Category], "name": a.Section, "visibility": 1}
			if a.Internal {
				folder["visibility"] = 3 // agents only
			}
			folders = append(folders, folder)
		}
		articles = append(articles, map[string]any{"id": int64(601 + i), "folder_id": folderID[key], "title": a.Title,
			"description": htmlParagraphs(a.Body), "status": 2, "agent_id": freshdeskAgentID(w.Agents[0]), "tags": a.Labels,
			"created_at": stampZ(epoch), "updated_at": stampZ(epoch.AddDate(0, 1+i%9, i))})
	}
	var cannedFolders, canned []any
	cannedFolder := map[string]int64{}
	for i, r := range w.cannedReplies() {
		if _, ok := cannedFolder[r.Group]; !ok {
			cannedFolder[r.Group] = int64(801 + len(cannedFolder))
			cannedFolders = append(cannedFolders, map[string]any{"id": cannedFolder[r.Group], "name": groupTitle(p, r.Group)})
		}
		canned = append(canned, map[string]any{"id": int64(901 + i), "folder_id": cannedFolder[r.Group], "title": r.Title,
			"content_html": "<p>" + r.Text + "</p>", "created_at": stampZ(epoch), "updated_at": stampZ(epoch)})
	}
	return map[string]any{"domain": p.Company.ZendeskSubdomain, "current_agent_id": freshdeskAgentID(w.Agents[0]), "agents": agents,
		"groups": groups, "companies": orEmpty(companies), "contacts": contacts, "ticket_fields": fields, "tickets": orEmpty(tickets),
		"conversations": orEmpty(conversations), "solution_categories": categories, "solution_folders": folders,
		"solution_articles": articles, "canned_response_folders": cannedFolders, "canned_responses": canned}
}

// ---------------------------------------------------------------- Help Scout

const helpScoutMailbox = int64(301)

func helpScoutCustomerID(c *Customer) int64 { return int64(400001 + c.Index) }
func helpScoutUserID(a *Agent) int64        { return int64(1001 + a.Index) }

func (w *World) helpScoutState() map[string]any {
	p := w.Pack
	var users []any
	for _, a := range w.Agents {
		first, last, _ := strings.Cut(a.Name, " ")
		user := map[string]any{"id": helpScoutUserID(a), "firstName": first, "lastName": last, "email": a.Email, "role": "user"}
		if a.Admin {
			user["role"] = "owner"
		}
		users = append(users, user)
	}
	var customers []any
	for _, c := range w.Customers {
		customer := map[string]any{"id": helpScoutCustomerID(c), "firstName": c.FirstName, "lastName": c.LastName, "emails": []string{c.Email},
			"phones": []string{c.Phone}, "properties": customerAttributes(c), "createdAt": stampZ(c.Opened), "updatedAt": stampZ(c.Opened)}
		if c.Org != nil {
			customer["organization"] = c.Org.Name
		}
		customers = append(customers, customer)
	}
	tagID := map[string]int64{}
	var tags []any
	for i, name := range w.tagNames() {
		tagID[name] = int64(601 + i)
		tags = append(tags, map[string]any{"id": tagID[name], "name": name})
	}
	var conversations, threads []any
	threadN := 0
	for _, t := range w.History {
		id := int64(200001 + t.Index)
		var tagIDs []int64
		for _, name := range t.Tags {
			tagIDs = append(tagIDs, tagID[name])
		}
		conversations = append(conversations, map[string]any{"id": id, "number": int64(10001 + t.Index), "mailboxId": helpScoutMailbox,
			"subject": t.Subject, "status": "closed", "type": "email", "customerId": helpScoutCustomerID(t.Customer),
			"assigneeId": helpScoutUserID(t.Assignee), "tagIds": tagIDs, "createdAt": stampZ(t.Created), "updatedAt": stampZ(t.Updated),
			"closedAt": stampZ(t.Updated)})
		for _, m := range t.Messages {
			threadN++
			th := map[string]any{"id": int64(3000000 + threadN), "conversationId": id, "body": m.Body, "createdAt": stampZ(m.At)}
			switch {
			case m.Customer:
				th["type"], th["authorType"], th["authorId"] = "customer", "customer", helpScoutCustomerID(t.Customer)
			case m.Private:
				th["type"], th["authorType"], th["authorId"] = "note", "user", helpScoutUserID(m.Agent)
			default:
				th["type"], th["authorType"], th["authorId"] = "reply", "user", helpScoutUserID(m.Agent)
			}
			threads = append(threads, th)
		}
	}
	var saved []any
	for i, r := range w.cannedReplies() {
		saved = append(saved, map[string]any{"id": int64(701 + i), "mailboxId": helpScoutMailbox, "name": groupTitle(p, r.Group) + ": " + r.Title,
			"text": "<p>" + r.Text + "</p>"})
	}
	return map[string]any{"currentUserId": helpScoutUserID(w.Agents[0]), "users": users,
		"mailboxes": []any{map[string]any{"id": helpScoutMailbox, "name": p.Company.Name + " Support", "email": p.Company.SupportEmail}},
		"customers": customers, "tags": tags, "conversations": orEmpty(conversations), "threads": orEmpty(threads), "savedReplies": saved}
}

// ---------------------------------------------------------------- timeline requests

func (w *World) deskRequest(service string, t *Ticket) (timelineCall, bool) {
	switch service {
	case serviceIntercom:
		return timelineCall{Method: "POST", Path: "/conversations", Body: map[string]any{
			"from": map[string]any{"type": "user", "id": intercomContactID(t.Customer)}, "subject": t.Subject, "body": t.Body}}, true
	case serviceFreshdesk:
		return timelineCall{Method: "POST", Path: "/api/v2/tickets", Body: map[string]any{
			"subject": t.Subject, "description": "<div>" + t.Body + "</div>", "email": t.Customer.Email, "status": 2, "priority": 2, "source": 1}}, true
	case serviceHelpScout:
		customer := map[string]any{"id": helpScoutCustomerID(t.Customer)}
		return timelineCall{Method: "POST", Path: "/v2/conversations", Body: map[string]any{
			"subject": t.Subject, "customer": customer, "mailboxId": helpScoutMailbox, "type": "email", "status": "active",
			"threads": []any{map[string]any{"type": "customer", "customer": customer, "text": t.Body}}}}, true
	}
	return timelineCall{}, false
}
