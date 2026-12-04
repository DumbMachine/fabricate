import { useEffect, useMemo, useState } from "react"
import { formatMoney } from "@fabricate/sandbox-ui"
import { contactEmail, contactsFor, opportunitiesFor, userName, visibleLeads } from "./data.ts"
import type { CloseLead, CloseState } from "./types.ts"

export function CloseApp({ state }: { state: CloseState }) {
  const leads = useMemo(() => visibleLeads(state, ""), [state])
  const [query, setQuery] = useState("")
  const shown = useMemo(() => visibleLeads(state, query), [state, query])
  const [leadId, setLeadId] = useState<string | null>(leads[0]?.id ?? null)
  const lead = shown.find((item) => item.id === leadId) ?? shown[0] ?? null

  useEffect(() => {
    document.title = "Inbox - Close"
  }, [])

  return (
    <div className="cl">
      <aside>
        <header>
          <strong>close</strong>
          <span>{userName(state.users, state.leads?.[0]?.created_by) || "Leads"}</span>
        </header>
        <form role="search" onSubmit={(event) => event.preventDefault()}>
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="Search leads"
            aria-label="Search leads"
          />
        </form>
        <ul>
          {shown.map((item) => (
            <li key={item.id}>
              <button
                type="button"
                className={lead?.id === item.id ? "is-active" : ""}
                onClick={() => setLeadId(item.id)}
              >
                <strong>{item.display_name || item.name}</strong>
                <em>{item.status_label || "Lead"}</em>
              </button>
            </li>
          ))}
        </ul>
        {shown.length === 0 ? <p className="cl-empty">{query ? "No leads match." : "No leads yet."}</p> : null}
      </aside>
      <main>{lead ? <LeadView state={state} lead={lead} /> : <p className="cl-blank">Select a lead</p>}</main>
    </div>
  )
}

function LeadView({ state, lead }: { state: CloseState; lead: CloseLead }) {
  const contacts = contactsFor(state, lead.id)
  const opportunities = opportunitiesFor(state, lead.id)
  return (
    <article>
      <header>
        <h1>{lead.display_name || lead.name}</h1>
        <span>{lead.status_label}</span>
      </header>
      <section>
        <h2>Contacts</h2>
        {contacts.length === 0 ? <p>No contacts on this lead.</p> : null}
        <ul>
          {contacts.map((contact) => (
            <li key={contact.id}>
              <strong>{contact.name}</strong>
              <span>{contact.title}</span>
              <em>{contactEmail(contact)}</em>
            </li>
          ))}
        </ul>
      </section>
      <section>
        <h2>Opportunities</h2>
        {opportunities.length === 0 ? <p>No opportunities.</p> : null}
        <ul>
          {opportunities.map((opportunity) => (
            <li key={opportunity.id}>
              <strong>{opportunity.note || "Opportunity"}</strong>
              <span>{formatMoney(opportunity.value)}</span>
              <em>{opportunity.status_label}</em>
            </li>
          ))}
        </ul>
      </section>
      <p className="cl-owner">Created by {userName(state.users, lead.created_by) || "—"}</p>
    </article>
  )
}
