import { useEffect, useMemo, useState } from "react"
import { plainHtml, richHtml } from "@fabricate/sandbox-ui"
import { authorName, contactName, currentAdmin, partsFor, tagNames, visibleConversations, when } from "./data.ts"
import type { IntercomSection, IntercomState } from "./types.ts"

const sections: { id: IntercomSection; label: string }[] = [
  { id: "inbox", label: "Inbox" },
  { id: "contacts", label: "Contacts" },
  { id: "articles", label: "Articles" },
]

export function IntercomApp({ state }: { state: IntercomState }) {
  const [section, setSection] = useState<IntercomSection>("inbox")
  const [query, setQuery] = useState("")
  const conversations = useMemo(() => visibleConversations(state, query), [state, query])
  const [conversationId, setConversationId] = useState<string | null>(null)
  const open = conversations.find((conversation) => conversation.id === conversationId) ?? conversations[0] ?? null

  useEffect(() => {
    document.title = "Inbox | Intercom"
  }, [])

  return (
    <div className="ic">
      <aside>
        <strong>Intercom</strong>
        <em>{currentAdmin(state)}</em>
        <nav aria-label="Intercom">
          {sections.map((item) => (
            <button
              key={item.id}
              type="button"
              className={section === item.id ? "is-active" : ""}
              aria-current={section === item.id ? "page" : undefined}
              onClick={() => {
                setSection(item.id)
                setQuery("")
              }}
            >
              {item.label}
            </button>
          ))}
        </nav>
      </aside>
      <div className="ic-main">
        {section === "inbox" ? (
          <Inbox
            state={state}
            query={query}
            onQuery={setQuery}
            conversations={conversations}
            openId={open?.id ?? null}
            onOpen={setConversationId}
          />
        ) : null}
        {section === "contacts" ? <Contacts state={state} query={query} onQuery={setQuery} /> : null}
        {section === "articles" ? <Articles state={state} query={query} onQuery={setQuery} /> : null}
      </div>
    </div>
  )
}

function Inbox({
  state,
  query,
  onQuery,
  conversations,
  openId,
  onOpen,
}: {
  state: IntercomState
  query: string
  onQuery: (value: string) => void
  conversations: ReturnType<typeof visibleConversations>
  openId: string | null
  onOpen: (id: string) => void
}) {
  const open = conversations.find((conversation) => conversation.id === openId) ?? null
  const parts = open ? partsFor(state, open.id) : []
  return (
    <div className="ic-inbox">
      <section className="ic-list">
        <Search value={query} onChange={onQuery} placeholder="Search conversations" />
        {conversations.length === 0 ? <p>{query ? "No conversations match." : "No conversations yet."}</p> : null}
        <ul>
          {conversations.map((conversation) => (
            <li key={conversation.id}>
              <button type="button" className={open?.id === conversation.id ? "is-active" : ""} onClick={() => onOpen(conversation.id)}>
                <strong>{conversation.title || "Conversation"}</strong>
                <span>{contactName(state, conversation.contactId)}</span>
                <em>{conversation.state}</em>
              </button>
            </li>
          ))}
        </ul>
      </section>
      <article>
        {open ? (
          <>
            <header>
              <h1>{open.title || "Conversation"}</h1>
              <span>{open.state}</span>
              {tagNames(state, open.tagIds).map((tag) => (
                <em key={tag}>{tag}</em>
              ))}
            </header>
            {parts.length === 0 ? <p>No messages in this conversation.</p> : null}
            <ol>
              {parts.map((part) => (
                <li key={part.id} className={part.authorType === "admin" ? "is-admin" : ""}>
                  <strong>{authorName(state, part)}</strong>
                  <time>{when(part.createdAt)}</time>
                  <div dangerouslySetInnerHTML={{ __html: plainHtml(part.body ?? "") }} />
                </li>
              ))}
            </ol>
          </>
        ) : (
          <p>Select a conversation</p>
        )}
      </article>
    </div>
  )
}

function Contacts({ state, query, onQuery }: { state: IntercomState; query: string; onQuery: (value: string) => void }) {
  const rows = (state.contacts ?? []).filter((contact) =>
    `${contact.name ?? ""} ${contact.email ?? ""}`.toLowerCase().includes(query.trim().toLowerCase()),
  )
  return (
    <section className="ic-page">
      <Search value={query} onChange={onQuery} placeholder="Search contacts" />
      <h1>Contacts</h1>
      {rows.length === 0 ? <p>{query ? "No contacts match." : "No contacts yet."}</p> : null}
      <ul>
        {rows.map((contact) => (
          <li key={contact.id}>
            <strong>{contact.name}</strong>
            <span>{contact.email}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Articles({ state, query, onQuery }: { state: IntercomState; query: string; onQuery: (value: string) => void }) {
  const [articleId, setArticleId] = useState<string | null>(null)
  const rows = (state.articles ?? []).filter((article) =>
    `${article.title ?? ""} ${article.description ?? ""}`.toLowerCase().includes(query.trim().toLowerCase()),
  )
  const open = rows.find((article) => article.id === articleId) ?? null
  if (open) {
    return (
      <article className="ic-page">
        <button type="button" className="ic-back" onClick={() => setArticleId(null)}>
          Articles
        </button>
        <h1>{open.title}</h1>
        <p>{open.description}</p>
        <div dangerouslySetInnerHTML={{ __html: richHtml(open.body ?? "") }} />
      </article>
    )
  }
  return (
    <section className="ic-page">
      <Search value={query} onChange={onQuery} placeholder="Search articles" />
      <h1>Articles</h1>
      {rows.length === 0 ? <p>{query ? "No articles match." : "No articles yet."}</p> : null}
      <ul>
        {rows.map((article) => (
          <li key={article.id}>
            <button type="button" onClick={() => setArticleId(article.id)}>
              <strong>{article.title}</strong>
              <span>{article.description}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Search({ value, onChange, placeholder }: { value: string; onChange: (value: string) => void; placeholder: string }) {
  return (
    <form role="search" onSubmit={(event) => event.preventDefault()}>
      <input value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} aria-label={placeholder} />
    </form>
  )
}
