import { useEffect, useMemo, useState } from "react"
import { personName } from "@fabricate/sandbox-ui"
import { Avatar, StatusText } from "./bits.tsx"
import { AccountDetail, AccountList, AgentList, ContactDetail, ContactList } from "./customers.tsx"
import {
  indexDesk,
  isClosed,
  ticketViewLabel,
  visibleAccounts,
  visibleArticles,
  visibleContacts,
  visibleTickets,
  type ArticleFilter,
  type DeskIndex,
  type TicketFilter,
} from "./data.ts"
import {
  DeskMark,
  IconBell,
  IconBook,
  IconBuilding,
  IconGear,
  IconHome,
  IconPerson,
  IconTeam,
  IconTicket,
  RailIcon,
  SearchIcon,
} from "./icons.tsx"
import { ArticleDetail, ArticleList } from "./knowledge.tsx"
import { TicketDetail, TicketList } from "./tickets.tsx"
import type { DeskState } from "./types.ts"

type Module = "home" | "tickets" | "kb" | "contacts" | "accounts" | "agents"

const rail: { id: Module; label: string; icon: typeof IconHome }[] = [
  { id: "home", label: "Home", icon: IconHome },
  { id: "tickets", label: "Tickets", icon: IconTicket },
  { id: "kb", label: "Knowledge Base", icon: IconBook },
  { id: "contacts", label: "Contacts", icon: IconPerson },
  { id: "accounts", label: "Accounts", icon: IconBuilding },
  { id: "agents", label: "Agents", icon: IconTeam },
]

const ticketViews: TicketFilter[] = [
  { kind: "all" },
  { kind: "open" },
  { kind: "mine" },
  { kind: "unassigned" },
  { kind: "high" },
  { kind: "closed" },
]

export function DeskApp({ state }: { state: DeskState }) {
  const index = useMemo(() => indexDesk(state), [state])
  const [module, setModule] = useState<Module>("tickets")
  const [query, setQuery] = useState("")
  const [ticketFilter, setTicketFilter] = useState<TicketFilter>({ kind: "all" })
  const [ticketId, setTicketId] = useState<string | null>(null)
  const [contactId, setContactId] = useState<string | null>(null)
  const [accountId, setAccountId] = useState<string | null>(null)
  const [articleFilter, setArticleFilter] = useState<ArticleFilter>("published")
  const [articleId, setArticleId] = useState<string | null>(null)
  const agent = index.currentAgent()
  const agentLabel = personName(agent?.firstName, agent?.lastName, "Agent")
  const org = state.orgName || "Zoho Desk"

  useEffect(() => {
    document.title = `${org} · Zoho Desk`
  }, [org])

  function openModule(next: Module) {
    setModule(next)
    setQuery("")
    setTicketId(null)
    setContactId(null)
    setAccountId(null)
    setArticleId(null)
  }

  function openTicket(id: string) {
    setModule("tickets")
    setTicketId(id)
  }

  function openContact(id: string) {
    setModule("contacts")
    setContactId(id)
    setTicketId(null)
  }

  function openAccount(id: string) {
    setModule("accounts")
    setAccountId(id)
    setTicketId(null)
  }

  const showSub = module === "tickets" || module === "contacts" || module === "accounts" || module === "kb"
  const title = heading(module, index, ticketFilter, articleFilter, ticketId, contactId, accountId, articleId)

  return (
    <div className="zd">
      <header className="zd-top">
        <div className="zd-brand">
          <DeskMark />
          <span className="zd-wordmark">
            <span className="zd-zoho">Zoho</span> Desk
            <small>{org}</small>
          </span>
        </div>
        <form className="zd-search" role="search" onSubmit={(event) => event.preventDefault()}>
          <SearchIcon />
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={searchPlaceholder(module)}
            aria-label="Search"
          />
        </form>
        <div className="zd-top-icons" aria-hidden="true">
          <IconBell />
          <IconGear />
        </div>
        <div className="zd-user">
          <Avatar name={agentLabel} id={agent?.id ?? "agent"} />
          <span>{agentLabel}</span>
        </div>
      </header>
      <div className={showSub ? "zd-body" : "zd-body zd-body-wide"}>
        <nav className="zd-rail" aria-label="Zoho Desk">
          {rail.map((item) => {
            const Icon = item.icon
            const active = module === item.id
            return (
              <button
                key={item.id}
                type="button"
                className={active ? "is-active" : ""}
                aria-current={active ? "page" : undefined}
                onClick={() => openModule(item.id)}
              >
                <RailIcon>
                  <Icon />
                </RailIcon>
                {item.label}
              </button>
            )
          })}
        </nav>
        {showSub ? (
          <nav className="zd-sub" aria-label="Views">
            <Subnav
              module={module}
              index={index}
              ticketFilter={ticketFilter}
              articleFilter={articleFilter}
              onTicketFilter={(filter) => {
                setTicketFilter(filter)
                setTicketId(null)
              }}
              onArticleFilter={(filter) => {
                setArticleFilter(filter)
                setArticleId(null)
              }}
            />
          </nav>
        ) : null}
        <main className="zd-main">
          {module !== "home" && !isDetail(module, ticketId, contactId, accountId, articleId) ? (
            <header className="zd-list-head">
              <h1>{title}</h1>
              <span>{countLabel(module, index, ticketFilter, articleFilter, query)}</span>
            </header>
          ) : null}
          <Screen
            module={module}
            index={index}
            query={query}
            ticketFilter={ticketFilter}
            ticketId={ticketId}
            contactId={contactId}
            accountId={accountId}
            articleFilter={articleFilter}
            articleId={articleId}
            onOpenTicket={openTicket}
            onOpenContact={openContact}
            onOpenAccount={openAccount}
            onOpenArticle={setArticleId}
            onBackTickets={() => setTicketId(null)}
            onBackContacts={() => setContactId(null)}
            onBackAccounts={() => setAccountId(null)}
            onBackArticles={() => setArticleId(null)}
          />
        </main>
      </div>
    </div>
  )
}

