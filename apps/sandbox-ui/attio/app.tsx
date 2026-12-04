import { useEffect, useMemo, useState } from "react"
import { attributeEntries, memberLabel, objectLabel, recordId, recordSubtitle, recordTitle, visibleRecords } from "./data.ts"
import type { AttioRecord, AttioState } from "./types.ts"

export function AttioApp({ state }: { state: AttioState }) {
  const objects = state.objects ?? []
  const [object, setObject] = useState(objects[0]?.api_slug ?? "companies")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState<string | null>(null)
  const rows = useMemo(() => visibleRecords(state, object, query), [state, object, query])
  const open = rows.find((record) => recordId(record) === selected) ?? null
  const current = objects.find((item) => item.api_slug === object)

  useEffect(() => {
    document.title = `${objectLabel(current, object)} - Attio`
  }, [current, object])

  function openObject(slug: string) {
    setObject(slug)
    setSelected(null)
    setQuery("")
  }

  return (
    <div className="at">
      <aside>
        <div className="at-brand">
          <span aria-hidden="true" />
          Attio
        </div>
        <nav aria-label="Attio">
          {objects.length === 0 ? <p>No objects</p> : null}
          {objects.map((item) => (
            <button
              key={item.api_slug}
              type="button"
              className={object === item.api_slug ? "is-active" : ""}
              aria-current={object === item.api_slug ? "page" : undefined}
              onClick={() => openObject(item.api_slug)}
            >
              {objectLabel(item, item.api_slug)}
            </button>
          ))}
        </nav>
      </aside>
      <div className="at-main">
        <header>
          <h1>{objectLabel(current, object)}</h1>
          <form role="search" onSubmit={(event) => event.preventDefault()}>
            <input
              value={query}
              onChange={(event) => {
                setQuery(event.target.value)
                setSelected(null)
              }}
              placeholder="Search records"
              aria-label="Search records"
            />
          </form>
          <em>{memberLabel(state)}</em>
        </header>
        {open ? (
          <RecordView record={open} onBack={() => setSelected(null)} />
        ) : (
          <RecordTable rows={rows} query={query} onOpen={(id) => setSelected(id)} />
        )}
      </div>
    </div>
  )
}

function RecordTable({
  rows,
  query,
  onOpen,
}: {
  rows: AttioRecord[]
  query: string
  onOpen: (id: string) => void
}) {
  if (rows.length === 0) {
    return <p className="at-empty">{query ? "No records match this search." : "No records yet."}</p>
  }
  return (
    <table>
      <thead>
        <tr>
          <th>Name</th>
          <th>Detail</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((record) => (
          <tr key={recordId(record)} onClick={() => onOpen(recordId(record))}>
            <td>{recordTitle(record)}</td>
            <td>{recordSubtitle(record)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function RecordView({ record, onBack }: { record: AttioRecord; onBack: () => void }) {
  return (
    <article className="at-record">
      <button type="button" onClick={onBack}>
        All records
      </button>
      <h2>{recordTitle(record)}</h2>
      <dl>
        {attributeEntries(record).map((entry) => (
          <div key={entry.key}>
            <dt>{entry.key}</dt>
            <dd>{entry.value}</dd>
          </div>
        ))}
      </dl>
    </article>
  )
}
