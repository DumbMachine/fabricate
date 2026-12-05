export type SendGridMessage = {
  id: string
  from?: { email?: string }
  personalizations?: { to?: { email?: string }[] }[]
  subject?: string
  content?: { type?: string; value?: string }[]
  status?: string
  created_at?: string
}
export type SendGridSuppression = { email?: string; created?: number; reason?: string; status?: string }
export type SendGridTemplate = { id: string; name?: string; generation?: string; updated_at?: string }
export type SendGridList = { id: string; name?: string }
export type SendGridContact = {
  id: string
  email?: string
  first_name?: string
  last_name?: string
  list_ids?: string[]
}
export type SendGridState = {
  batches?: { id: string; status?: string }[]
  messages?: SendGridMessage[]
  bounces?: SendGridSuppression[]
  blocks?: SendGridSuppression[]
  spam_reports?: SendGridSuppression[]
  global_unsubscribes?: SendGridSuppression[]
  templates?: SendGridTemplate[]
  lists?: SendGridList[]
  contacts?: SendGridContact[]
}
export type SendGridSection = "activity" | "suppressions" | "templates" | "contacts"
