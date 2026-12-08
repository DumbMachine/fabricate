import type { AsanaProject, AsanaSection, AsanaState, AsanaTask } from "./types.ts"

export function currentUser(state: AsanaState): string {
  return state.users?.find((user) => user.gid === state.currentUserGid)?.name || "Asana"
}

export function userName(state: AsanaState, gid: string | undefined): string {
  return state.users?.find((user) => user.gid === gid)?.name || "Someone"
}

export function activeProjects(state: AsanaState): AsanaProject[] {
  return (state.projects ?? []).filter((project) => !project.archived)
}

export function archivedProjects(state: AsanaState): AsanaProject[] {
  return (state.projects ?? []).filter((project) => project.archived)
}

export function sectionsFor(state: AsanaState, project: AsanaProject): AsanaSection[] {
  return (state.sections ?? [])
    .filter((section) => section.projectGid === project.gid)
    .sort((left, right) => (left.position ?? 0) - (right.position ?? 0))
}

export function tasksIn(state: AsanaState, project: AsanaProject, section: AsanaSection): AsanaTask[] {
  return (state.tasks ?? []).filter(
    (task) => task.sectionGid === section.gid && (task.projectGids ?? []).includes(project.gid),
  )
}
