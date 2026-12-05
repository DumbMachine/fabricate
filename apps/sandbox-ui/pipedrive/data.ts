import { includesQuery } from "@fabricate/sandbox-ui"
import type { PipedriveDeal, PipedriveOrganization, PipedrivePerson, PipedriveState } from "./types.ts"

const statusOrder = ["open", "won", "lost"]

export function personEmail(person: PipedrivePerson | undefined): string {
  return person?.emails?.find((email) => email.primary)?.value || person?.emails?.[0]?.value || ""
}

export function organizationName(state: PipedriveState, id: number | undefined): string {
  if (id === undefined) return ""
  return state.organizations?.find((organization) => organization.id === id)?.name || ""
}

export function personName(state: PipedriveState, id: number | undefined): string {
  if (id === undefined) return ""
  return state.persons?.find((person) => person.id === id)?.name || ""
}

export function statusLabel(status: string): string {
  switch (status) {
    case "open":
      return "Open"
    case "won":
      return "Won"
    case "lost":
      return "Lost"
    default:
      return status
  }
}

export function dealColumns(deals: PipedriveDeal[]): string[] {
  const present = new Set(deals.map((deal) => deal.status || "open"))
  const ordered = statusOrder.filter((status) => present.has(status))
  const extra = [...present].filter((status) => !statusOrder.includes(status)).sort()
  return ordered.length + extra.length > 0 ? [...ordered, ...extra] : ["open"]
}

export function visibleDeals(state: PipedriveState, query: string): PipedriveDeal[] {
  return (state.deals ?? []).filter((deal) =>
    includesQuery(query, [deal.title, deal.invoice, deal.status, personName(state, deal.person_id), organizationName(state, deal.org_id)]),
  )
}

export function visiblePeople(state: PipedriveState, query: string): PipedrivePerson[] {
  return (state.persons ?? []).filter((person) =>
    includesQuery(query, [person.name, personEmail(person), organizationName(state, person.org_id)]),
  )
}

export function visibleOrganizations(state: PipedriveState, query: string): PipedriveOrganization[] {
  return (state.organizations ?? []).filter((organization) => includesQuery(query, [organization.name]))
}
