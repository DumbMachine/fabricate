export type GmailLabel = {
  id: string
  name: string
  type?: string
}

export type GmailDraft = {
  id: string
  messageId: string
}

export type GmailMessage = {
  id: string
  threadId: string
  from: string
  to: string
  subject: string
  body: string
  labelIds: string[]
  internalDate: number
}

export type GmailState = {
  emailAddress: string
  labels?: GmailLabel[]
  drafts?: GmailDraft[]
  messages?: GmailMessage[]
}

export type Mailbox =
  | { kind: "inbox" }
  | { kind: "starred" }
  | { kind: "sent" }
  | { kind: "drafts" }
  | { kind: "spam" }
  | { kind: "trash" }
  | { kind: "label"; id: string }