function Screen(props: {
  module: Module
  index: DeskIndex
  query: string
  ticketFilter: TicketFilter
  ticketId: string | null
  contactId: string | null
  accountId: string | null
  articleFilter: ArticleFilter
  articleId: string | null
  onOpenTicket: (id: string) => void
  onOpenContact: (id: string) => void
  onOpenAccount: (id: string) => void
  onOpenArticle: (id: string) => void
  onBackTickets: () => void
  onBackContacts: () => void
  onBackAccounts: () => void
  onBackArticles: () => void
}) {
  switch (props.module) {
    case "home":
      return <Home index={props.index} query={props.query} onOpenTicket={props.onOpenTicket} />
    case "tickets":
      return props.ticketId ? (
        <TicketDetail
          index={props.index}
          ticketId={props.ticketId}
          onBack={props.onBackTickets}
          onOpenContact={props.onOpenContact}
          onOpenAccount={props.onOpenAccount}
        />
      ) : (
        <TicketList index={props.index} filter={props.ticketFilter} query={props.query} onOpen={props.onOpenTicket} />
      )
    case "contacts":
      return props.contactId ? (
        <ContactDetail
          index={props.index}
          contactId={props.contactId}
          onBack={props.onBackContacts}
          onOpenTicket={props.onOpenTicket}
          onOpenAccount={props.onOpenAccount}
        />
      ) : (
        <ContactList index={props.index} query={props.query} onOpen={props.onOpenContact} />
      )
    case "accounts":
      return props.accountId ? (
        <AccountDetail
          index={props.index}
          accountId={props.accountId}
          onBack={props.onBackAccounts}
          onOpenContact={props.onOpenContact}
          onOpenTicket={props.onOpenTicket}
        />
      ) : (
        <AccountList index={props.index} query={props.query} onOpen={props.onOpenAccount} />
      )
    case "kb":
      return props.articleId ? (
        <ArticleDetail index={props.index} articleId={props.articleId} onBack={props.onBackArticles} />
      ) : (
        <ArticleList index={props.index} filter={props.articleFilter} query={props.query} onOpen={props.onOpenArticle} />
      )
    case "agents":
      return <AgentList index={props.index} query={props.query} />
    default: {
      const neverModule: never = props.module
      return neverModule
    }
  }
}

