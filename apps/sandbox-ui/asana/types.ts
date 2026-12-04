export type AsanaUser = { gid: string; name?: string; email?: string }
export type AsanaProject = { gid: string; name?: string; archived?: boolean }
export type AsanaSection = { gid: string; projectGid?: string; name?: string; position?: number }
export type AsanaTask = {
  gid: string
  name?: string
  notes?: string
  completed?: boolean
  sectionGid?: string
  projectGids?: string[]
  modifiedAt?: string
}
export type AsanaStory = { gid: string; taskGid?: string; text?: string; createdBy?: string; createdAt?: string }
export type AsanaState = {
  currentUserGid?: string
  workspaces?: { gid: string; name?: string }[]
  users?: AsanaUser[]
  projects?: AsanaProject[]
  sections?: AsanaSection[]
  tasks?: AsanaTask[]
  stories?: AsanaStory[]
}
