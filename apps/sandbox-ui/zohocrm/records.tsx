import type { ReactNode } from "react"
import { formatDate, formatMoney, formatTimestamp, personName } from "@fabricate/sandbox-ui"
import { Avatar, Empty, RecordFrame } from "./bits.tsx"
import {
  contactsForAccount,
  dealsForAccount,
  dealsForContact,
  notesFor,
  tasksFor,
  visibleAccounts,
  visibleContacts,
  visibleLeads,
  visibleTasks,
  type CrmIndex,
} from "./data.ts"
import type { CrmModule } from "./types.ts"

export function LeadList({ index, query, onOpen }: { index: CrmIndex; query: string; onOpen: (id: string) => void }) {
  const leads = visibleLeads(index, query)
  if (leads.length === 0) return <Empty>{query ? "No leads match this search." : "No leads yet."}</Empty>
  return (
    <DataTable
      columns={["Lead Name", "Company", "Email", "Phone", "Lead Status", "Lead Source", "Lead Owner"]}
      rows={leads.map((lead) => ({
        id: lead.id,
        onOpen,
        cells: [
          <Person key="name" name={index.leadName(lead)} id={lead.id} />,
          lead.company || "—",
          lead.email || "—",
          lead.phone || "—",
          <Status key="status" value={lead.status} />,
          lead.source || "—",
          index.userName(lead.ownerId),
        ],
      }))}
    />
  )
}

export function ContactList({ index, query, onOpen }: { index: CrmIndex; query: string; onOpen: (id: string) => void }) {
  const contacts = visibleContacts(index, query)
  if (contacts.length === 0) return <Empty>{query ? "No contacts match this search." : "No contacts yet."}</Empty>
  return (
    <DataTable
      columns={["Contact Name", "Account Name", "Email", "Phone", "Title", "Contact Owner"]}
      rows={contacts.map((contact) => ({
        id: contact.id,
        onOpen,
        cells: [
          <Person key="name" name={personName(contact.firstName, contact.lastName, "Contact")} id={contact.id} />,
          contact.accountId ? index.accountName(contact.accountId) : "—",
          contact.email || "—",
          contact.phone || "—",
          contact.title || "—",
          index.userName(contact.ownerId),
        ],
      }))}
    />
  )
}

export function AccountList({ index, query, onOpen }: { index: CrmIndex; query: string; onOpen: (id: string) => void }) {
  const accounts = visibleAccounts(index, query)
  if (accounts.length === 0) return <Empty>{query ? "No accounts match this search." : "No accounts yet."}</Empty>
  return (
    <DataTable
      columns={["Account Name", "Phone", "Website", "Industry", "Billing City", "Account Owner"]}
      rows={accounts.map((account) => ({
        id: account.id,
        onOpen,
        cells: [
          <Person key="name" name={account.name || "Account"} id={account.id} />,
          account.phone || "—",
          account.website || "—",
          account.industry || "—",
          account.billingCity || "—",
          index.userName(account.ownerId),
        ],
      }))}
    />
  )
}

export function TaskList({ index, query, onOpen }: { index: CrmIndex; query: string; onOpen: (id: string) => void }) {
  const tasks = visibleTasks(index, query)
  if (tasks.length === 0) return <Empty>{query ? "No tasks match this search." : "No tasks yet."}</Empty>
  return (
    <DataTable
      columns={["Subject", "Due Date", "Status", "Priority", "Related To", "Task Owner"]}
      rows={tasks.map((task) => ({
        id: task.id,
        onOpen,
        cells: [
          task.subject || "Task",
          formatDate(task.dueDate),
          <Status key="status" value={task.status} />,
          task.priority || "—",
          index.relatedName(task.relatedModule, task.relatedId),
          index.userName(task.ownerId),
        ],
      }))}
    />
  )
}

