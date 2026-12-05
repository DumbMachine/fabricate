import { useEffect, useState } from "react"
import { formatTimestamp, plainHtml } from "@fabricate/sandbox-ui"
import { activeProjects, archivedProjects, currentUser, sectionsFor, tasksIn, userName } from "./data.ts"
import type { AsanaState, AsanaTask } from "./types.ts"

export function AsanaApp({ state }: { state: AsanaState }) {
  const projects = activeProjects(state)
  const archived = archivedProjects(state)
  const [projectId, setProjectId] = useState<string | null>(projects[0]?.gid ?? archived[0]?.gid ?? null)
  const [taskId, setTaskId] = useState<string | null>(null)
  const project = [...projects, ...archived].find((item) => item.gid === projectId) ?? null
  useEffect(() => {
    document.title = project?.name ? `${project.name} · Asana` : "Asana"
  }, [project?.name])
  const task = (state.tasks ?? []).find((item) => item.gid === taskId) ?? null

  return (
    <div className="as">
      <header>
        <strong>Asana</strong>
        <span>{state.workspaces?.[0]?.name}</span>
        <em>{currentUser(state)}</em>
      </header>
      <div className="as-body">
        <nav>
          <p>Projects</p>
          {projects.map((item) => (
            <button key={item.gid} type="button" className={project?.gid === item.gid ? "is-active" : ""} onClick={() => { setProjectId(item.gid); setTaskId(null) }}>
              {item.name}
            </button>
          ))}
          {archived.length > 0 ? <p>Archived</p> : null}
          {archived.map((item) => (
            <button key={item.gid} type="button" className={`is-archived ${project?.gid === item.gid ? "is-active" : ""}`} onClick={() => { setProjectId(item.gid); setTaskId(null) }}>
              {item.name}
            </button>
          ))}
        </nav>
        <main>
          {project ? <Board state={state} project={project} onOpen={setTaskId} /> : <p>No projects yet.</p>}
        </main>
        {task ? <TaskDetail state={state} task={task} onClose={() => setTaskId(null)} /> : null}
      </div>
    </div>
  )
}

function Board({
  state,
  project,
  onOpen,
}: {
  state: AsanaState
  project: NonNullable<ReturnType<typeof activeProjects>[number]>
  onOpen: (id: string) => void
}) {
  const sections = sectionsFor(state, project)
  return (
    <>
      <h1>{project.name}</h1>
      {sections.length === 0 ? <p>No sections in this project.</p> : null}
      {sections.map((section) => {
        const tasks = tasksIn(state, project, section)
        return (
          <section key={section.gid}>
            <h2>{section.name} <span>{tasks.length}</span></h2>
            {tasks.length === 0 ? <p>No tasks.</p> : null}
            <ul>
              {tasks.map((task) => (
                <li key={task.gid}>
                  <button type="button" onClick={() => onOpen(task.gid)}>
                    <i className={task.completed ? "is-done" : ""} aria-hidden="true" />
                    <strong>{task.name}</strong>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
    </>
  )
}

function TaskDetail({ state, task, onClose }: { state: AsanaState; task: AsanaTask; onClose: () => void }) {
  const stories = (state.stories ?? []).filter((story) => story.taskGid === task.gid)
  return (
    <aside>
      <button type="button" className="as-close" onClick={onClose}>Close</button>
      <h2>{task.name}</h2>
      <div dangerouslySetInnerHTML={{ __html: plainHtml(task.notes ?? "") }} />
      <h3>Activity</h3>
      {stories.length === 0 ? <p>No activity.</p> : null}
      <ol>
        {stories.map((story) => (
          <li key={story.gid}>
            <strong>{userName(state, story.createdBy)}</strong>
            <time>{story.createdAt ? formatTimestamp(story.createdAt) : ""}</time>
            <p>{story.text}</p>
          </li>
        ))}
      </ol>
    </aside>
  )
}
