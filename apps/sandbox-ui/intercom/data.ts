import { formatTimestamp, includesQuery } from "@fabricate/sandbox-ui"
import type { IntercomConversation, IntercomPart, IntercomState } from "./types.ts"

export function when(value: number | undefined): string {
  if (!value) return ""
  return formatTimestamp(new Date(value * 1000).toISOString())
}

export function contactName(state: IntercomState, id: string | undefined): string {
  return state.contacts?.find((contact) => contact.id === id)?.name || "Unknown"
}

export function authorName(state: IntercomState, part: IntercomPart): string {
  if (part.authorType === "admin") {
    return state.admins?.find((admin) => admin.id === part.authorId)?.name || "Teammate"
  }
  return contactName(state, part.authorId)
}

export function tagNames(state: IntercomState, ids: string[] | undefined): string[] {
  return (ids ?? []).map((id) => state.tags?.find((tag) => tag.id === id)?.name || id)
}

export function visibleConversations(state: IntercomState, query: string): IntercomConversation[] {
  return [...(state.conversations ?? [])]
    .filter((conversation) =>
      includesQuery(query, [
        conversation.title,
        conversation.state,
        contactName(state, conversation.contactId),
        ...tagNames(state, conversation.tagIds),
        ...(state.parts ?? [])
          .filter((part) => part.conversationId === conversation.id)
          .map((part) => part.body),
      ]),
    )
    .sort((left, right) => (right.updatedAt ?? 0) - (left.updatedAt ?? 0))
}

export function partsFor(state: IntercomState, conversationId: string): IntercomPart[] {
  return (state.parts ?? [])
    .filter((part) => part.conversationId === conversationId)
    .sort((left, right) => (left.createdAt ?? 0) - (right.createdAt ?? 0))
}

export function currentAdmin(state: IntercomState): string {
  return state.admins?.find((admin) => admin.id === state.currentAdminId)?.name || "Inbox"
}
