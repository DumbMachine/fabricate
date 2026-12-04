import { formatTimestamp, includesQuery } from "@fabricate/sandbox-ui"
import type { MailgunEvent, MailgunMessage, MailgunState } from "./types.ts"

export function eventTime(event: MailgunEvent): string {
  if (!event.timestamp) return ""
  return formatTimestamp(new Date(event.timestamp * 1000).toISOString())
}

export function visibleEvents(state: MailgunState, query: string): MailgunEvent[] {
  return [...(state.events ?? [])]
    .filter((event) =>
      includesQuery(query, [event.event, event.recipient, event.domain, event.message?.headers?.subject]),
    )
    .sort((left, right) => (right.timestamp ?? 0) - (left.timestamp ?? 0))
}

export function visibleMessages(state: MailgunState, query: string): MailgunMessage[] {
  return (state.messages ?? []).filter((message) =>
    includesQuery(query, [message.subject, message.from, message.to, message.domain, message.text]),
  )
}
