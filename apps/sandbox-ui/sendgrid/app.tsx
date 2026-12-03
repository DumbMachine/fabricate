import { useEffect, useState } from "react"
import { plainHtml } from "@fabricate/sandbox-ui"
import { recipients, sections, unix, visibleMessages, when } from "./data.ts"
import type { SendGridSection, SendGridState, SendGridSuppression } from "./types.ts"

function sectionLabel(section: SendGridSection): string {
  switch (section) {
    case "activity":
      return "Activity"
    case "suppressions":
      return "Suppressions"
    case "templates":
      return "Templates"
    case "contacts":
      return "Contacts"
    default: {
      const unreachable: never = section
      return unreachable
    }
  }
}

export function SendGridApp({ state }: { state: SendGridState }) {
  const available = sections(state)
  const [section, setSection] = useState<SendGridSection>("activity")
  const [query, setQuery] = useState("")
  const [messageId, setMessageId] = useState<string | null>(null)
  const current = available.includes(section) ? section : "activity"
  useEffect(() => {
    document.title = "SendGrid"
  }, [])
  const messages = visibleMessages(state, query)
  const open = messages.find((message) => message.id === messageId) ?? null
  return (
    <div className="sg">
      <header>
        <strong>SendGrid</strong>
        <nav>
          {available.map((item) => (
            <button key={item} type="button" className={current === item ? "is-active" : ""} onClick={() => setSection(item)}>
              {sectionLabel(item)}
            </button>
          ))}
        </nav>
      </header>
      <main>
        <form role="search" onSubmit={(event) => event.preventDefault()}>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder={`Search ${sectionLabel(current).toLowerCase()}`} aria-label="Search" />
        </form>
        {current === "activity" ? (
          open ? <Message message={open} onBack={() => setMessageId(null)} /> : <Activity messages={messages} query={query} onOpen={setMessageId} />
        ) : null}
        {current === "suppressions" ? <Suppressions state={state} query={query} /> : null}
        {current === "templates" ? <Templates state={state} query={query} /> : null}
        {current === "contacts" ? <Contacts state={state} query={query} /> : null}
      </main>
    </div>
  )
}

function Activity({
  messages,
  query,
  onOpen,
}: {
  messages: ReturnType<typeof visibleMessages>
  query: string
  onOpen: (id: string) => void
}) {
  if (messages.length === 0) return <p>{query ? "No messages match." : "No messages yet."}</p>
  return (
    <table>
      <thead><tr><th>Subject</th><th>To</th><th>Status</th><th>Time</th></tr></thead>
      <tbody>
        {messages.map((message) => (
          <tr key={message.id}>
            <td><button type="button" onClick={() => onOpen(message.id)}>{message.subject}</button></td>
            <td>{recipients(message)}</td>
            <td>{message.status}</td>
            <td>{when(message.created_at)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Message({ message, onBack }: { message: ReturnType<typeof visibleMessages>[number]; onBack: () => void }) {
  const text = message.content?.map((part) => part.value).filter(Boolean).join("\n\n") ?? ""
  return (
    <article>
      <button type="button" className="sg-back" onClick={onBack}>Activity</button>
      <h1>{message.subject}</h1>
      <p>{message.from?.email} → {recipients(message)}</p>
      <div dangerouslySetInnerHTML={{ __html: plainHtml(text) }} />
    </article>
  )
}

function Suppressions({ state, query }: { state: SendGridState; query: string }) {
  const groups: { title: string; rows: SendGridSuppression[] }[] = [
    { title: "Bounces", rows: state.bounces ?? [] },
    { title: "Blocks", rows: state.blocks ?? [] },
    { title: "Spam reports", rows: state.spam_reports ?? [] },
    { title: "Global unsubscribes", rows: state.global_unsubscribes ?? [] },
  ]
  return (
    <div className="sg-groups">
      {groups.map((group) => {
        const rows = group.rows.filter((row) => `${row.email ?? ""} ${row.reason ?? ""}`.toLowerCase().includes(query.trim().toLowerCase()))
        if (rows.length === 0) return null
        return (
          <section key={group.title}>
            <h2>{group.title}</h2>
            <ul>
              {rows.map((row) => (
                <li key={`${group.title}-${row.email}`}>
                  <strong>{row.email}</strong>
                  <span>{row.reason || row.status}</span>
                  <time>{unix(row.created)}</time>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
    </div>
  )
}

function Templates({ state, query }: { state: SendGridState; query: string }) {
  const rows = (state.templates ?? []).filter((template) => (template.name ?? "").toLowerCase().includes(query.trim().toLowerCase()))
  if (rows.length === 0) return <p>{query ? "No templates match." : "No templates yet."}</p>
  return (
    <ul>
      {rows.map((template) => (
        <li key={template.id}><strong>{template.name}</strong><span>{template.generation}</span></li>
      ))}
    </ul>
  )
}

function Contacts({ state, query }: { state: SendGridState; query: string }) {
  const rows = (state.contacts ?? []).filter((contact) =>
    `${contact.first_name ?? ""} ${contact.last_name ?? ""} ${contact.email ?? ""}`.toLowerCase().includes(query.trim().toLowerCase()),
  )
  if (rows.length === 0) return <p>{query ? "No contacts match." : "No contacts yet."}</p>
  return (
    <table>
      <thead><tr><th>Name</th><th>Email</th><th>Lists</th></tr></thead>
      <tbody>
        {rows.map((contact) => (
          <tr key={contact.id}>
            <td>{[contact.first_name, contact.last_name].filter(Boolean).join(" ")}</td>
            <td>{contact.email}</td>
            <td>{(contact.list_ids ?? []).map((id) => state.lists?.find((list) => list.id === id)?.name || id).join(", ")}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
