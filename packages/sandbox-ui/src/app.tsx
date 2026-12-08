import { useEffect, useState, type ReactNode } from "react"
import { loadScenario, readConfig } from "./load.ts"
import type { LoadedScenario } from "./types.ts"

type Status<TState> =
  | { kind: "loading" }
  | { kind: "error"; message: string }
  | { kind: "ready"; loaded: LoadedScenario<TState> }

// SandboxApp loads the scenario document for this page and renders the
// product. Seeded pages use the catalog document. A running sandbox passes
// ?sandbox=&service= and the same component reads that service's live state.
export function SandboxApp<TState>({
  render,
}: {
  render: (loaded: LoadedScenario<TState>) => ReactNode
}) {
  const [status, setStatus] = useState<Status<TState>>({ kind: "loading" })
  const displayName = readConfig().displayName

  useEffect(() => {
    let cancelled = false
    loadScenario<TState>()
      .then((loaded) => {
        if (!cancelled) setStatus({ kind: "ready", loaded })
      })
      .catch((error: unknown) => {
        if (!cancelled) {
          setStatus({
            kind: "error",
            message: error instanceof Error ? error.message : "Could not load scenario",
          })
        }
      })
    return () => {
      cancelled = true
    }
  }, [])

  switch (status.kind) {
    case "loading":
      return <p className="sandbox-ui-status">Loading {displayName}…</p>
    case "error":
      return (
        <p className="sandbox-ui-status" role="alert">
          {status.message}
        </p>
      )
    case "ready":
      return render(status.loaded)
    default: {
      const neverStatus: never = status
      return neverStatus
    }
  }
}
