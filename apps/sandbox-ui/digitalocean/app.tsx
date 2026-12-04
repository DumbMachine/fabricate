import { useEffect, useState } from "react"
import { includesQuery } from "@fabricate/sandbox-ui"
import type { DigitalOceanSection, DigitalOceanState, Droplet } from "./types.ts"

const labels: { id: DigitalOceanSection; label: string }[] = [
  { id: "droplets", label: "Droplets" },
  { id: "volumes", label: "Volumes" },
  { id: "domains", label: "Domains" },
  { id: "keys", label: "SSH keys" },
]

export function DigitalOceanApp({ state }: { state: DigitalOceanState }) {
  const [section, setSection] = useState<DigitalOceanSection>("droplets")
  const [query, setQuery] = useState("")
  const [dropletId, setDropletId] = useState<string | null>(null)
  useEffect(() => {
    document.title = "DigitalOcean"
  }, [])
  return (
    <div className="do">
      <header>
        <strong>DigitalOcean</strong>
        <form role="search" onSubmit={(event) => event.preventDefault()}>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search" aria-label="Search" />
        </form>
      </header>
      <div className="do-body">
        <nav>
          {labels.map((item) => (
            <button key={item.id} type="button" className={section === item.id ? "is-active" : ""} onClick={() => setSection(item.id)}>
              {item.label}
            </button>
          ))}
        </nav>
        <main>
          {section === "droplets" ? <Droplets state={state} query={query} dropletId={dropletId} onOpen={setDropletId} /> : null}
          {section === "volumes" ? <Volumes state={state} query={query} /> : null}
          {section === "domains" ? <Domains state={state} query={query} /> : null}
          {section === "keys" ? <Keys state={state} query={query} /> : null}
        </main>
      </div>
    </div>
  )
}

function Droplets({
  state,
  query,
  dropletId,
  onOpen,
}: {
  state: DigitalOceanState
  query: string
  dropletId: string | null
  onOpen: (id: string | null) => void
}) {
  const droplets = (state.droplets ?? []).filter((droplet) => includesQuery(query, [droplet.name, droplet.region, droplet.status, ...(droplet.tags ?? [])]))
  const open = (state.droplets ?? []).find((droplet) => droplet.id === dropletId) ?? null
  if (open) return <DropletDetail state={state} droplet={open} onBack={() => onOpen(null)} />
  if (droplets.length === 0) return <p>{query ? "No droplets match." : "No droplets yet."}</p>
  return (
    <table>
      <thead><tr><th>Name</th><th>Status</th><th>Region</th><th>Size</th></tr></thead>
      <tbody>
        {droplets.map((droplet) => (
          <tr key={droplet.id}>
            <td><button type="button" onClick={() => onOpen(droplet.id)}>{droplet.name}</button></td>
            <td><span className={droplet.status === "active" ? "is-on" : "is-off"}>{droplet.status}</span></td>
            <td>{droplet.region}</td>
            <td>{droplet.size}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function DropletDetail({ state, droplet, onBack }: { state: DigitalOceanState; droplet: Droplet; onBack: () => void }) {
  const volumes = (state.volumes ?? []).filter((volume) => volume.droplet_id === droplet.id)
  return (
    <article>
      <button type="button" className="do-back" onClick={onBack}>Droplets</button>
      <h1>{droplet.name}</h1>
      <p>{droplet.region} · {droplet.size} · {droplet.status}</p>
      <h2>Volumes</h2>
      {volumes.length === 0 ? <p>No volumes attached.</p> : null}
      <ul>
        {volumes.map((volume) => (
          <li key={volume.id}>{volume.name} · {volume.size_gigabytes} GiB</li>
        ))}
      </ul>
    </article>
  )
}

function Volumes({ state, query }: { state: DigitalOceanState; query: string }) {
  const rows = (state.volumes ?? []).filter((volume) => includesQuery(query, [volume.name, volume.region]))
  if (rows.length === 0) return <p>{query ? "No volumes match." : "No volumes yet."}</p>
  return (
    <table>
      <thead><tr><th>Name</th><th>Size</th><th>Region</th><th>Droplet</th></tr></thead>
      <tbody>
        {rows.map((volume) => (
          <tr key={volume.id}>
            <td>{volume.name}</td>
            <td>{volume.size_gigabytes} GiB</td>
            <td>{volume.region}</td>
            <td>{state.droplets?.find((droplet) => droplet.id === volume.droplet_id)?.name || "—"}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Domains({ state, query }: { state: DigitalOceanState; query: string }) {
  const rows = (state.domains ?? []).filter((domain) => includesQuery(query, [domain.name]))
  if (rows.length === 0) return <p>{query ? "No domains match." : "No domains yet."}</p>
  return (
    <ul>
      {rows.map((domain) => <li key={domain.id}><strong>{domain.name}</strong><span>TTL {domain.ttl}</span></li>)}
    </ul>
  )
}

function Keys({ state, query }: { state: DigitalOceanState; query: string }) {
  const rows = (state.keys ?? []).filter((key) => includesQuery(query, [key.name, key.fingerprint]))
  if (rows.length === 0) return <p>{query ? "No keys match." : "No SSH keys yet."}</p>
  return (
    <ul>
      {rows.map((key) => <li key={key.id}><strong>{key.name}</strong><span>{key.fingerprint}</span></li>)}
    </ul>
  )
}
