import { useEffect, useMemo, useState } from "react"
import { avatarTone, initials, plainHtml } from "@fabricate/sandbox-ui"
import {
  formatMailListDate,
  formatMailTime,
  mailboxTitle,
  parseAddress,
  participants,
  personLabel,
  previewMessage,
  snippet,
  userLabels,
  visibleThreads,
  type MailThread,
} from "./data.ts"
import {
  GmailMark,
  IconDraft,
  IconInbox,
  IconLabel,
  IconMenu,
  IconPencil,
  IconSearch,
  IconSend,
  IconSpam,
  IconStar,
  IconTrash,
} from "./icons.tsx"
import type { GmailMessage, GmailState, Mailbox } from "./types.ts"

const folders: { mailbox: Mailbox; icon: typeof IconInbox }[] = [
  { mailbox: { kind: "inbox" }, icon: IconInbox },
  { mailbox: { kind: "starred" }, icon: IconStarOutline },
  { mailbox: { kind: "sent" }, icon: IconSend },
  { mailbox: { kind: "drafts" }, icon: IconDraft },
  { mailbox: { kind: "spam" }, icon: IconSpam },
  { mailbox: { kind: "trash" }, icon: IconTrash },
]

function IconStarOutline() {
  return <IconStar filled={false} />
}

export function GmailApp({ state }: { state: GmailState }) {
  const me = state.emailAddress || "me"
  const [mailbox, setMailbox] = useState<Mailbox>({ kind: "inbox" })
  const [threadId, setThreadId] = useState<string | null>(null)
  const [query, setQuery] = useState("")
  const [composing, setComposing] = useState(false)
  const threads = useMemo(() => visibleThreads(state, mailbox, query), [state, mailbox, query])
  const openThread = threads.find((thread) => thread.id === threadId) ?? null
  const title = mailboxTitle(mailbox, state)
  const account = parseAddress(me.includes("@") ? me : `${me}@gmail.com`)

  useEffect(() => {
    document.title = `${title} - ${account.email} - Gmail`
  }, [title, account.email])

  function openMailbox(next: Mailbox) {
    setMailbox(next)
    setThreadId(null)
    setQuery("")
  }

  return (
    <div className="gm">
      <header className="gm-top">
        <button type="button" className="gm-icon-button" aria-label="Main menu">
          <IconMenu />
        </button>
        <div className="gm-brand">
          <GmailMark />
          <span>Gmail</span>
        </div>
        <form className="gm-search" role="search" onSubmit={(event) => event.preventDefault()}>
          <IconSearch />
          <input
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setThreadId(null)
            }}
            placeholder="Search mail"
            aria-label="Search mail"
          />
        </form>
        <div className="gm-account">
          <span className={`gm-avatar gm-avatar-${avatarTone(account.email)}`} title={account.email}>
            {initials(account.name)}
          </span>
        </div>
      </header>
      <div className="gm-body">
        <nav className="gm-nav" aria-label="Gmail">
          <button type="button" className="gm-compose" onClick={() => setComposing(true)}>
            <IconPencil />
            Compose
          </button>
          {folders.map((folder) => {
            const Icon = folder.icon
            const active = sameMailbox(mailbox, folder.mailbox)
            const count = navCount(state, folder.mailbox)
            return (
              <button
                key={folder.mailbox.kind}
                type="button"
                className={active ? "is-active" : ""}
                aria-current={active ? "page" : undefined}
                onClick={() => openMailbox(folder.mailbox)}
              >
                <Icon />
                <span>{mailboxTitle(folder.mailbox, state)}</span>
                {count > 0 ? <em>{count}</em> : null}
              </button>
            )
          })}
          <p className="gm-label-heading">Labels</p>
          {(state.labels ?? []).map((label) => {
            const next: Mailbox = { kind: "label", id: label.id }
            const active = sameMailbox(mailbox, next)
            return (
              <button
                key={label.id}
                type="button"
                className={active ? "is-active" : ""}
                aria-current={active ? "page" : undefined}
                onClick={() => openMailbox(next)}
              >
                <IconLabel />
                <span>{label.name}</span>
              </button>
            )
          })}
        </nav>
        <main className="gm-main">
          {openThread ? (
            <ThreadView
              thread={openThread}
              state={state}
              mailbox={mailbox}
              onBack={() => setThreadId(null)}
            />
          ) : (
            <ThreadList
              title={title}
              threads={threads}
              state={state}
              mailbox={mailbox}
              query={query}
              onOpen={setThreadId}
            />
          )}
        </main>
      </div>
      {composing ? <Compose me={account.email} onClose={() => setComposing(false)} /> : null}
    </div>
  )
}

