import { includesQuery, personName } from "@fabricate/sandbox-ui"
import type {
  DeskAccount,
  DeskAgent,
  DeskArticle,
  DeskCategory,
  DeskComment,
  DeskContact,
  DeskDepartment,
  DeskState,
  DeskThread,
  DeskTicket,
} from "./types.ts"

export type TicketFilter =
  | { kind: "all" }
  | { kind: "open" }
  | { kind: "unassigned" }
  | { kind: "high" }
  | { kind: "mine" }
  | { kind: "closed" }
  | { kind: "department"; id: string }

export type ArticleFilter = "all" | "published" | "draft"

export type DeskIndex = {
  state: DeskState
  currentAgent: () => DeskAgent | undefined
  agent: (id?: string) => DeskAgent | undefined
  contact: (id?: string) => DeskContact | undefined
  account: (id?: string) => DeskAccount | undefined
  department: (id?: string) => DeskDepartment | undefined
  category: (id?: string) => DeskCategory | undefined
  agentName: (id?: string) => string
  contactName: (id?: string) => string
  accountName: (id?: string) => string
  departmentName: (id?: string) => string
  categoryName: (id?: string) => string
}

export function indexDesk(state: DeskState): DeskIndex {
  const agents = mapBy(state.agents)
  const contacts = mapBy(state.contacts)
  const accounts = mapBy(state.accounts)
  const departments = mapBy(state.departments)
  const categories = mapBy(state.articleCategories)
  const agentName = (id?: string) => {
    const agent = id ? agents.get(id) : undefined
    return personName(agent?.firstName, agent?.lastName, "Unassigned")
  }
  return {
    state,
    currentAgent: () => (state.currentAgentId ? agents.get(state.currentAgentId) : undefined),
    agent: (id) => (id ? agents.get(id) : undefined),
    contact: (id) => (id ? contacts.get(id) : undefined),
    account: (id) => (id ? accounts.get(id) : undefined),
    department: (id) => (id ? departments.get(id) : undefined),
    category: (id) => (id ? categories.get(id) : undefined),
    agentName,
    contactName: (id) => {
      const contact = id ? contacts.get(id) : undefined
      return personName(contact?.firstName, contact?.lastName)
    },
    accountName: (id) => (id ? accounts.get(id)?.accountName : undefined) || "—",
    departmentName: (id) => (id ? departments.get(id)?.name : undefined) || "—",
    categoryName: (id) => (id ? categories.get(id)?.name : undefined) || "—",
  }
}

export function ticketViewLabel(filter: TicketFilter, index: DeskIndex): string {
  switch (filter.kind) {
    case "all":
      return "All Tickets"
    case "open":
      return "Open Tickets"
    case "unassigned":
      return "Unassigned"
    case "high":
      return "High Priority"
    case "mine":
      return "My Open Tickets"
    case "closed":
      return "Closed Tickets"
    case "department":
      return index.departmentName(filter.id)
    default: {
      const neverFilter: never = filter
      return neverFilter
    }
  }
}

export function visibleTickets(index: DeskIndex, filter: TicketFilter, query: string): DeskTicket[] {
  const current = index.currentAgent()?.id
  return (index.state.tickets ?? [])
    .filter((ticket) => matchesTicket(ticket, filter, current))
    .filter((ticket) =>
      includesQuery(query, [
        ticket.subject,
        ticket.ticketNumber,
        ticket.email,
        ticket.status,
        ticket.priority,
        ticket.channel,
        ticket.category,
        index.contactName(ticket.contactId),
        index.accountName(ticket.accountId),
        index.agentName(ticket.assigneeId),
      ]),
    )
    .sort((left, right) => stamp(right).localeCompare(stamp(left)))
}

export function visibleContacts(index: DeskIndex, query: string): DeskContact[] {
  return (index.state.contacts ?? [])
    .filter((contact) =>
      includesQuery(query, [
        personName(contact.firstName, contact.lastName, ""),
        contact.email,
        contact.phone,
        index.accountName(contact.accountId),
      ]),
    )
    .sort((left, right) =>
      personName(left.firstName, left.lastName, "").localeCompare(personName(right.firstName, right.lastName, "")),
    )
}

