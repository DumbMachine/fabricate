import { formatTimestamp, includesQuery } from "@fabricate/sandbox-ui"
import type { SendGridMessage, SendGridSection, SendGridState } from "./types.ts"

export function recipients(message: SendGridMessage): string {
  return (message.personalizations ?? []).flatMap((item) => item.to ?? []).map((to) => to.email).filter(Boolean).join(", ")
}

export function visibleMessages(state: SendGridState, query: string): SendGridMessage[] {
  return (state.messages ?? []).filter((message) =>
    includesQuery(query, [message.subject, message.from?.email, message.status, recipients(message)]),
  )
}

export function sections(state: SendGridState): SendGridSection[] {
  const items: SendGridSection[] = ["activity"]
  if ((state.bounces?.length ?? 0) + (state.blocks?.length ?? 0) + (state.spam_reports?.length ?? 0) + (state.global_unsubscribes?.length ?? 0) > 0) {
    items.push("suppressions")
  }
  if ((state.templates?.length ?? 0) > 0) items.push("templates")
  if ((state.contacts?.length ?? 0) > 0 || (state.lists?.length ?? 0) > 0) items.push("contacts")
  return items
}

export function when(value: string | undefined): string {
  return value ? formatTimestamp(value) : ""
}

export function unix(value: number | undefined): string {
  return value ? formatTimestamp(new Date(value * 1000).toISOString()) : ""
}
