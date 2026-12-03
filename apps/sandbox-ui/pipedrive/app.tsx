import { useEffect, useState, type ReactNode } from "react"
import { formatMoney } from "@fabricate/sandbox-ui"
import {
  dealColumns,
  organizationName,
  personEmail,
  personName,
  statusLabel,
  visibleDeals,
  visibleOrganizations,
  visiblePeople,
} from "./data.ts"
import type { PipedriveDeal, PipedriveModule, PipedriveOrganization, PipedrivePerson, PipedriveState } from "./types.ts"

const modules: { id: PipedriveModule; label: string }[] = [
  { id: "deals", label: "Deals" },
  { id: "people", label: "People" },
  { id: "organizations", label: "Organizations" },
]

export function PipedriveApp({ state }: { state: PipedriveState }) {
  const [module, setModule] = useState<PipedriveModule>("deals")
  const [query, setQuery] = useState("")
  const [dealId, setDealId] = useState<number | null>(null)
  const deals = visibleDeals(state, query)
  const openDeal = deals.find((deal) => deal.id === dealId) ?? null

  useEffect(() => {
    document.title = "Pipeline - Pipedrive"
  }, [])

  function openModule(next: PipedriveModule) {
    setModule(next)
    setQuery("")
    setDealId(null)
  }

  return (
    <div className="pd">
      <aside>
        <div className="pd-brand">
          <span className="pd-mark" aria-hidden="true" />
          Pipedrive
        </div>
        <nav aria-label="Pipedrive">
          {modules.map((item) => (
            <button
              key={item.id}
              type="button"
              className={module === item.id ? "is-active" : ""}
              aria-current={module === item.id ? "page" : undefined}
              onClick={() => openModule(item.id)}
            >
              {item.label}
            </button>
          ))}
        </nav>
      </aside>
      <div className="pd-main">
        <form className="pd-search" role="search" onSubmit={(event) => event.preventDefault()}>
          <input
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setDealId(null)
            }}
            placeholder="Search pipeline"
            aria-label="Search pipeline"
          />
        </form>
        {module === "deals" && openDeal ? (
          <DealDetail deal={openDeal} state={state} onBack={() => setDealId(null)} />
        ) : null}
        {module === "deals" && !openDeal ? <DealBoard state={state} deals={deals} onOpen={setDealId} /> : null}
        {module === "people" ? <People state={state} people={visiblePeople(state, query)} query={query} /> : null}
        {module === "organizations" ? <Organizations rows={visibleOrganizations(state, query)} query={query} /> : null}
      </div>
    </div>
  )
}

function DealBoard({
  state,
  deals,
  onOpen,
}: {
  state: PipedriveState
  deals: PipedriveDeal[]
  onOpen: (id: number) => void
}) {
  return (
    <div className="pd-board">
      {dealColumns(deals).map((status) => {
        const column = deals.filter((deal) => (deal.status || "open") === status)
        const total = column.reduce((sum, deal) => sum + (deal.value ?? 0), 0)
        return (
          <section key={status}>
            <header>
              <h2>{statusLabel(status)}</h2>
              <span>
                {column.length} · {formatMoney(total, column[0]?.currency || "USD")}
              </span>
            </header>
            {column.map((deal) => (
              <button key={deal.id} type="button" onClick={() => onOpen(deal.id)}>
                <strong>{deal.title || "Untitled deal"}</strong>
                <em>{formatMoney(deal.value, deal.currency || "USD")}</em>
                <span>
                  {[personName(state, deal.person_id), organizationName(state, deal.org_id)].filter(Boolean).join(" · ")}
                </span>
              </button>
            ))}
          </section>
        )
      })}
    </div>
  )
}

function DealDetail({ deal, state, onBack }: { deal: PipedriveDeal; state: PipedriveState; onBack: () => void }) {
  return (
    <article className="pd-detail">
      <button type="button" onClick={onBack}>
        Pipeline
      </button>
      <h1>{deal.title}</h1>
      <p>{formatMoney(deal.value, deal.currency || "USD")}</p>
      <dl>
        <div>
          <dt>Status</dt>
          <dd>{statusLabel(deal.status || "open")}</dd>
        </div>
        <div>
          <dt>Person</dt>
          <dd>{personName(state, deal.person_id) || "—"}</dd>
        </div>
        <div>
          <dt>Organization</dt>
          <dd>{organizationName(state, deal.org_id) || "—"}</dd>
        </div>
        <div>
          <dt>Invoice</dt>
          <dd>{deal.invoice || "—"}</dd>
        </div>
      </dl>
    </article>
  )
}

function People({ state, people, query }: { state: PipedriveState; people: PipedrivePerson[]; query: string }) {
  return (
    <RecordList title="People" count={people.length} empty={query ? "No people match this search." : "No people yet."}>
      {people.map((person) => (
        <li key={person.id}>
          <strong>{person.name}</strong>
          <span>{personEmail(person) || "No email"}</span>
          <em>{organizationName(state, person.org_id)}</em>
        </li>
      ))}
    </RecordList>
  )
}

function Organizations({ rows, query }: { rows: PipedriveOrganization[]; query: string }) {
  return (
    <RecordList
      title="Organizations"
      count={rows.length}
      empty={query ? "No organizations match this search." : "No organizations yet."}
    >
      {rows.map((organization) => (
        <li key={organization.id}>
          <strong>{organization.name}</strong>
        </li>
      ))}
    </RecordList>
  )
}

function RecordList({
  title,
  count,
  empty,
  children,
}: {
  title: string
  count: number
  empty: string
  children: ReactNode
}) {
  return (
    <section className="pd-list">
      <header>
        <h1>{title}</h1>
        <span>{count}</span>
      </header>
      {count === 0 ? <p>{empty}</p> : <ul>{children}</ul>}
    </section>
  )
}