export function LeadDetail({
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
  const lead = index.lead(id)
  if (!lead) return <Empty>This lead is not in the scenario.</Empty>
  return (
    <RecordFrame
      onBack={onBack}
      backLabel="Leads"
      title={index.leadName(lead)}
      subtitle={lead.company}
      avatarId={lead.id}
      fields={[
        { label: "Company", value: lead.company || "—" },
        { label: "Email", value: lead.email || "—" },
        { label: "Phone", value: lead.phone || "—" },
        { label: "Lead Status", value: <Status value={lead.status} /> },
        { label: "Lead Source", value: lead.source || "—" },
        { label: "Lead Owner", value: index.userName(lead.ownerId) },
        { label: "Created", value: formatTimestamp(lead.createdTime) },
      ]}
    >
      <RelatedTasks index={index} module="leads" id={lead.id} onOpen={onOpen} />
      <RelatedNotes index={index} module="leads" id={lead.id} />
    </RecordFrame>
  )
}

export function ContactDetail({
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
  const contact = index.contact(id)
  if (!contact) return <Empty>This contact is not in the scenario.</Empty>
  const name = personName(contact.firstName, contact.lastName, "Contact")
  return (
    <RecordFrame
      onBack={onBack}
      backLabel="Contacts"
      title={name}
      subtitle={contact.title || index.accountName(contact.accountId)}
      avatarId={contact.id}
      fields={[
        { label: "Account", value: linkOrDash(contact.accountId, index.accountName(contact.accountId), () => contact.accountId && onOpen("accounts", contact.accountId)) },
        { label: "Email", value: contact.email || "—" },
        { label: "Phone", value: contact.phone || "—" },
        { label: "Title", value: contact.title || "—" },
        { label: "Contact Owner", value: index.userName(contact.ownerId) },
        { label: "Created", value: formatTimestamp(contact.createdTime) },
      ]}
    >
      <Related title="Deals" empty="No deals">
        {dealsForContact(index, contact.id).map((deal) => (
          <RelatedRow
            key={deal.id}
            title={deal.name || "Deal"}
            meta={`${formatMoney(deal.amount, index.currency)} · ${deal.stage || "No stage"}`}
            onOpen={() => onOpen("deals", deal.id)}
          />
        ))}
      </Related>
      <RelatedTasks index={index} module="contacts" id={contact.id} onOpen={onOpen} />
      <RelatedNotes index={index} module="contacts" id={contact.id} />
    </RecordFrame>
  )
}

export function AccountDetail({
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
  const account = index.account(id)
  if (!account) return <Empty>This account is not in the scenario.</Empty>
  return (
    <RecordFrame
      onBack={onBack}
      backLabel="Accounts"
      title={account.name || "Account"}
      subtitle={account.industry}
      avatarId={account.id}
      fields={[
        { label: "Website", value: account.website || "—" },
        { label: "Phone", value: account.phone || "—" },
        { label: "Industry", value: account.industry || "—" },
        { label: "Billing City", value: account.billingCity || "—" },
        { label: "Account Owner", value: index.userName(account.ownerId) },
        { label: "Created", value: formatTimestamp(account.createdTime) },
      ]}
    >
      <Related title="Contacts" empty="No contacts">
        {contactsForAccount(index, account.id).map((contact) => (
          <RelatedRow
            key={contact.id}
            title={personName(contact.firstName, contact.lastName, "Contact")}
            meta={contact.email}
            onOpen={() => onOpen("contacts", contact.id)}
          />
        ))}
      </Related>
      <Related title="Deals" empty="No deals">
        {dealsForAccount(index, account.id).map((deal) => (
          <RelatedRow
            key={deal.id}
            title={deal.name || "Deal"}
            meta={`${formatMoney(deal.amount, index.currency)} · ${deal.stage || "No stage"}`}
            onOpen={() => onOpen("deals", deal.id)}
          />
        ))}
      </Related>
      <RelatedNotes index={index} module="accounts" id={account.id} />
    </RecordFrame>
  )
}

export function TaskDetail({ index, id, onBack }: { index: CrmIndex; id: string; onBack: () => void }) {
  const task = index.task(id)
  if (!task) return <Empty>This task is not in the scenario.</Empty>
  return (
    <RecordFrame
      onBack={onBack}
      backLabel="Tasks"
      title={task.subject || "Task"}
      subtitle={task.status}
      avatarId={task.id}
      fields={[
        { label: "Due Date", value: formatDate(task.dueDate) },
        { label: "Status", value: <Status value={task.status} /> },
        { label: "Priority", value: task.priority || "—" },
        { label: "Related To", value: index.relatedName(task.relatedModule, task.relatedId) },
        { label: "Task Owner", value: index.userName(task.ownerId) },
      ]}
    />
  )
}

export function DealFields({
  index,
  id,
  onOpen,
}: {
  index: CrmIndex
  id: string
  onOpen: (module: CrmModule, id: string) => void
}) {
  const deal = index.deal(id)
  if (!deal) return null
  return (
    <>
      <dl>
        <div>
          <dt>Amount</dt>
          <dd>{formatMoney(deal.amount, index.currency)}</dd>
        </div>
        <div>
          <dt>Stage</dt>
          <dd>{deal.stage || "—"}</dd>
        </div>
        <div>
          <dt>Closing Date</dt>
          <dd>{formatDate(deal.closingDate)}</dd>
        </div>
        <div>
          <dt>Probability</dt>
          <dd>{deal.probability === undefined ? "—" : `${deal.probability}%`}</dd>
        </div>
        <div>
          <dt>Account</dt>
          <dd>{linkOrDash(deal.accountId, index.accountName(deal.accountId), () => deal.accountId && onOpen("accounts", deal.accountId))}</dd>
        </div>
        <div>
          <dt>Contact</dt>
          <dd>{linkOrDash(deal.contactId, index.contactName(deal.contactId), () => deal.contactId && onOpen("contacts", deal.contactId))}</dd>
        </div>
        <div>
          <dt>Deal Owner</dt>
          <dd>{index.userName(deal.ownerId)}</dd>
        </div>
      </dl>
      <RelatedTasks index={index} module="deals" id={deal.id} onOpen={onOpen} />
      <RelatedNotes index={index} module="deals" id={deal.id} />
    </>
  )
}

function RelatedTasks({
  index,
  module,
  id,
  onOpen,
}: {
  index: CrmIndex
  module: string
  id: string
  onOpen: (module: CrmModule, id: string) => void
}) {
  return (
    <Related title="Open Activities" empty="No tasks">
      {tasksFor(index, module, id).map((task) => (
        <RelatedRow
          key={task.id}
          title={task.subject || "Task"}
          meta={`${task.status || "Not Started"} · ${formatDate(task.dueDate)}`}
          onOpen={() => onOpen("tasks", task.id)}
        />
      ))}
    </Related>
  )
}

function RelatedNotes({ index, module, id }: { index: CrmIndex; module: string; id: string }) {
  const notes = notesFor(index, module, id)
  return (
    <Related title="Notes" empty="No notes">
      {notes.map((note) => (
        <li key={note.id} className="crm-note">
          <strong>{note.title || "Note"}</strong>
          <p>{note.body}</p>
          <em>
            {index.userName(note.ownerId)} · {formatTimestamp(note.createdTime)}
          </em>
        </li>
      ))}
    </Related>
  )
}

function Related({ title, empty, children }: { title: string; empty: string; children: ReactNode }) {
  const items = Array.isArray(children) ? children.filter(Boolean) : children ? [children] : []
  return (
    <section className="crm-related">
      <h2>{title}</h2>
      {items.length === 0 ? <p className="crm-muted">{empty}</p> : <ul>{items}</ul>}
    </section>
  )
}

function RelatedRow({ title, meta, onOpen }: { title: string; meta?: string; onOpen: () => void }) {
  return (
    <li>
      <button type="button" onClick={onOpen}>
        <strong>{title}</strong>
        {meta ? <em>{meta}</em> : null}
      </button>
    </li>
  )
}

function Person({ name, id }: { name: string; id: string }) {
  return (
    <span className="crm-person">
      <Avatar name={name} id={id} />
      <span className="crm-name">{name}</span>
    </span>
  )
}

function Status({ value }: { value?: string }) {
  return <span className={`crm-status crm-status-${statusClass(value)}`}>{value || "—"}</span>
}

function statusClass(value: string | undefined): string {
  const text = (value ?? "").toLowerCase()
  if (text === "not contacted" || text === "not started") return "neutral"
  if (text.includes("won") || text === "completed" || text.includes("qualified")) return "good"
  if (text.includes("lost") || text.includes("junk")) return "bad"
  if (text.includes("progress") || text.includes("contact") || text.includes("negotiation") || text === "high") return "warm"
  return "neutral"
}

function linkOrDash(id: string | undefined, label: string, onOpen: () => void): ReactNode {
  if (!id || label === "—") return "—"
  return (
    <button type="button" className="crm-text-link" onClick={onOpen}>
      {label}
    </button>
  )
}

function DataTable({
  columns,
  rows,
}: {
  columns: string[]
  rows: { id: string; onOpen: (id: string) => void; cells: ReactNode[] }[]
}) {
  return (
    <div className="crm-table-wrap">
      <table className="crm-table">
        <thead>
          <tr>
            {columns.map((column) => (
              <th key={column}>{column}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id} onClick={() => row.onOpen(row.id)}>
              {row.cells.map((cell, index) => (
                <td key={columns[index] ?? index}>{cell}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
