export type ResendEmail = {
  id: string
  from?: string
  to?: string[]
  subject?: string
  html?: string
  created_at?: string
  last_event?: string
}
export type ResendDomain = { id: string; name?: string; status?: string; region?: string }
export type ResendState = { emails?: ResendEmail[]; domains?: ResendDomain[] }
export type ResendSection = "emails" | "domains"
