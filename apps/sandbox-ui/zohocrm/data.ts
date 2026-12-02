import { includesQuery, personName } from "@fabricate/sandbox-ui"
import type {
  CrmAccount,
  CrmContact,
  CrmDeal,
  CrmLead,
  CrmNote,
  CrmState,
  CrmTask,
  CrmUser,
} from "./types.ts"

export const dealStages = [
  "Qualification",
  "Needs Analysis",
  "Value Proposition",
  "Identify Decision Makers",
  "Proposal/Price Quote",
  "Negotiation/Review",
  "Closed Won",
  "Closed Lost",
] as const

export type CrmIndex = {
  state: CrmState
  currency: string
  currentUser: () => CrmUser | undefined
  user: (id?: string) => CrmUser | undefined
  lead: (id?: string) => CrmLead | undefined
  account: (id?: string) => CrmAccount | undefined
  contact: (id?: string) => CrmContact | undefined
  deal: (id?: string) => CrmDeal | undefined
  task: (id?: string) => CrmTask | undefined
  userName: (id?: string) => string
  leadName: (lead?: CrmLead) => string
  contactName: (id?: string) => string
  accountName: (id?: string) => string
  dealName: (id?: string) => string
  relatedName: (module?: string, id?: string) => string
}

export function indexCrm(state: CrmState): CrmIndex {
  const users = mapBy(state.users)
  const leads = mapBy(state.leads)
  const accounts = mapBy(state.accounts)
  const contacts = mapBy(state.contacts)
  const deals = mapBy(state.deals)
  const tasks = mapBy(state.tasks)
  const userName = (id?: string) => {
    const user = id ? users.get(id) : undefined
    return personName(user?.firstName, user?.lastName, "Unassigned")
  }
  const leadName = (lead?: CrmLead) => personName(lead?.firstName, lead?.lastName, lead?.company || "—")
  const contactName = (id?: string) => {
    const contact = id ? contacts.get(id) : undefined
    return personName(contact?.firstName, contact?.lastName)
  }
  const accountName = (id?: string) => (id ? accounts.get(id)?.name : undefined) || "—"
  const dealName = (id?: string) => (id ? deals.get(id)?.name : undefined) || "—"
  return {
    state,
    currency: state.currency || "USD",
    currentUser: () => (state.currentUserId ? users.get(state.currentUserId) : undefined),
    user: (id) => (id ? users.get(id) : undefined),
    lead: (id) => (id ? leads.get(id) : undefined),
    account: (id) => (id ? accounts.get(id) : undefined),
    contact: (id) => (id ? contacts.get(id) : undefined),
    deal: (id) => (id ? deals.get(id) : undefined),
    task: (id) => (id ? tasks.get(id) : undefined),
    userName,
    leadName,
    contactName,
    accountName,
    dealName,
    relatedName: (module, id) => {
      switch ((module ?? "").toLowerCase()) {
        case "leads":
          return leadName(id ? leads.get(id) : undefined)
        case "contacts":
          return contactName(id)
        case "accounts":
          return accountName(id)
        case "deals":
          return dealName(id)
        case "tasks":
          return (id ? tasks.get(id)?.subject : undefined) || "—"
        default:
          return "—"
      }
    },
  }
}

export function visibleLeads(index: CrmIndex, query: string): CrmLead[] {
  return (index.state.leads ?? [])
    .filter((lead) =>
      includesQuery(query, [
        index.leadName(lead),
        lead.company,
        lead.email,
        lead.phone,
        lead.status,
        lead.source,
        index.userName(lead.ownerId),
      ]),
    )
    .sort((left, right) => index.leadName(left).localeCompare(index.leadName(right)))
}

export function visibleContacts(index: CrmIndex, query: string): CrmContact[] {
  return (index.state.contacts ?? [])
    .filter((contact) =>
      includesQuery(query, [
        personName(contact.firstName, contact.lastName, ""),
        contact.email,
        contact.phone,
        contact.title,
        index.accountName(contact.accountId),
        index.userName(contact.ownerId),
      ]),
    )
    .sort((left, right) =>
      personName(left.firstName, left.lastName, "").localeCompare(personName(right.firstName, right.lastName, "")),
    )
}

export function visibleAccounts(index: CrmIndex, query: string): CrmAccount[] {
  return (index.state.accounts ?? [])
    .filter((account) =>
      includesQuery(query, [account.name, account.website, account.industry, account.phone, account.billingCity]),
    )
    .sort((left, right) => (left.name ?? "").localeCompare(right.name ?? ""))
}

export function visibleDeals(index: CrmIndex, query: string): CrmDeal[] {
  return (index.state.deals ?? [])
    .filter((deal) =>
      includesQuery(query, [
        deal.name,
        deal.stage,
        index.accountName(deal.accountId),
        index.contactName(deal.contactId),
        index.userName(deal.ownerId),
      ]),
    )
    .sort((left, right) => (left.name ?? "").localeCompare(right.name ?? ""))
}

export function visibleTasks(index: CrmIndex, query: string): CrmTask[] {
  return (index.state.tasks ?? [])
    .filter((task) =>
      includesQuery(query, [
        task.subject,
        task.status,
        task.priority,
        task.dueDate,
        index.userName(task.ownerId),
        index.relatedName(task.relatedModule, task.relatedId),
      ]),
    )
    .sort((left, right) => (left.dueDate ?? "9999").localeCompare(right.dueDate ?? "9999"))
}

export function stageColumns(deals: CrmDeal[]): { stage: string; deals: CrmDeal[] }[] {
  const extras = [...new Set(deals.map((deal) => deal.stage || "No stage"))].filter(
    (stage) => !dealStages.includes(stage as (typeof dealStages)[number]),
  )
  const stages = [...dealStages, ...extras.sort((left, right) => left.localeCompare(right))]
  return stages.map((stage) => ({
    stage,
    deals: deals.filter((deal) => (deal.stage || "No stage") === stage),
  }))
}

export function openDeals(index: CrmIndex): CrmDeal[] {
  return (index.state.deals ?? []).filter((deal) => !isClosedStage(deal.stage))
}

export function isClosedStage(stage: string | undefined): boolean {
  const value = (stage ?? "").toLowerCase()
  return value === "closed won" || value === "closed lost"
}

export function notesFor(index: CrmIndex, module: string, id: string): CrmNote[] {
  return (index.state.notes ?? []).filter(
    (note) => (note.parentModule ?? "").toLowerCase() === module.toLowerCase() && note.parentId === id,
  )
}

export function tasksFor(index: CrmIndex, module: string, id: string): CrmTask[] {
  return (index.state.tasks ?? []).filter(
    (task) => (task.relatedModule ?? "").toLowerCase() === module.toLowerCase() && task.relatedId === id,
  )
}

export function dealsForAccount(index: CrmIndex, accountId: string): CrmDeal[] {
  return (index.state.deals ?? []).filter((deal) => deal.accountId === accountId)
}

export function dealsForContact(index: CrmIndex, contactId: string): CrmDeal[] {
  return (index.state.deals ?? []).filter((deal) => deal.contactId === contactId)
}

export function contactsForAccount(index: CrmIndex, accountId: string): CrmContact[] {
  return (index.state.contacts ?? []).filter((contact) => contact.accountId === accountId)
}

function mapBy<T extends { id: string }>(rows: T[] | undefined): Map<string, T> {
  return new Map((rows ?? []).map((row) => [row.id, row]))
}
