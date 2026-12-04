export type MailgunDomain = { id: string; name?: string; state?: string; type?: string; created_at?: string }
export type MailgunEvent = {
  id: string
  event?: string
  recipient?: string
  domain?: string
  timestamp?: number
  message?: { headers?: { from?: string; to?: string; subject?: string } }
}
export type MailgunMessage = {
  id: string
  domain?: string
  from?: string
  to?: string
  subject?: string
  text?: string
  created_at?: string
}
export type MailgunState = {
  domains?: MailgunDomain[]
  events?: MailgunEvent[]
  messages?: MailgunMessage[]
}
export type MailgunSection = "logs" | "messages" | "domains"
