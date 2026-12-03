export type IntercomAdmin = { id: string; name?: string; email?: string }
export type IntercomContact = {
  id: string
  name?: string
  email?: string
  role?: string
  createdAt?: number
}
export type IntercomConversation = {
  id: string
  title?: string
  state?: string
  contactId?: string
  createdAt?: number
  updatedAt?: number
  tagIds?: string[]
}
export type IntercomPart = {
  id: string
  conversationId?: string
  authorType?: string
  authorId?: string
  body?: string
  createdAt?: number
}
export type IntercomTag = { id: string; name?: string }
export type IntercomArticle = {
  id: string
  title?: string
  description?: string
  body?: string
  state?: string
  parentId?: string
}
export type IntercomState = {
  currentAdminId?: string
  admins?: IntercomAdmin[]
  contacts?: IntercomContact[]
  conversations?: IntercomConversation[]
  parts?: IntercomPart[]
  tags?: IntercomTag[]
  articles?: IntercomArticle[]
}

export type IntercomSection = "inbox" | "contacts" | "articles"
