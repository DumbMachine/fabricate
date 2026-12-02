import { useState } from "react"
import { formatTimestamp, plainHtml, richHtml } from "@fabricate/sandbox-ui"
import { Avatar, Empty, StatusText } from "./bits.tsx"
import {
  threadAuthor,
  ticketTimeline,
  visibleTickets,
  type DeskIndex,
  type TicketFilter,
} from "./data.ts"
import type { DeskThread } from "./types.ts"

export function TicketList({
  index,
  filter,
  query,
  onOpen,
}: {
  index: DeskIndex
  filter: TicketFilter
  query: string
  onOpen: (id: string) => void
}) {
  const tickets = visibleTickets(index, filter, query)
  if (tickets.length === 0) {
    return <Empty>{query ? "No tickets match this search." : "No tickets in this view."}</Empty>
  }
  return (
    <div className="zd-table-wrap">
      <table className="zd-table">
        <thead>
          <tr>
            <th>Ticket</th>
            <th>Subject</th>
            <th>Contact Name</th>
            <th>Account Name</th>
            <th>Status</th>
            <th>Priority</th>
            <th>Ticket Owner</th>
            <th>Channel</th>
            <th>Created Time</th>
          </tr>
        </thead>
        <tbody>
          {tickets.map((ticket) => (
            <tr key={ticket.id} onClick={() => onOpen(ticket.id)}>
              <td className="zd-link">#{ticket.ticketNumber || ticket.id}</td>
              <td>
                <button type="button" className="zd-subject" onClick={() => onOpen(ticket.id)}>
                  {ticket.subject || "No subject"}
                </button>
              </td>
              <td>{index.contactName(ticket.contactId)}</td>
              <td>{index.accountName(ticket.accountId)}</td>
              <td>
                <StatusText status={ticket.status} />
              </td>
              <td className={priorityClass(ticket.priority)}>{ticket.priority || "—"}</td>
              <td>{ticket.assigneeId ? index.agentName(ticket.assigneeId) : "Unassigned"}</td>
              <td>{ticket.channel || "—"}</td>
              <td className="zd-time">{formatTimestamp(ticket.createdTime)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function TicketDetail({
  index,
  ticketId,
  onBack,
  onOpenContact,
  onOpenAccount,
}: {
  index: DeskIndex
  ticketId: string
  onBack: () => void
  onOpenContact: (id: string) => void
  onOpenAccount: (id: string) => void
}) {
  const ticket = (index.state.tickets ?? []).find((item) => item.id === ticketId)
  const [composer, setComposer] = useState<"reply" | "comment">("reply")
  if (!ticket) return <Empty>This ticket is not in the scenario.</Empty>
  const contact = index.contact(ticket.contactId)
  const account = index.account(ticket.accountId)
  const contactLabel = index.contactName(ticket.contactId)
  const timeline = ticketTimeline(index, ticket.id)
  return (
    <div className="zd-ticket">
      <section className="zd-conversation">
        <header className="zd-ticket-head">
          <button type="button" className="zd-back" onClick={onBack}>
            Tickets
          </button>
          <h1>{ticket.subject || "No subject"}</h1>
          <p className="zd-ticket-meta">
            <span className="zd-link">#{ticket.ticketNumber || ticket.id}</span>
            <span>{ticket.channel || "Channel"}</span>
            <span>{index.departmentName(ticket.departmentId)}</span>
            <StatusText status={ticket.status} />
          </p>
        </header>
        <div className="zd-composer" aria-hidden="true">
          <div className="zd-composer-tabs">
            <button type="button" className={composer === "reply" ? "is-active" : ""} onClick={() => setComposer("reply")}>
              Reply
            </button>
            <button
              type="button"
              className={composer === "comment" ? "is-active" : ""}
              onClick={() => setComposer("comment")}
            >
              Comment
            </button>
          </div>
          <p>{composer === "reply" ? "Reply to the customer" : "Private comment for agents"}</p>
        </div>
        <ol className="zd-timeline">
          {timeline.map((entry) =>
            entry.kind === "thread" ? (
              <li key={entry.thread.id} className="zd-thread">
                <Avatar name={threadAuthor(index, entry.thread)} id={entry.thread.authorId || entry.thread.id} />
                <div>
                  <header>
                    <strong>{threadAuthor(index, entry.thread)}</strong>
                    <span>{channelLabel(entry.thread)}</span>
                    <time>{formatTimestamp(entry.thread.createdTime)}</time>
                  </header>
                  <div
                    className="zd-prose"
                    dangerouslySetInnerHTML={{ __html: bodyHtml(entry.thread) }}
                  />
                </div>
              </li>
            ) : (
              <li key={entry.comment.id} className="zd-thread zd-comment">
                <Avatar name={index.agentName(entry.comment.commenterId)} id={entry.comment.commenterId || entry.comment.id} />
                <div>
                  <header>
                    <strong>{index.agentName(entry.comment.commenterId)}</strong>
                    <span className="zd-private">Private comment</span>
                    <time>{formatTimestamp(entry.comment.commentedTime)}</time>
                  </header>
                  <div
                    className="zd-prose"
                    dangerouslySetInnerHTML={{ __html: plainHtml(entry.comment.content || "") }}
                  />
                </div>
              </li>
            ),
          )}
        </ol>
      </section>
      <aside className="zd-properties">
        <h2>Ticket Information</h2>
        <dl>
          <div>
            <dt>Status</dt>
            <dd>
              <StatusText status={ticket.status} />
            </dd>
          </div>
          <div>
            <dt>Priority</dt>
            <dd className={priorityClass(ticket.priority)}>{ticket.priority || "—"}</dd>
          </div>
          <div>
            <dt>Department</dt>
            <dd>{index.departmentName(ticket.departmentId)}</dd>
          </div>
          <div>
            <dt>Ticket Owner</dt>
            <dd>{ticket.assigneeId ? index.agentName(ticket.assigneeId) : "Unassigned"}</dd>
          </div>
          <div>
            <dt>Channel</dt>
            <dd>{ticket.channel || "—"}</dd>
          </div>
          <div>
            <dt>Category</dt>
            <dd>{ticket.category || "—"}</dd>
          </div>
          <div>
            <dt>Email</dt>
            <dd>{ticket.email || contact?.email || "—"}</dd>
          </div>
          <div>
            <dt>Created</dt>
            <dd>{formatTimestamp(ticket.createdTime)}</dd>
          </div>
          <div>
            <dt>Modified</dt>
            <dd>{formatTimestamp(ticket.modifiedTime)}</dd>
          </div>
        </dl>
        {ticket.tags && ticket.tags.length > 0 ? (
          <div className="zd-tags">
            {ticket.tags.map((tag) => (
              <span key={tag}>{tag}</span>
            ))}
          </div>
        ) : null}
        <h2>Contact</h2>
        {contact ? (
          <button type="button" className="zd-card" onClick={() => onOpenContact(contact.id)}>
            <Avatar name={contactLabel} id={contact.id} />
            <span>
              <strong>{contactLabel}</strong>
              <em>{contact.email || ticket.email || "No email"}</em>
              <em>{contact.phone || "No phone"}</em>
            </span>
          </button>
        ) : (
          <p className="zd-muted">No contact</p>
        )}
        <h2>Account</h2>
        {account ? (
          <button type="button" className="zd-card" onClick={() => onOpenAccount(account.id)}>
            <Avatar name={account.accountName || "Account"} id={account.id} />
            <span>
              <strong>{account.accountName || "Account"}</strong>
              <em>{account.industry || account.website || "Account"}</em>
            </span>
          </button>
        ) : (
          <p className="zd-muted">No account</p>
        )}
      </aside>
    </div>
  )
}

function bodyHtml(thread: DeskThread): string {
  const content = thread.content || ""
  if ((thread.contentType ?? "").toLowerCase().includes("html")) return richHtml(content)
  return plainHtml(content)
}

function channelLabel(thread: DeskThread): string {
  const channel = (thread.channel || thread.direction || "").toLowerCase()
  if (channel.includes("email")) return "Email"
  if (channel.includes("web")) return "Web"
  if ((thread.direction ?? "").toLowerCase() === "out") return "Outgoing"
  return thread.channel || "Message"
}

function priorityClass(priority: string | undefined): string {
  switch ((priority ?? "").toLowerCase()) {
    case "high":
      return "zd-priority-high"
    case "medium":
      return "zd-priority-medium"
    case "low":
      return "zd-priority-low"
    default:
      return ""
  }
}
