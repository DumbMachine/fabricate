import { includesQuery } from "@fabricate/sandbox-ui"
import type { HubSpotModule, HubSpotRecord, HubSpotState } from "./types.ts"

const stageLabels: Record<string, string> = {
  appointmentscheduled: "Appointment scheduled",
  qualifiedtobuy: "Qualified to buy",
  presentationscheduled: "Presentation scheduled",
  decisionmakerboughtin: "Decision maker bought-in",
  contractsent: "Contract sent",
  closedwon: "Closed won",
  closedlost: "Closed lost",
}

const stageOrder = Object.keys(stageLabels)

export function text(record: HubSpotRecord | undefined, key: string): string {
  const value = record?.properties?.[key]
  if (value === undefined || value === null) return ""
  return String(value)
}

export function records(state: HubSpotState, module: HubSpotModule): HubSpotRecord[] {
  switch (module) {
    case "contacts":
      return state.contacts ?? []
    case "companies":
      return state.companies ?? []
    case "deals":
      return state.deals ?? []
    case "tickets":
      return state.tickets ?? []
    case "notes":
      return state.notes ?? []
    case "tasks":
      return state.tasks ?? []
    case "meetings":
      return state.meetings ?? []
    case "calls":
      return state.calls ?? []
    case "emails":
      return state.emails ?? []
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

export function moduleLabel(module: HubSpotModule): string {
  switch (module) {
    case "contacts":
      return "Contacts"
    case "companies":
      return "Companies"
    case "deals":
      return "Deals"
    case "tickets":
      return "Tickets"
    case "notes":
      return "Notes"
    case "tasks":
      return "Tasks"
    case "meetings":
      return "Meetings"
    case "calls":
      return "Calls"
    case "emails":
      return "Emails"
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

export function recordTitle(module: HubSpotModule, record: HubSpotRecord): string {
  switch (module) {
    case "contacts":
      return [text(record, "firstname"), text(record, "lastname")].filter(Boolean).join(" ") || text(record, "email") || record.id
    case "companies":
      return text(record, "name") || text(record, "domain") || record.id
    case "deals":
      return text(record, "dealname") || record.id
    case "tickets":
      return text(record, "subject") || record.id
    case "notes":
      return text(record, "hs_note_body") || text(record, "body") || "Note"
    case "tasks":
      return text(record, "hs_task_subject") || text(record, "subject") || "Task"
    case "meetings":
      return text(record, "hs_meeting_title") || text(record, "title") || "Meeting"
    case "calls":
      return text(record, "hs_call_title") || text(record, "title") || "Call"
    case "emails":
      return text(record, "hs_email_subject") || text(record, "subject") || "Email"
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

export function visibleRecords(state: HubSpotState, module: HubSpotModule, query: string): HubSpotRecord[] {
  return records(state, module).filter((record) =>
    includesQuery(query, [recordTitle(module, record), ...Object.values(record.properties ?? {}).map((value) => (value == null ? "" : String(value)))]),
  )
}

export function stageLabel(stage: string): string {
  return stageLabels[stage] ?? stage
}

export function dealStages(deals: HubSpotRecord[]): string[] {
  const present = new Set(deals.map((deal) => text(deal, "dealstage") || "unspecified"))
  const ordered = stageOrder.filter((stage) => present.has(stage))
  const extra = [...present].filter((stage) => !stageOrder.includes(stage)).sort()
  return ordered.length + extra.length > 0 ? [...ordered, ...extra] : ["appointmentscheduled"]
}

export function linkedNames(state: HubSpotState, module: HubSpotModule, id: string, target: HubSpotModule): string[] {
  const ids = new Set<string>()
  for (const link of state.associations ?? []) {
    if (link.fromType === module && link.fromId === id && link.toType === target) ids.add(link.toId)
    if (link.toType === module && link.toId === id && link.fromType === target) ids.add(link.fromId)
  }
  return records(state, target)
    .filter((record) => ids.has(record.id))
    .map((record) => recordTitle(target, record))
}

export const primaryModules: HubSpotModule[] = ["contacts", "companies", "deals", "tickets"]

export const activityModules: HubSpotModule[] = ["notes", "tasks", "meetings", "calls", "emails"]
