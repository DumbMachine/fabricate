import { useEffect, useMemo, useState } from "react"
import { formatMoney, personName } from "@fabricate/sandbox-ui"
import {
  Avatar,
  CrmMark,
  IconAccount,
  IconContact,
  IconDeal,
  IconHome,
  IconLead,
  IconTask,
  SearchIcon,
} from "./bits.tsx"
import { indexCrm, isClosedStage, openDeals, stageColumns, visibleDeals, type CrmIndex } from "./data.ts"
import { DealBoard, DealDetail } from "./deals.tsx"
import { AccountDetail, AccountList, ContactDetail, ContactList, LeadDetail, LeadList, TaskDetail, TaskList } from "./records.tsx"
import type { CrmModule, CrmState } from "./types.ts"

const modules: { id: CrmModule; label: string; icon: typeof IconHome }[] = [
  { id: "home", label: "Home", icon: IconHome },
  { id: "leads", label: "Leads", icon: IconLead },
  { id: "contacts", label: "Contacts", icon: IconContact },
  { id: "accounts", label: "Accounts", icon: IconAccount },
  { id: "deals", label: "Deals", icon: IconDeal },
  { id: "tasks", label: "Tasks", icon: IconTask },
]

export function CrmApp({ state }: { state: CrmState }) {
  const index = useMemo(() => indexCrm(state), [state])
  const [module, setModule] = useState<CrmModule>("deals")
  const [recordId, setRecordId] = useState<string | null>(null)
  const [query, setQuery] = useState("")
  const [layout, setLayout] = useState<"kanban" | "list">("kanban")
  const user = index.currentUser()
  const userLabel = personName(user?.firstName, user?.lastName, "User")
  const org = state.orgName || "Zoho CRM"

  useEffect(() => {
    document.title = `${org} · Zoho CRM`
  }, [org])

  function openModule(next: CrmModule) {
    setModule(next)
    setRecordId(null)
    setQuery("")
  }

  function openRecord(next: CrmModule, id: string) {
    setModule(next)
    setRecordId(id || null)
    setQuery("")
  }

  const viewingRecord = recordId !== null && module !== "home"
  const count = moduleCount(index, module, query)

  return (
    <div className="crm">
      <aside className="crm-nav">
        <div className="crm-brand">
          <CrmMark />
          <span>
            <span className="crm-zoho">Zoho</span> CRM
            <small>{org}</small>
          </span>
        </div>
        <nav aria-label="Zoho CRM">
          {modules.map((item) => {
            const Icon = item.icon
            const active = module === item.id
            return (
              <button
                key={item.id}
                type="button"
                className={active ? "is-active" : ""}
                aria-current={active ? "page" : undefined}
                onClick={() => openModule(item.id)}
              >
                <Icon />
                {item.label}
              </button>
            )
          })}
        </nav>
      </aside>
      <div className="crm-main">
        <header className="crm-top">
          <form role="search" className="crm-search" onSubmit={(event) => event.preventDefault()}>
            <SearchIcon />
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder={`Search ${module === "home" ? "CRM" : module}`}
              aria-label="Search"
            />
          </form>
          <div className="crm-user">
            <Avatar name={userLabel} id={user?.id ?? "user"} />
            <span>{userLabel}</span>
          </div>
        </header>
        {module !== "home" && !viewingRecord ? (
          <div className="crm-module-head">
            <div>
              <h1>{moduleTitle(module)}</h1>
              <p>
                All {moduleTitle(module)}
                {count === null ? "" : ` · ${count}`}
              </p>
            </div>
            {module === "deals" ? (
              <div className="crm-layout" role="group" aria-label="Deal layout">
                <button type="button" className={layout === "kanban" ? "is-active" : ""} onClick={() => setLayout("kanban")}>
                  Kanban
                </button>
                <button type="button" className={layout === "list" ? "is-active" : ""} onClick={() => setLayout("list")}>
                  List
                </button>
              </div>
            ) : null}
          </div>
        ) : null}
        <div className={module === "deals" && !viewingRecord && layout === "kanban" ? "crm-stage" : "crm-stage crm-stage-pad"}>
          <Screen
            module={module}
            index={index}
            query={query}
            recordId={recordId}
            layout={layout}
            onOpen={(id) => setRecordId(id)}
            onOpenModule={openRecord}
            onBack={() => setRecordId(null)}
          />
        </div>
      </div>
    </div>
  )
}

