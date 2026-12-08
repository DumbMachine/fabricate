export type HubSpotProperties = Record<string, string | number | null | undefined>

export type HubSpotRecord = {
  id: string
  createdAt?: string
  updatedAt?: string
  properties?: HubSpotProperties
}

export type HubSpotAssociation = {
  fromType: string
  fromId: string
  toType: string
  toId: string
}

export type HubSpotState = {
  contacts?: HubSpotRecord[]
  companies?: HubSpotRecord[]
  deals?: HubSpotRecord[]
  tickets?: HubSpotRecord[]
  notes?: HubSpotRecord[]
  tasks?: HubSpotRecord[]
  meetings?: HubSpotRecord[]
  calls?: HubSpotRecord[]
  emails?: HubSpotRecord[]
  associations?: HubSpotAssociation[]
}

export type HubSpotModule =
  | "contacts"
  | "companies"
  | "deals"
  | "tickets"
  | "notes"
  | "tasks"
  | "meetings"
  | "calls"
  | "emails"
