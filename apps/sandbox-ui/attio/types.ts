export type AttioValue = {
  value?: string
  domain?: string
  email_address?: string
  currency_value?: number
  currency_code?: string
  attribute_type?: string
}

export type AttioObject = {
  api_slug: string
  singular_noun?: string
  plural_noun?: string
}

export type AttioRecord = {
  object: string
  id?: { record_id?: string; object_id?: string; workspace_id?: string }
  created_at?: string
  values?: Record<string, AttioValue[] | undefined>
}

export type AttioMember = {
  id?: { workspace_member_id?: string }
  first_name?: string
  last_name?: string
  email_address?: string
  access_level?: string
}

export type AttioState = {
  objects?: AttioObject[]
  records?: AttioRecord[]
  workspaceMembers?: AttioMember[]
}
