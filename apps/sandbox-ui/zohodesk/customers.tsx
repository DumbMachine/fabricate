import { formatTimestamp, personName } from "@fabricate/sandbox-ui"
import { Avatar, Empty, StatusText } from "./bits.tsx"
import {
  contactsForAccount,
  ticketsForAccount,
  ticketsForContact,
  visibleAccounts,
  visibleContacts,
  type DeskIndex,
} from "./data.ts"

export function ContactList({
  index,
  query,
  onOpen,
}: {
  index: DeskIndex
  query: string
  onOpen: (id: string) => void
}) {
  const contacts = visibleContacts(index, query)
  if (contacts.length === 0) return <Empty>{query ? "No contacts match this search." : "No contacts yet."}</Empty>
  return (
    <div className="zd-table-wrap">
      <table className="zd-table">
        <thead>
          <tr>
            <th>Contact Name</th>
            <th>Email</th>
            <th>Phone</th>
            <th>Account Name</th>
            <th>Created Time</th>
          </tr>
        </thead>
        <tbody>
          {contacts.map((contact) => {
            const name = personName(contact.firstName, contact.lastName, "Contact")
            return (
              <tr key={contact.id} onClick={() => onOpen(contact.id)}>
                <td>
                  <span className="zd-person">
                    <Avatar name={name} id={contact.id} />
                    <button type="button" className="zd-subject" onClick={() => onOpen(contact.id)}>
                      {name}
                    </button>
                  </span>
                </td>
                <td>{contact.email || "—"}</td>
                <td>{contact.phone || "—"}</td>
                <td>{index.accountName(contact.accountId)}</td>
                <td className="zd-time">{formatTimestamp(contact.createdTime)}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export function ContactDetail({
  index,
  contactId,
  onBack,
  onOpenTicket,
  onOpenAccount,
}: {
  index: DeskIndex
  contactId: string
  onBack: () => void
  onOpenTicket: (id: string) => void
  onOpenAccount: (id: string) => void
}) {
  const contact = index.contact(contactId)
  if (!contact) return <Empty>This contact is not in the scenario.</Empty>
  const name = personName(contact.firstName, contact.lastName, "Contact")
  const tickets = ticketsForContact(index, contact.id)
  return (
    <article className="zd-record">
      <button type="button" className="zd-back" onClick={onBack}>
        Contacts
      </button>
      <header className="zd-record-head">
        <Avatar name={name} id={contact.id} />
        <div>
          <h1>{name}</h1>
          <p>{contact.email || "No email"}</p>
        </div>
      </header>
      <dl className="zd-fields">
        <div>
          <dt>Email</dt>
          <dd>{contact.email || "—"}</dd>
        </div>
        <div>
          <dt>Phone</dt>
          <dd>{contact.phone || "—"}</dd>
        </div>
        <div>
          <dt>Account</dt>
          <dd>
            {contact.accountId ? (
              <button type="button" className="zd-text-link" onClick={() => onOpenAccount(contact.accountId!)}>
                {index.accountName(contact.accountId)}
              </button>
            ) : (
              "—"
            )}
          </dd>
        </div>
        <div>
          <dt>Created</dt>
          <dd>{formatTimestamp(contact.createdTime)}</dd>
        </div>
      </dl>
      <h2>Tickets</h2>
      <RelatedTickets tickets={tickets} onOpen={onOpenTicket} />
    </article>
  )
}

export function AccountList({
  index,
  query,
  onOpen,
}: {
  index: DeskIndex
  query: string
  onOpen: (id: string) => void
}) {
  const accounts = visibleAccounts(index, query)
  if (accounts.length === 0) return <Empty>{query ? "No accounts match this search." : "No accounts yet."}</Empty>
  return (
    <div className="zd-table-wrap">
      <table className="zd-table">
        <thead>
          <tr>
            <th>Account Name</th>
            <th>Website</th>
            <th>Industry</th>
            <th>Created Time</th>
          </tr>
        </thead>
        <tbody>
          {accounts.map((account) => (
            <tr key={account.id} onClick={() => onOpen(account.id)}>
              <td>
                <button type="button" className="zd-subject" onClick={() => onOpen(account.id)}>
                  {account.accountName || "Account"}
                </button>
              </td>
              <td>{account.website || "—"}</td>
              <td>{account.industry || "—"}</td>
              <td className="zd-time">{formatTimestamp(account.createdTime)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function AccountDetail({
  index,
  accountId,
  onBack,
  onOpenContact,
  onOpenTicket,
}: {
  index: DeskIndex
  accountId: string
  onBack: () => void
  onOpenContact: (id: string) => void
  onOpenTicket: (id: string) => void
}) {
  const account = index.account(accountId)
  if (!account) return <Empty>This account is not in the scenario.</Empty>
  const name = account.accountName || "Account"
  return (
    <article className="zd-record">
      <button type="button" className="zd-back" onClick={onBack}>
        Accounts
      </button>
      <header className="zd-record-head">
        <Avatar name={name} id={account.id} />
        <div>
          <h1>{name}</h1>
          <p>{account.industry || account.website || "Account"}</p>
        </div>
      </header>
      <dl className="zd-fields">
        <div>
          <dt>Website</dt>
          <dd>{account.website || "—"}</dd>
        </div>
        <div>
          <dt>Industry</dt>
          <dd>{account.industry || "—"}</dd>
        </div>
        <div>
          <dt>Created</dt>
          <dd>{formatTimestamp(account.createdTime)}</dd>
        </div>
      </dl>
      <h2>Contacts</h2>
      <ul className="zd-related">
        {contactsForAccount(index, account.id).map((contact) => {
          const label = personName(contact.firstName, contact.lastName, "Contact")
          return (
            <li key={contact.id}>
              <button type="button" onClick={() => onOpenContact(contact.id)}>
                <Avatar name={label} id={contact.id} />
                <span>
                  <strong>{label}</strong>
                  <em>{contact.email || "No email"}</em>
                </span>
              </button>
            </li>
          )
        })}
      </ul>
      <h2>Tickets</h2>
      <RelatedTickets tickets={ticketsForAccount(index, account.id)} onOpen={onOpenTicket} />
    </article>
  )
}

export function AgentList({ index, query }: { index: DeskIndex; query: string }) {
  const agents = (index.state.agents ?? []).filter((agent) => {
    const name = personName(agent.firstName, agent.lastName, "")
    const needle = query.trim().toLowerCase()
    if (!needle) return true
    return [name, agent.emailId, agent.roleName].some((part) => (part ?? "").toLowerCase().includes(needle))
  })
  if (agents.length === 0) return <Empty>{query ? "No agents match this search." : "No agents yet."}</Empty>
  return (
    <div className="zd-table-wrap">
      <table className="zd-table">
        <thead>
          <tr>
            <th>Agent</th>
            <th>Email</th>
            <th>Role</th>
            <th>Departments</th>
          </tr>
        </thead>
        <tbody>
          {agents.map((agent) => {
            const name = personName(agent.firstName, agent.lastName, "Agent")
            const departments = (agent.departmentIds ?? []).map((id) => index.departmentName(id)).join(", ")
            return (
              <tr key={agent.id}>
                <td>
                  <span className="zd-person">
                    <Avatar name={name} id={agent.id} />
                    <span>
                      {name}
                      {agent.id === index.state.currentAgentId ? <em className="zd-you"> You</em> : null}
                    </span>
                  </span>
                </td>
                <td>{agent.emailId || "—"}</td>
                <td>{agent.roleName || "Agent"}</td>
                <td>{departments || "—"}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function RelatedTickets({
  tickets,
  onOpen,
}: {
  tickets: ReturnType<typeof ticketsForContact>
  onOpen: (id: string) => void
}) {
  if (tickets.length === 0) return <p className="zd-muted">No tickets</p>
  return (
    <ul className="zd-related">
      {tickets.map((ticket) => (
        <li key={ticket.id}>
          <button type="button" onClick={() => onOpen(ticket.id)}>
            <span>
              <strong>
                #{ticket.ticketNumber || ticket.id} {ticket.subject || "No subject"}
              </strong>
              <em>{formatTimestamp(ticket.createdTime)}</em>
            </span>
            <StatusText status={ticket.status} />
          </button>
        </li>
      ))}
    </ul>
  )
}