function Home({
  index,
  query,
  onOpenTicket,
}: {
  index: DeskIndex
  query: string
  onOpenTicket: (id: string) => void
}) {
  const tickets = index.state.tickets ?? []
  const open = tickets.filter((ticket) => !isClosed(ticket))
  const mine = open.filter((ticket) => ticket.assigneeId === index.currentAgent()?.id)
  const shown = visibleTickets(index, { kind: "open" }, query).slice(0, 6)
  return (
    <div className="zd-home">
      <h1>Home</h1>
      <div className="zd-stats">
        <Stat label="Open tickets" value={open.length} />
        <Stat label="My open tickets" value={mine.length} />
        <Stat label="Unassigned" value={open.filter((ticket) => !ticket.assigneeId).length} />
        <Stat label="Contacts" value={(index.state.contacts ?? []).length} />
      </div>
      <section>
        <h2>Open tickets</h2>
        {shown.length === 0 ? (
          <p className="zd-muted">No open tickets.</p>
        ) : (
          <ul className="zd-home-list">
            {shown.map((ticket) => (
              <li key={ticket.id}>
                <button type="button" onClick={() => onOpenTicket(ticket.id)}>
                  <span className="zd-link">#{ticket.ticketNumber || ticket.id}</span>
                  <strong>{ticket.subject || "No subject"}</strong>
                  <em>{index.contactName(ticket.contactId)}</em>
                  <StatusText status={ticket.status} />
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  )
}

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <div className="zd-stat">
      <strong>{value}</strong>
      <span>{label}</span>
    </div>
  )
}

function Subnav({
  module,
  index,
  ticketFilter,
  articleFilter,
  onTicketFilter,
  onArticleFilter,
}: {
  module: Module
  index: DeskIndex
  ticketFilter: TicketFilter
  articleFilter: ArticleFilter
  onTicketFilter: (filter: TicketFilter) => void
  onArticleFilter: (filter: ArticleFilter) => void
}) {
  if (module === "tickets") {
    return (
      <>
        <p>Views</p>
        {ticketViews.map((filter) => (
          <FilterButton
            key={filter.kind}
            active={sameFilter(filter, ticketFilter)}
            label={ticketViewLabel(filter, index)}
            count={visibleTickets(index, filter, "").length}
            onClick={() => onTicketFilter(filter)}
          />
        ))}
        {(index.state.departments ?? []).length > 0 ? <p>Departments</p> : null}
        {(index.state.departments ?? []).map((department) => {
          const filter: TicketFilter = { kind: "department", id: department.id }
          return (
            <FilterButton
              key={department.id}
              active={sameFilter(filter, ticketFilter)}
              label={department.name || "Department"}
              count={visibleTickets(index, filter, "").length}
              onClick={() => onTicketFilter(filter)}
            />
          )
        })}
      </>
    )
  }
  if (module === "kb") {
    const filters: { id: ArticleFilter; label: string }[] = [
      { id: "published", label: "Published" },
      { id: "draft", label: "Drafts" },
      { id: "all", label: "All articles" },
    ]
    return (
      <>
        <p>Knowledge Base</p>
        {filters.map((filter) => (
          <FilterButton
            key={filter.id}
            active={articleFilter === filter.id}
            label={filter.label}
            count={visibleArticles(index, filter.id, "").length}
            onClick={() => onArticleFilter(filter.id)}
          />
        ))}
      </>
    )
  }
  return (
    <>
      <p>{module === "contacts" ? "Contacts" : "Accounts"}</p>
      <FilterButton
        active
        label={module === "contacts" ? "All Contacts" : "All Accounts"}
        count={module === "contacts" ? (index.state.contacts ?? []).length : (index.state.accounts ?? []).length}
        onClick={() => undefined}
      />
    </>
  )
}

function FilterButton({
  active,
  label,
  count,
  onClick,
}: {
  active: boolean
  label: string
  count: number
  onClick: () => void
}) {
  return (
    <button type="button" className={active ? "is-active" : ""} onClick={onClick}>
      <span>{label}</span>
      <em>{count}</em>
    </button>
  )
}

function sameFilter(left: TicketFilter, right: TicketFilter): boolean {
  if (left.kind !== right.kind) return false
  if (left.kind === "department" && right.kind === "department") return left.id === right.id
  return true
}

function isDetail(
  module: Module,
  ticketId: string | null,
  contactId: string | null,
  accountId: string | null,
  articleId: string | null,
): boolean {
  switch (module) {
    case "tickets":
      return ticketId !== null
    case "contacts":
      return contactId !== null
    case "accounts":
      return accountId !== null
    case "kb":
      return articleId !== null
    case "home":
    case "agents":
      return false
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

function heading(
  module: Module,
  index: DeskIndex,
  ticketFilter: TicketFilter,
  articleFilter: ArticleFilter,
  ticketId: string | null,
  contactId: string | null,
  accountId: string | null,
  articleId: string | null,
): string {
  if (isDetail(module, ticketId, contactId, accountId, articleId)) return ""
  switch (module) {
    case "home":
      return "Home"
    case "tickets":
      return ticketViewLabel(ticketFilter, index)
    case "contacts":
      return "All Contacts"
    case "accounts":
      return "All Accounts"
    case "kb":
      if (articleFilter === "published") return "Published articles"
      if (articleFilter === "draft") return "Draft articles"
      return "All articles"
    case "agents":
      return "Agents"
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

function countLabel(
  module: Module,
  index: DeskIndex,
  ticketFilter: TicketFilter,
  articleFilter: ArticleFilter,
  query: string,
): string {
  switch (module) {
    case "home":
      return ""
    case "tickets":
      return recordCount(visibleTickets(index, ticketFilter, query).length)
    case "contacts":
      return recordCount(visibleContacts(index, query).length)
    case "accounts":
      return recordCount(visibleAccounts(index, query).length)
    case "kb":
      return recordCount(visibleArticles(index, articleFilter, query).length)
    case "agents":
      return recordCount(
        (index.state.agents ?? []).filter((agent) => {
          const needle = query.trim().toLowerCase()
          if (!needle) return true
          const name = `${agent.firstName ?? ""} ${agent.lastName ?? ""}`
          return [name, agent.emailId, agent.roleName].some((part) => (part ?? "").toLowerCase().includes(needle))
        }).length,
      )
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}

function recordCount(count: number): string {
  return `${count} ${count === 1 ? "record" : "records"}`
}

function searchPlaceholder(module: Module): string {
  switch (module) {
    case "home":
    case "tickets":
      return "Search tickets"
    case "contacts":
      return "Search contacts"
    case "accounts":
      return "Search accounts"
    case "kb":
      return "Search articles"
    case "agents":
      return "Search agents"
    default: {
      const neverModule: never = module
      return neverModule
    }
  }
}
