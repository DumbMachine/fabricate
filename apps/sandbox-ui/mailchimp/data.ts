import { includesQuery } from "@fabricate/sandbox-ui"
import type { MailchimpMember, MailchimpState } from "./types.ts"

export function memberName(member: MailchimpMember): string {
  const name = [member.merge_fields?.FNAME, member.merge_fields?.LNAME].filter(Boolean).join(" ")
  return name || member.email_address || "Contact"
}

export function listName(state: MailchimpState, id: string | undefined): string {
  return state.lists?.find((list) => list.id === id)?.name || "Audience"
}

export function visibleMembers(state: MailchimpState, query: string): MailchimpMember[] {
  return (state.members ?? []).filter((member) =>
    includesQuery(query, [memberName(member), member.email_address, member.status, listName(state, member.list_id)]),
  )
}
