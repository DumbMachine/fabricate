export type CrmUser = {
  id: string
  firstName?: string
  lastName?: string
  email?: string
  role?: string
}

export type CrmLead = {
  id: string
  firstName?: string
  lastName?: string
  company?: string
  email?: string
  phone?: string
  status?: string
  source?: string
  ownerId?: string
  createdTime?: string
}

export type CrmAccount = {
  id: string
  name?: string
  website?: string
  industry?: string
  phone?: string
  billingCity?: string
  ownerId?: string
  createdTime?: string
}

export type CrmContact = {
  id: string
  firstName?: string
  lastName?: string
  email?: string
  phone?: string
  title?: string
  accountId?: string
  ownerId?: string
  createdTime?: string
}

export type CrmDeal = {
  id: string
  name?: string
  amount?: number
  stage?: string
  closingDate?: string
  accountId?: string
  contactId?: string
  ownerId?: string
  probability?: number
  createdTime?: string
}

export type CrmTask = {
  id: string
  subject?: string
  status?: string
  dueDate?: string
  priority?: string
  ownerId?: string
  relatedModule?: string
  relatedId?: string
}

export type CrmNote = {
  id: string
  title?: string
  body?: string
  parentModule?: string
  parentId?: string
  ownerId?: string
  createdTime?: string
}

export type CrmState = {
  orgName?: string
  email?: string
  currency?: string
  currentUserId?: string
  users?: CrmUser[]
  leads?: CrmLead[]
  accounts?: CrmAccount[]
  contacts?: CrmContact[]
  deals?: CrmDeal[]
  tasks?: CrmTask[]
  notes?: CrmNote[]
}

export type CrmModule = "home" | "leads" | "contacts" | "accounts" | "deals" | "tasks"
