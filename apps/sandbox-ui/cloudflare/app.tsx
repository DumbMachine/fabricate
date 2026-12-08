import { useEffect, useState } from "react"
import { includesQuery } from "@fabricate/sandbox-ui"
import type { CloudflareSection, CloudflareState } from "./types.ts"

const labels: { id: CloudflareSection; label: string }[] = [
  { id: "zones", label: "Websites" },
  { id: "workers", label: "Workers" },
  { id: "kv", label: "KV" },
]

export function CloudflareApp({ state }: { state: CloudflareState }) {
  const [section, setSection] = useState<CloudflareSection>("zones")
  const [query, setQuery] = useState("")
  const [zoneId, setZoneId] = useState<string | null>(null)
  useEffect(() => {
    document.title = "Cloudflare"
  }, [])
  const account = state.accounts?.[0]?.name || "Account"
  return (
    <div className="cf">
      <header>
        <strong>Cloudflare</strong>
        <span>{account}</span>
        <form role="search" onSubmit={(event) => event.preventDefault()}>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search" aria-label="Search" />
        </form>
      </header>
      <div className="cf-body">
        <nav>
          {labels.map((item) => (
            <button
              key={item.id}
              type="button"
              className={section === item.id ? "is-active" : ""}
              onClick={() => {
                setSection(item.id)
                setZoneId(null)
              }}
            >
              {item.label}
            </button>
          ))}
        </nav>
        <main>
          {section === "zones" ? <Zones state={state} query={query} zoneId={zoneId} onOpen={setZoneId} /> : null}
          {section === "workers" ? <Workers state={state} query={query} /> : null}
          {section === "kv" ? <Namespaces state={state} query={query} /> : null}
        </main>
      </div>
    </div>
  )
}

function Zones({
  state,
  query,
  zoneId,
  onOpen,
}: {
  state: CloudflareState
  query: string
  zoneId: string | null
  onOpen: (id: string | null) => void
}) {
  const zones = (state.zones ?? []).filter((zone) => includesQuery(query, [zone.name, zone.status, zone.description]))
  const zone = zones.find((item) => item.id === zoneId) ?? (state.zones ?? []).find((item) => item.id === zoneId) ?? null
  if (zone) {
    const records = (state.dns_records ?? []).filter(
      (record) => record.zone_id === zone.id && includesQuery(query, [record.type, record.name, record.content]),
    )
    return (
      <>
        <button type="button" className="cf-back" onClick={() => onOpen(null)}>Websites</button>
        <h1>{zone.name}</h1>
        <p>{zone.description}</p>
        {records.length === 0 ? <p>No DNS records for this zone.</p> : null}
        <table>
          <thead><tr><th>Type</th><th>Name</th><th>Content</th><th>TTL</th></tr></thead>
          <tbody>
            {records.map((record) => (
              <tr key={record.id}><td>{record.type}</td><td>{record.name}</td><td>{record.content}</td><td>{record.ttl}</td></tr>
            ))}
          </tbody>
        </table>
      </>
    )
  }
  if (zones.length === 0) return <p>{query ? "No websites match." : "No websites yet."}</p>
  return (
    <table>
      <thead><tr><th>Domain</th><th>Status</th><th>Type</th></tr></thead>
      <tbody>
        {zones.map((item) => (
          <tr key={item.id}>
            <td><button type="button" onClick={() => onOpen(item.id)}>{item.name}</button></td>
            <td><span className={item.status === "active" ? "is-ok" : "is-wait"}>{item.status}</span></td>
            <td>{item.type}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Workers({ state, query }: { state: CloudflareState; query: string }) {
  const scripts = (state.scripts ?? []).filter((script) => includesQuery(query, [script.name, script.id]))
  if (scripts.length === 0) return <p>{query ? "No workers match." : "No workers yet."}</p>
  return (
    <ul>
      {scripts.map((script) => (
        <li key={script.id}><strong>{script.name}</strong></li>
      ))}
    </ul>
  )
}

function Namespaces({ state, query }: { state: CloudflareState; query: string }) {
  const rows = (state.namespaces ?? []).filter((item) => includesQuery(query, [item.title, item.id]))
  if (rows.length === 0) return <p>{query ? "No namespaces match." : "No KV namespaces yet."}</p>
  return (
    <ul>
      {rows.map((item) => (
        <li key={item.id}><strong>{item.title}</strong></li>
      ))}
    </ul>
  )
}
