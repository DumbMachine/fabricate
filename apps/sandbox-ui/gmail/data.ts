import { includesQuery } from "@fabricate/sandbox-ui"
import type { GmailLabel, GmailMessage, GmailState, Mailbox } from "./types.ts"

const systemLabels = new Set([
  "INBOX",
  "UNREAD",
  "STARRED",
  "IMPORTANT",
  "SENT",
  "DRAFT",
  "SPAM",
  "TRASH",
  "CATEGORY_PERSONAL",
  "CATEGORY_SOCIAL",
  "CATEGORY_PROMOTIONS",
  "CATEGORY_UPDATES",
  "CATEGORY_FORUMS",
])

export type MailThread = {
  id: string
  messages: GmailMessage[]
  subject: string
  unread: boolean
  starred: boolean
  labelIds: string[]
}

export function parseAddress(value: string): { name: string; email: string } {
  const match = /^(.*)<([^>]+)>\s*$/.exec(value.trim())
  if (!match) {
    const email = value.trim()
    const local = email.split("@")[0] ?? email
    return { name: local || email, email }
  }
  const email = match[2].trim()
  const name = match[1].trim().replace(/^"|"$/g, "")
  return { name: name || email, email }
}

export function personLabel(value: string, me: string): string {
  const parsed = parseAddress(value)
  if (parsed.email.toLowerCase() === me.trim().toLowerCase()) return "me"
  return parsed.name
}

export function mailThreads(state: GmailState): MailThread[] {
  const groups = new Map<string, GmailMessage[]>()
  for (const message of state.messages ?? []) {
    const list = groups.get(message.threadId) ?? []
    list.push(message)
    groups.set(message.threadId, list)
  }
  const threads: MailThread[] = []
  for (const [id, messages] of groups) {
    messages.sort((left, right) => left.internalDate - right.internalDate || left.id.localeCompare(right.id))
    const labelIds = [...new Set(messages.flatMap((message) => message.labelIds ?? []))]
    const subject = messages.find((message) => message.subject.trim() !== "")?.subject ?? "(no subject)"
    threads.push({
      id,
      messages,
      subject,
      unread: messages.some((message) => (message.labelIds ?? []).includes("UNREAD")),
      starred: messages.some((message) => (message.labelIds ?? []).includes("STARRED")),
      labelIds,
    })
  }
  threads.sort((left, right) => latest(right).internalDate - latest(left).internalDate)
  return threads
}

export function visibleThreads(state: GmailState, mailbox: Mailbox, query: string): MailThread[] {
  const draftIds = new Set((state.drafts ?? []).map((draft) => draft.messageId))
  return mailThreads(state).filter((thread) => {
    if (!thread.messages.some((message) => messageMatches(message, mailbox, draftIds))) return false
    return includesQuery(query, [
      thread.subject,
      ...thread.messages.flatMap((message) => [message.from, message.to, message.subject, message.body]),
    ])
  })
}

export function previewMessage(thread: MailThread, mailbox: Mailbox, state: GmailState): GmailMessage {
  const draftIds = new Set((state.drafts ?? []).map((draft) => draft.messageId))
  const matching = thread.messages.filter((message) => messageMatches(message, mailbox, draftIds))
  const pool = matching.length > 0 ? matching : thread.messages
  return pool[pool.length - 1] ?? thread.messages[0]
}

export function participants(thread: MailThread, me: string): string {
  const names: string[] = []
  for (const message of thread.messages) {
    const name = personLabel(message.from, me)
    if (!names.includes(name)) names.push(name)
  }
  return names.join(", ") || "me"
}

export function userLabels(state: GmailState, ids: string[]): GmailLabel[] {
  const byId = new Map((state.labels ?? []).map((label) => [label.id, label]))
  return ids
    .filter((id) => !systemLabels.has(id))
    .map((id) => byId.get(id) ?? { id, name: id })
}

export function mailboxTitle(mailbox: Mailbox, state: GmailState): string {
  switch (mailbox.kind) {
    case "inbox":
      return "Inbox"
    case "starred":
      return "Starred"
    case "sent":
      return "Sent"
    case "drafts":
      return "Drafts"
    case "spam":
      return "Spam"
    case "trash":
      return "Trash"
    case "label":
      return (state.labels ?? []).find((label) => label.id === mailbox.id)?.name ?? mailbox.id
    default: {
      const neverMailbox: never = mailbox
      return neverMailbox
    }
  }
}

export function snippet(body: string): string {
  const line = body.replace(/\s+/g, " ").trim()
  if (line.length <= 90) return line
  return `${line.slice(0, 90).trimEnd()}…`
}

const listDate = new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric", timeZone: "UTC" })
const openDate = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
  year: "numeric",
  hour: "numeric",
  minute: "2-digit",
  timeZone: "UTC",
})

export function formatMailListDate(value: number): string {
  if (!Number.isFinite(value)) return ""
  return listDate.format(new Date(value))
}

export function formatMailTime(value: number): string {
  if (!Number.isFinite(value)) return ""
  return openDate.format(new Date(value))
}

function latest(thread: MailThread): GmailMessage {
  return thread.messages[thread.messages.length - 1]
}

function messageMatches(message: GmailMessage, mailbox: Mailbox, draftIds: Set<string>): boolean {
  const labels = new Set(message.labelIds ?? [])
  const has = (id: string) => labels.has(id)
  switch (mailbox.kind) {
    case "inbox":
      return has("INBOX") && !has("TRASH") && !has("SPAM")
    case "starred":
      return has("STARRED") && !has("TRASH")
    case "sent":
      return has("SENT") && !has("TRASH") && !has("SPAM")
    case "drafts":
      return (has("DRAFT") || draftIds.has(message.id)) && !has("TRASH")
    case "spam":
      return has("SPAM")
    case "trash":
      return has("TRASH")
    case "label":
      return has(mailbox.id) && !has("TRASH") && !has("SPAM")
    default: {
      const neverMailbox: never = mailbox
      return neverMailbox
    }
  }
}
