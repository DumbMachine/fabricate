export type DeskDepartment = {
  id: string
  name?: string
  description?: string
  createdTime?: string
}

export type DeskAgent = {
  id: string
  firstName?: string
  lastName?: string
  emailId?: string
  roleName?: string
  departmentIds?: string[]
  createdTime?: string
}

export type DeskAccount = {
  id: string
  accountName?: string
  website?: string
  industry?: string
  createdTime?: string
  modifiedTime?: string
}

export type DeskContact = {
  id: string
  firstName?: string
  lastName?: string
  email?: string
  phone?: string
  accountId?: string
  createdTime?: string
  modifiedTime?: string
}

export type DeskTicket = {
  id: string
  ticketNumber?: string
  subject?: string
  description?: string
  status?: string
  priority?: string
  channel?: string
  category?: string
  departmentId?: string
  contactId?: string
  accountId?: string
  assigneeId?: string
  email?: string
  tags?: string[]
  createdTime?: string
  modifiedTime?: string
  closedTime?: string
}

export type DeskThread = {
  id: string
  ticketId?: string
  direction?: string
  channel?: string
  authorType?: string
  authorId?: string
  fromEmailAddress?: string
  to?: string
  content?: string
  contentType?: string
  isDescriptionThread?: boolean
  createdTime?: string
}

export type DeskComment = {
  id: string
  ticketId?: string
  commenterId?: string
  content?: string
  commentedTime?: string
}

export type DeskCategory = {
  id: string
  name?: string
}

export type DeskArticle = {
  id: string
  title?: string
  answer?: string
  summary?: string
  categoryId?: string
  status?: string
  permalink?: string
  tags?: string[]
  authorId?: string
  createdTime?: string
  modifiedTime?: string
}

export type DeskState = {
  orgId?: string
  orgName?: string
  portalName?: string
  currentAgentId?: string
  departments?: DeskDepartment[]
  agents?: DeskAgent[]
  accounts?: DeskAccount[]
  contacts?: DeskContact[]
  tickets?: DeskTicket[]
  threads?: DeskThread[]
  comments?: DeskComment[]
  articleCategories?: DeskCategory[]
  articles?: DeskArticle[]
}
