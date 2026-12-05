export type CloseEmail = { type?: string; email?: string }

export type CloseLead = {
  id: string
  name?: string
  display_name?: string
  status_id?: string
  status_label?: string
  date_created?: string
  date_updated?: string
  created_by?: string
}

export type CloseContact = {
  id: string
  lead_id?: string
  name?: string
  title?: string
  emails?: CloseEmail[]
  date_created?: string
}

export type CloseOpportunity = {
  id: string
  lead_id?: string
  contact_id?: string
  note?: string
  value?: number
  value_period?: string
  status_label?: string
  status_type?: string
  date_won?: string
}

export type CloseUser = {
  id: string
  email?: string
  first_name?: string
  last_name?: string
}

export type CloseState = {
  leads?: CloseLead[]
  contacts?: CloseContact[]
  opportunities?: CloseOpportunity[]
  users?: CloseUser[]
}