export function visibleAccounts(index: DeskIndex, query: string): DeskAccount[] {
  return (index.state.accounts ?? [])
    .filter((account) => includesQuery(query, [account.accountName, account.website, account.industry]))
    .sort((left, right) => (left.accountName ?? "").localeCompare(right.accountName ?? ""))
}

export function visibleArticles(index: DeskIndex, filter: ArticleFilter, query: string): DeskArticle[] {
  return (index.state.articles ?? [])
    .filter((article) => matchesArticle(article, filter))
    .filter((article) =>
      includesQuery(query, [article.title, article.summary, article.status, index.categoryName(article.categoryId)]),
    )
    .sort((left, right) => (left.title ?? "").localeCompare(right.title ?? ""))
}

export function ticketsForContact(index: DeskIndex, contactId: string): DeskTicket[] {
  return (index.state.tickets ?? [])
    .filter((ticket) => ticket.contactId === contactId)
    .sort((left, right) => stamp(right).localeCompare(stamp(left)))
}

export function ticketsForAccount(index: DeskIndex, accountId: string): DeskTicket[] {
  return (index.state.tickets ?? [])
    .filter((ticket) => ticket.accountId === accountId)
    .sort((left, right) => stamp(right).localeCompare(stamp(left)))
}

export function contactsForAccount(index: DeskIndex, accountId: string): DeskContact[] {
  return (index.state.contacts ?? []).filter((contact) => contact.accountId === accountId)
}

export type TimelineEntry =
  | { kind: "thread"; at: string; thread: DeskThread }
  | { kind: "comment"; at: string; comment: DeskComment }

export function ticketTimeline(index: DeskIndex, ticketId: string): TimelineEntry[] {
  const entries: TimelineEntry[] = []
  for (const thread of index.state.threads ?? []) {
    if (thread.ticketId === ticketId) {
      entries.push({ kind: "thread", at: thread.createdTime ?? "", thread })
    }
  }
  for (const comment of index.state.comments ?? []) {
    if (comment.ticketId === ticketId) {
      entries.push({ kind: "comment", at: comment.commentedTime ?? "", comment })
    }
  }
  return entries.sort((left, right) => left.at.localeCompare(right.at))
}

export function threadAuthor(index: DeskIndex, thread: DeskThread): string {
  if ((thread.authorType ?? "").toUpperCase() === "END_USER") {
    const name = index.contactName(thread.authorId)
    return name === "—" ? thread.fromEmailAddress || "Customer" : name
  }
  const name = index.agentName(thread.authorId)
  return name === "Unassigned" ? "Agent" : name
}

export function isClosed(ticket: DeskTicket): boolean {
  return (ticket.status ?? "").toLowerCase() === "closed"
}

function matchesTicket(ticket: DeskTicket, filter: TicketFilter, current: string | undefined): boolean {
  const closed = isClosed(ticket)
  switch (filter.kind) {
    case "all":
      return true
    case "open":
      return !closed
    case "closed":
      return closed
    case "unassigned":
      return !ticket.assigneeId && !closed
    case "high":
      return (ticket.priority ?? "").toLowerCase() === "high" && !closed
    case "mine":
      return !!current && ticket.assigneeId === current && !closed
    case "department":
      return ticket.departmentId === filter.id
    default: {
      const neverFilter: never = filter
      return neverFilter
    }
  }
}

function matchesArticle(article: DeskArticle, filter: ArticleFilter): boolean {
  const status = (article.status ?? "").toLowerCase()
  switch (filter) {
    case "all":
      return true
    case "published":
      return status === "published"
    case "draft":
      return status === "draft"
    default: {
      const neverFilter: never = filter
      return neverFilter
    }
  }
}

function stamp(ticket: DeskTicket): string {
  return ticket.modifiedTime ?? ticket.createdTime ?? ""
}

function mapBy<T extends { id: string }>(rows: T[] | undefined): Map<string, T> {
  return new Map((rows ?? []).map((row) => [row.id, row]))
}
