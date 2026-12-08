import { includesQuery, personName } from "@fabricate/sandbox-ui"
import type { CloseContact, CloseLead, CloseOpportunity, CloseState, CloseUser } from "./types.ts"

export function userName(users: CloseUser[] | undefined, id: string | undefined): string {
  const user = users?.find((item) => item.id === id)
  if (!user) return ""
  return personName(user.first_name, user.last_name, user.email || "")
}

export function contactEmail(contact: CloseContact): string {
  return contact.emails?.[0]?.email || ""
}

export function visibleLeads(state: CloseState, query: string): CloseLead[] {
  return (state.leads ?? []).filter((lead) => {
    const contacts = (state.contacts ?? []).filter((contact) => contact.lead_id === lead.id)
    const opportunities = (state.opportunities ?? []).filter((opportunity) => opportunity.lead_id === lead.id)
    return includesQuery(query, [
      lead.name,
      lead.display_name,
      lead.status_label,
      ...contacts.flatMap((contact) => [contact.name, contact.title, contactEmail(contact)]),
      ...opportunities.map((opportunity) => opportunity.note),
    ])
  })
}

export function contactsFor(state: CloseState, leadId: string): CloseContact[] {
  return (state.contacts ?? []).filter((contact) => contact.lead_id === leadId)
}

export function opportunitiesFor(state: CloseState, leadId: string): CloseOpportunity[] {
  return (state.opportunities ?? []).filter((opportunity) => opportunity.lead_id === leadId)
}