function Screen(props: {
  module: CrmModule
  index: CrmIndex
  query: string
  recordId: string | null
  layout: "kanban" | "list"
  onOpen: (id: string) => void
  onOpenModule: (module: CrmModule, id: string) => void
  onBack: () => void
}) {
  if (props.recordId && props.module !== "home") {
    return (
      <Detail
        module={props.module}
        index={props.index}
        id={props.recordId}
        onBack={props.onBack}
        onOpen={props.onOpenModule}
      />
    )
  }
  switch (props.module) {
    case "home":
      return <Home index={props.index} onOpenModule={props.onOpenModule} />
    case "leads":
      return <LeadList index={props.index} query={props.query} onOpen={props.onOpen} />
    case "contacts":
      return <ContactList index={props.index} query={props.query} onOpen={props.onOpen} />
    case "accounts":
      return <AccountList index={props.index} query={props.query} onOpen={props.onOpen} />
    case "deals":
      return <DealBoard index={props.index} query={props.query} layout={props.layout} onOpen={props.onOpen} />
    case "tasks":
      return <TaskList index={props.index} query={props.query} onOpen={props.onOpen} />
    default: {
      const neverModule: never = props.module
      return neverModule
    }
  }
}

function Detail(props: {
  module: Exclude<CrmModule, "home">
  index: CrmIndex
  id: string
  onBack: () => void
  onOpen: (module: CrmModule, id: string) => void
}) {
  switch (props.module) {
    case "leads":
      return <LeadDetail index={props.index} id={props.id} onBack={props.onBack} onOpen={props.onOpen} />
    case "contacts":
      return <ContactDetail index={props.index} id={props.id} onBack={props.onBack} onOpen={props.onOpen} />
    case "accounts":
      return <AccountDetail index={props.index} id={props.id} onBack={props.onBack} onOpen={props.onOpen} />
    case "deals":
      return <DealDetail index={props.index} id={props.id} onBack={props.onBack} onOpen={props.onOpen} />
    case "tasks":
      return <TaskDetail index={props.index} id={props.id} onBack={props.onBack} />
    default: {
      const neverModule: never = props.module
      return neverModule
    }
  }
}

function Home({ index, onOpenModule }: { index: CrmIndex; onOpenModule: (module: CrmModule, id: string) => void }) {
  const deals = openDeals(index)
  const pipeline = deals.reduce((sum, deal) => sum + (deal.amount ?? 0), 0)
  const columns = stageColumns(index.state.deals ?? []).filter((column) => !isClosedStage(column.stage) || column.deals.length > 0)
  const tasks = (index.state.tasks ?? []).filter((task) => (task.status ?? "").toLowerCase() !== "completed").slice(0, 5)
  return (
    <div className="crm-home">
      <h1>Home</h1>
      <div className="crm-stats">
        <button type="button" onClick={() => onOpenModule("leads", "")}>
          <strong>{(index.state.leads ?? []).length}</strong>
          <span>Leads</span>
        </button>
        <button type="button" onClick={() => onOpenModule("contacts", "")}>
          <strong>{(index.state.contacts ?? []).length}</strong>
          <span>Contacts</span>
        </button>
        <button type="button" onClick={() => onOpenModule("deals", "")}>
          <strong>{formatMoney(pipeline, index.currency)}</strong>
          <span>Open pipeline</span>
        </button>
        <button type="button" onClick={() => onOpenModule("tasks", "")}>
          <strong>{tasks.length}</strong>
          <span>Open tasks</span>
        </button>
      </div>
      <section>
        <h2>Pipeline</h2>
        <div className="crm-pipeline">
          {columns.map((column) => (
            <button key={column.stage} type="button" onClick={() => onOpenModule("deals", "")}>
              <span>{column.stage}</span>
              <strong>{column.deals.length}</strong>
              <em>{formatMoney(column.deals.reduce((sum, deal) => sum + (deal.amount ?? 0), 0), index.currency)}</em>
            </button>
          ))}
        </div>
      </section>
      <section>
        <h2>My tasks</h2>
        {tasks.length === 0 ? (
          <p className="crm-muted">No open tasks.</p>
        ) : (
          <ul className="crm-task-list">
            {tasks.map((task) => (
              <li key={task.id}>
                <button type="button" onClick={() => onOpenModule("tasks", task.id)}>
                  <strong>{task.subject || "Task"}</strong>
                  <em>
                    {task.status || "Not Started"} · {task.dueDate || "No due date"}
                  </em>
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  )
}

function moduleTitle(module: CrmModule): string {
  switch (module) {
    case "home":
      return "Home"
    case "leads":
      return "Leads"
    case "contacts":
      return "Contacts"
    case "accounts":
      return "Accounts"
    case "deals":
      return "Deals"
    case "tasks":
      return "Tasks"
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

function moduleCount(index: CrmIndex, module: CrmModule, query: string): number | null {
  switch (module) {
    case "home":
      return null
    case "leads":
      return query ? null : (index.state.leads ?? []).length
    case "contacts":
      return query ? null : (index.state.contacts ?? []).length
    case "accounts":
      return query ? null : (index.state.accounts ?? []).length
    case "deals":
      return visibleDeals(index, query).length
    case "tasks":
      return query ? null : (index.state.tasks ?? []).length
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}
