import { useEffect, useMemo, useState } from "react"
import { formatDate, formatMoney } from "@fabricate/sandbox-ui"
import {
  activityModules,
  dealStages,
  linkedNames,
  moduleLabel,
  primaryModules,
  recordTitle,
  stageLabel,
  text,
  visibleRecords,
} from "./data.ts"
import { HubSpotMark } from "./icons.tsx"
import type { HubSpotModule, HubSpotRecord, HubSpotState } from "./types.ts"

type Location = { module: HubSpotModule; id: string | null }

export function HubSpotApp({ state }: { state: HubSpotState }) {
  const [location, setLocation] = useState<Location>({ module: "deals", id: null })
  const [query, setQuery] = useState("")
  const modules = useMemo(() => {
    const extra = activityModules.filter((module) => (state[module] ?? []).length > 0)
    return [...primaryModules, ...extra]
  }, [state])
  const rows = visibleRecords(state, location.module, query)
  const open = rows.find((record) => record.id === location.id) ?? null

  useEffect(() => {
    document.title = `${moduleLabel(location.module)} | HubSpot`
  }, [location.module])

  function openModule(module: HubSpotModule) {
    setLocation({ module, id: null })
    setQuery("")
  }

  return (
    <div className="hs">
      <header className="hs-top">
        <HubSpotMark />
        <strong>HubSpot</strong>
        <form className="hs-search" role="search" onSubmit={(event) => event.preventDefault()}>
          <input
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setLocation((current) => ({ ...current, id: null }))
            }}
            placeholder={`Search ${moduleLabel(location.module).toLowerCase()}`}
            aria-label="Search"
          />
        </form>
      </header>
      <div className="hs-body">
        <nav aria-label="HubSpot">
          {modules.map((module) => (
            <button
              key={module}
              type="button"
              className={location.module === module ? "is-active" : ""}
              aria-current={location.module === module ? "page" : undefined}
              onClick={() => openModule(module)}
            >
              {moduleLabel(module)}
            </button>
          ))}
        </nav>
        <main>
          {open ? (
            <RecordDetail
              state={state}
              module={location.module}
              record={open}
              onBack={() => setLocation({ module: location.module, id: null })}
            />
          ) : location.module === "deals" ? (
            <DealBoard state={state} deals={rows} onOpen={(id) => setLocation({ module: "deals", id })} />
          ) : (
            <RecordTable module={location.module} rows={rows} query={query} onOpen={(id) => setLocation({ module: location.module, id })} />
          )}
        </main>
      </div>
    </div>
  )
}

function DealBoard({
  state,
  deals,
  onOpen,
}: {
  state: HubSpotState
  deals: HubSpotRecord[]
  onOpen: (id: string) => void
}) {
  const stages = dealStages(deals)
  return (
    <div className="hs-board">
      {stages.map((stage) => {
        const column = deals.filter((deal) => (text(deal, "dealstage") || "unspecified") === stage)
        const total = column.reduce((sum, deal) => sum + Number(text(deal, "amount") || 0), 0)
        return (
          <section key={stage}>
            <header>
              <h2>{stageLabel(stage)}</h2>
              <span>
                {column.length} · {formatMoney(total)}
              </span>
            </header>
            {column.map((deal) => (
              <button key={deal.id} type="button" onClick={() => onOpen(deal.id)}>
                <strong>{recordTitle("deals", deal)}</strong>
                <em>{formatMoney(Number(text(deal, "amount") || 0))}</em>
                <span>{linkedNames(state, "deals", deal.id, "companies")[0] || text(deal, "invoice")}</span>
              </button>
            ))}
          </section>
        )
      })}
    </div>
  )
}

function RecordTable({
  module,
  rows,
  query,
  onOpen,
}: {
  module: HubSpotModule
  rows: HubSpotRecord[]
  query: string
  onOpen: (id: string) => void
}) {
  return (
    <div className="hs-table-wrap">
      <header>
        <h1>{moduleLabel(module)}</h1>
        <span>{rows.length}</span>
      </header>
      {rows.length === 0 ? (
        <p className="hs-empty">{query ? "No records match this search." : `No ${moduleLabel(module).toLowerCase()} yet.`}</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>{secondaryHeader(module)}</th>
              <th>Updated</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((record) => (
              <tr key={record.id} onClick={() => onOpen(record.id)}>
                <td>{recordTitle(module, record)}</td>
                <td>{secondary(module, record)}</td>
                <td>{formatDate(record.updatedAt || record.createdAt)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

function RecordDetail({
  state,
  module,
  record,
  onBack,
}: {
  state: HubSpotState
  module: HubSpotModule
  record: HubSpotRecord
  onBack: () => void
}) {
  const properties = Object.entries(record.properties ?? {}).filter(([, value]) => value !== undefined && value !== null && value !== "")
  const related = (["companies", "contacts", "deals", "tickets"] as HubSpotModule[]).filter((item) => item !== module)
  return (
    <article className="hs-detail">
      <button type="button" className="hs-back" onClick={onBack}>
        {moduleLabel(module)}
      </button>
      <h1>{recordTitle(module, record)}</h1>
      <dl>
        {properties.map(([key, value]) => (
          <div key={key}>
            <dt>{key}</dt>
            <dd>{String(value)}</dd>
          </div>
        ))}
      </dl>
      {related.map((target) => {
        const names = linkedNames(state, module, record.id, target)
        if (names.length === 0) return null
        return (
          <section key={target}>
            <h2>{moduleLabel(target)}</h2>
            <ul>
              {names.map((name) => (
                <li key={name}>{name}</li>
              ))}
            </ul>
          </section>
        )
      })}
    </article>
  )
}

function secondaryHeader(module: HubSpotModule): string {
  switch (module) {
    case "contacts":
      return "Email"
    case "companies":
      return "Domain"
    case "tickets":
      return "Priority"
    case "deals":
      return "Amount"
    case "notes":
    case "tasks":
    case "meetings":
    case "calls":
    case "emails":
      return "Detail"
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

function secondary(module: HubSpotModule, record: HubSpotRecord): string {
  switch (module) {
    case "contacts":
      return text(record, "email")
    case "companies":
      return text(record, "domain")
    case "tickets":
      return text(record, "hs_ticket_priority")
    case "deals":
      return text(record, "amount")
    case "notes":
      return text(record, "hs_note_body")
    case "tasks":
      return text(record, "hs_task_status")
    case "meetings":
      return text(record, "hs_meeting_start_time")
    case "calls":
      return text(record, "hs_call_status")
    case "emails":
      return text(record, "hs_email_status")
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}
