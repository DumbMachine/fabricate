import { useEffect, useState } from "react"
import { plainHtml } from "@fabricate/sandbox-ui"
import { eventTime, visibleEvents, visibleMessages } from "./data.ts"
import type { MailgunSection, MailgunState } from "./types.ts"

const sections: { id: MailgunSection; label: string }[] = [
  { id: "logs", label: "Logs" },
  { id: "messages", label: "Messages" },
  { id: "domains", label: "Domains" },
]

export function MailgunApp({ state }: { state: MailgunState }) {
  const [section, setSection] = useState<MailgunSection>("logs")
  const [query, setQuery] = useState("")
  const [messageId, setMessageId] = useState<string | null>(null)
  useEffect(() => {
    document.title = "Mailgun"
  }, [])
  const events = visibleEvents(state, query)
  const messages = visibleMessages(state, query)
  const open = messages.find((message) => message.id === messageId) ?? null

  return (
    <div className="mg">
      <header>
        <strong>Mailgun</strong>
        <form role="search" onSubmit={(event) => event.preventDefault()}>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search logs and messages" aria-label="Search logs and messages" />
        </form>
      </header>
      <div className="mg-body">
        <nav>
          {sections.map((item) => (
            <button
              key={item.id}
              type="button"
              className={section === item.id ? "is-active" : ""}
              aria-current={section === item.id ? "page" : undefined}
              onClick={() => setSection(item.id)}
            >
              {item.label}
            </button>
          ))}
        </nav>
        <main>
          {section === "logs" ? <Logs events={events} query={query} /> : null}
          {section === "messages" ? (
            open ? (
              <article>
                <button type="button" className="mg-back" onClick={() => setMessageId(null)}>Messages</button>
                <h1>{open.subject}</h1>
                <p>{open.from} → {open.to}</p>
                <div dangerouslySetInnerHTML={{ __html: plainHtml(open.text ?? "") }} />
              </article>
            ) : (
              <MessageTable messages={messages} query={query} onOpen={setMessageId} />
            )
          ) : null}
          {section === "domains" ? <Domains state={state} /> : null}
        </main>
      </div>
    </div>
  )
}

function Logs({ events, query }: { events: ReturnType<typeof visibleEvents>; query: string }) {
  if (events.length === 0) return <p>{query ? "No log events match." : "No log events yet."}</p>
  return (
    <table>
      <thead><tr><th>Event</th><th>Recipient</th><th>Subject</th><th>Time</th></tr></thead>
      <tbody>
        {events.map((event) => (
          <tr key={event.id}>
            <td><span className={event.event === "bounced" ? "is-bad" : "is-ok"}>{event.event}</span></td>
            <td>{event.recipient}</td>
            <td>{event.message?.headers?.subject}</td>
            <td>{eventTime(event)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function MessageTable({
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
      <thead><tr><th>Subject</th><th>To</th><th>Domain</th></tr></thead>
      <tbody>
        {messages.map((message) => (
          <tr key={message.id}>
            <td><button type="button" onClick={() => onOpen(message.id)}>{message.subject}</button></td>
            <td>{message.to}</td>
            <td>{message.domain}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Domains({ state }: { state: MailgunState }) {
  const domains = state.domains ?? []
  if (domains.length === 0) return <p>No domains yet.</p>
  return (
    <table>
      <thead><tr><th>Domain</th><th>State</th><th>Type</th></tr></thead>
      <tbody>
        {domains.map((domain) => (
          <tr key={domain.id}><td>{domain.name}</td><td>{domain.state}</td><td>{domain.type}</td></tr>
        ))}
      </tbody>
    </table>
  )
}
