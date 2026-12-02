import { formatDate, formatMoney } from "@fabricate/sandbox-ui"
import { Avatar, Empty } from "./bits.tsx"
import { stageColumns, visibleDeals, type CrmIndex } from "./data.ts"
import { DealFields } from "./records.tsx"
import type { CrmDeal, CrmModule } from "./types.ts"

export function DealBoard({
  index,
  query,
  layout,
  onOpen,
}: {
  index: CrmIndex
  query: string
  layout: "kanban" | "list"
  onOpen: (id: string) => void
}) {
  const deals = visibleDeals(index, query)
  if (layout === "list") return <DealTable index={index} deals={deals} query={query} onOpen={onOpen} />
  const columns = stageColumns(deals)
  return (
    <div className="crm-board">
      {columns.map((column) => {
        const total = column.deals.reduce((sum, deal) => sum + (deal.amount ?? 0), 0)
        return (
          <section key={column.stage} className={`crm-column crm-column-${columnTone(column.stage)}`}>
            <header>
              <strong>{column.stage}</strong>
              <span>
                {column.deals.length} · {formatMoney(total, index.currency)}
              </span>
            </header>
            <div className="crm-cards">
              {column.deals.length === 0 ? <p>No deals</p> : null}
              {column.deals.map((deal) => (
                <button key={deal.id} type="button" className="crm-card" onClick={() => onOpen(deal.id)}>
                  <strong>{deal.name || "Deal"}</strong>
                  <em>{index.accountName(deal.accountId)}</em>
                  <span className="crm-amount">{formatMoney(deal.amount, index.currency)}</span>
                  <footer>
                    <time>{formatDate(deal.closingDate)}</time>
                    <Avatar name={index.userName(deal.ownerId)} id={deal.ownerId || deal.id} />
                  </footer>
                </button>
              ))}
            </div>
          </section>
        )
      })}
    </div>
  )
}

export function DealDetail({
  index,
  id,
  onBack,
  onOpen,
}: {
  index: CrmIndex
  id: string
  onBack: () => void
  onOpen: (module: CrmModule, id: string) => void
}) {
  const deal = index.deal(id)
  if (!deal) return <Empty>This deal is not in the scenario.</Empty>
  return (
    <article className="crm-record">
      <button type="button" className="crm-back" onClick={onBack}>
        Deals
      </button>
      <header>
        <Avatar name={deal.name || "Deal"} id={deal.id} />
        <div>
          <h1>{deal.name || "Deal"}</h1>
          <p>
            {formatMoney(deal.amount, index.currency)} · {deal.stage || "No stage"}
          </p>
        </div>
      </header>
      <DealFields index={index} id={deal.id} onOpen={onOpen} />
    </article>
  )
}

function DealTable({
  index,
  deals,
  query,
  onOpen,
}: {
  index: CrmIndex
  deals: CrmDeal[]
  query: string
  onOpen: (id: string) => void
}) {
  if (deals.length === 0) return <Empty>{query ? "No deals match this search." : "No deals yet."}</Empty>
  return (
    <div className="crm-table-wrap">
      <table className="crm-table">
        <thead>
          <tr>
            <th>Deal Name</th>
            <th>Amount</th>
            <th>Stage</th>
            <th>Closing Date</th>
            <th>Account Name</th>
            <th>Contact Name</th>
            <th>Deal Owner</th>
          </tr>
        </thead>
        <tbody>
          {deals.map((deal) => (
            <tr key={deal.id} onClick={() => onOpen(deal.id)}>
              <td className="crm-name">{deal.name || "Deal"}</td>
              <td>{formatMoney(deal.amount, index.currency)}</td>
              <td>{deal.stage || "—"}</td>
              <td>{formatDate(deal.closingDate)}</td>
              <td>{index.accountName(deal.accountId)}</td>
              <td>{index.contactName(deal.contactId)}</td>
              <td>{index.userName(deal.ownerId)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function columnTone(stage: string): string {
  const value = stage.toLowerCase()
  if (value === "closed won") return "won"
  if (value === "closed lost") return "lost"
  return "open"
}