function ThreadList({
  title,
  threads,
  state,
  mailbox,
  query,
  onOpen,
}: {
  title: string
  threads: MailThread[]
  state: GmailState
  mailbox: Mailbox
  query: string
  onOpen: (id: string) => void
}) {
  const me = state.emailAddress
  return (
    <div className="gm-list">
      <div className="gm-list-head">
        <h1>{title}</h1>
        <span>
          {threads.length} {threads.length === 1 ? "conversation" : "conversations"}
        </span>
      </div>
      {threads.length === 0 ? (
        <p className="gm-empty">{query ? "No conversations match this search." : emptyCopy(mailbox)}</p>
      ) : (
        <ul>
          {threads.map((thread) => {
            const preview = previewMessage(thread, mailbox, state)
            const chips = userLabels(state, thread.labelIds).slice(0, 3)
            return (
              <li key={thread.id}>
                <button type="button" className={thread.unread ? "gm-row is-unread" : "gm-row"} onClick={() => onOpen(thread.id)}>
                  <span className="gm-star" aria-label={thread.starred ? "Starred" : "Not starred"}>
                    <IconStar filled={thread.starred} />
                  </span>
                  <span className="gm-from">
                    {participants(thread, me)}
                    {thread.messages.length > 1 ? <span className="gm-count">{thread.messages.length}</span> : null}
                  </span>
                  <span className="gm-topic">
                    <strong>{thread.subject}</strong>
                    {chips.map((label) => (
                      <em key={label.id} className={`gm-chip gm-chip-${avatarTone(label.id)}`}>
                        {label.name}
                      </em>
                    ))}
                    <span className="gm-snippet">— {snippet(preview.body)}</span>
                  </span>
                  <time>{formatMailListDate(preview.internalDate)}</time>
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

function ThreadView({
  thread,
  state,
  mailbox,
  onBack,
}: {
  thread: MailThread
  state: GmailState
  mailbox: Mailbox
  onBack: () => void
}) {
  const chips = userLabels(state, thread.labelIds)
  return (
    <article className="gm-thread">
      <button type="button" className="gm-back" onClick={onBack}>
        {mailboxTitle(mailbox, state)}
      </button>
      <header>
        <h1>{thread.subject}</h1>
        {chips.map((label) => (
          <em key={label.id} className={`gm-chip gm-chip-${avatarTone(label.id)}`}>
            {label.name}
          </em>
        ))}
      </header>
      <ol>
        {thread.messages.map((message) => (
          <Message key={message.id} message={message} me={state.emailAddress} />
        ))}
      </ol>
    </article>
  )
}

function Message({ message, me }: { message: GmailMessage; me: string }) {
  const from = parseAddress(message.from)
  const to = personLabel(message.to, me)
  return (
    <li>
      <span className={`gm-avatar gm-avatar-${avatarTone(from.email)}`}>{initials(from.name)}</span>
      <div>
        <p className="gm-who">
          <strong>{personLabel(message.from, me)}</strong>
          <span>{from.email}</span>
          <time>{formatMailTime(message.internalDate)}</time>
        </p>
        <p className="gm-to">to {to}</p>
        <div className="gm-body" dangerouslySetInnerHTML={{ __html: plainHtml(message.body) }} />
      </div>
    </li>
  )
}

function Compose({ me, onClose }: { me: string; onClose: () => void }) {
  return (
    <form className="gm-compose-card" onSubmit={(event) => event.preventDefault()}>
      <header>
        <strong>New message</strong>
        <button type="button" aria-label="Close compose" onClick={onClose}>
          ×
        </button>
      </header>
      <label>
        From
        <input value={me} readOnly />
      </label>
      <label>
        To
        <input placeholder="Recipients" />
      </label>
      <label>
        Subject
        <input placeholder="Subject" />
      </label>
      <textarea rows={8} aria-label="Message" />
      <footer>
        <button type="button" className="gm-send" disabled>
          Send
        </button>
      </footer>
    </form>
  )
}

function navCount(state: GmailState, mailbox: Mailbox): number {
  const threads = visibleThreads(state, mailbox, "")
  switch (mailbox.kind) {
    case "inbox":
      return threads.filter((thread) => thread.unread).length
    case "drafts":
      return threads.length
    case "starred":
    case "sent":
    case "spam":
    case "trash":
    case "label":
      return 0
    default: {
      const neverMailbox: never = mailbox
      return neverMailbox
    }
  }
}

function sameMailbox(left: Mailbox, right: Mailbox): boolean {
  switch (left.kind) {
    case "label":
      return right.kind === "label" && left.id === right.id
    case "inbox":
    case "starred":
    case "sent":
    case "drafts":
    case "spam":
    case "trash":
      return right.kind === left.kind
    default: {
      const neverMailbox: never = left
      return neverMailbox
    }
  }
}

function emptyCopy(mailbox: Mailbox): string {
  switch (mailbox.kind) {
    case "inbox":
      return "No new mail."
    case "starred":
      return "No starred conversations."
    case "sent":
      return "No sent mail."
    case "drafts":
      return "No drafts."
    case "spam":
      return "No spam."
    case "trash":
      return "Trash is empty."
    case "label":
      return "No conversations with this label."
    default: {
      const neverMailbox: never = mailbox
      return neverMailbox
    }
  }
}
