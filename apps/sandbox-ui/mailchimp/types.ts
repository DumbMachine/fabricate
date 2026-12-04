export type MailchimpList = { id: string; name?: string; date_created?: string; stats?: { member_count?: number } }
export type MailchimpMember = {
  id: string
  list_id?: string
  email_address?: string
  status?: string
  merge_fields?: { FNAME?: string; LNAME?: string }
}
export type MailchimpCampaign = {
  id: string
  type?: string
  status?: string
  create_time?: string
  recipients?: { list_id?: string }
  settings?: { subject_line?: string; from_name?: string; reply_to?: string }
}
export type MailchimpState = {
  lists?: MailchimpList[]
  members?: MailchimpMember[]
  campaigns?: MailchimpCampaign[]
}
export type MailchimpSection = "audience" | "campaigns"
