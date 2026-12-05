export type PipedriveEmail = { value?: string; primary?: boolean; label?: string }

export type PipedrivePerson = {
  id: number
  name?: string
  first_name?: string
  last_name?: string
  org_id?: number
  emails?: PipedriveEmail[]
  add_time?: string
}

export type PipedriveOrganization = {
  id: number
  name?: string
  add_time?: string
}

export type PipedriveDeal = {
  id: number
  title?: string
  value?: number
  currency?: string
  status?: string
  org_id?: number
  person_id?: number
  invoice?: string
  add_time?: string
}

export type PipedriveState = {
  persons?: PipedrivePerson[]
  organizations?: PipedriveOrganization[]
  deals?: PipedriveDeal[]
}

export type PipedriveModule = "deals" | "people" | "organizations"
