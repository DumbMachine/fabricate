import { useEffect, useState } from "react"
import { formatTimestamp, includesQuery, richHtml } from "@fabricate/sandbox-ui"
import type { ResendEmail, ResendSection, ResendState } from "./types.ts"

export function ResendApp({ state }: { state: ResendState }) {
  const [section, setSection] = useState<ResendSection>("emails")
  const [query, setQuery] = useState("")
  const [emailId, setEmailId] = useState<string | null>(null)
  useEffect(() => {
    document.title = "Resend"
  }, [])
  const emails = (state.emails ?? []).filter((email) =>
    includesQuery(query, [email.subject, email.from, email.last_event, ...(email.to ?? [])]),
  )
  const open = emails.find((email) => email.id === emailId) ?? null
  return (
    <div className="rs">
      <aside>
        <strong>Resend</strong>
        <button type="button" className={section === "emails" ? "is-active" : ""} onClick={() => setSection("emails")}>Emails</button>
        <button type="button" className={section === "domains" ? "is-active" : ""} onClick={() => setSection("domains")}>Domains</button>
      </aside>
      <main>
        {section === "emails" ? (
          open ? <Email email={open} onBack={() => setEmailId(null)} /> : <EmailList emails={emails} query={query} onQuery={setQuery} onOpen={setEmailId} />
        ) : (
          <DomainList state={state} />
        )}
      </main>
    </div>
  )
}

function EmailList({
  emails,
  query,
  onQuery,
  onOpen,
}: {
  emails: ResendEmail[]
  query: string
  onQuery: (value: string) => void
  onOpen: (id: string) => void
}) {
  return (
    <>
      <form role="search" onSubmit={(event) => event.preventDefault()}>
        <input value={query} onChange={(event) => onQuery(event.target.value)} placeholder="Search emails" aria-label="Search emails" />
      </form>
      {emails.length === 0 ? <p>{query ? "No emails match." : "No emails yet."}</p> : null}
      <ul>
        {emails.map((email) => (
          <li key={email.id}>
            <button type="button" onClick={() => onOpen(email.id)}>
              <strong>{email.subject}</strong>
              <span>{email.to?.join(", ")}</span>
              <em>{email.last_event}</em>
              <time>{email.created_at ? formatTimestamp(email.created_at) : ""}</time>
            </button>
          </li>
        ))}
      </ul>
    </>
  )
}

function Email({ email, onBack }: { email: ResendEmail; onBack: () => void }) {
  return (
    <article>
      <button type="button" className="rs-back" onClick={onBack}>Emails</button>
      <h1>{email.subject}</h1>
      <p>{email.from} → {email.to?.join(", ")}</p>
      <em>{email.last_event}</em>
      <div dangerouslySetInnerHTML={{ __html: richHtml(email.html ?? "") }} />
    </article>
  )
}

function DomainList({ state }: { state: ResendState }) {
  const domains = state.domains ?? []
  if (domains.length === 0) return <p>No domains yet.</p>
  return (
    <ul>
      {domains.map((domain) => (
        <li key={domain.id} className="rs-domain">
          <strong>{domain.name}</strong>
          <span>{domain.status}</span>
          <span>{domain.region}</span>
        </li>
      ))}
    </ul>
  )
}
