import type {
  LoadedScenario,
  SandboxUIConfig,
  ScenarioDocument,
} from "./types.ts"

const bootstrapId = "fabricate-sandbox-ui"

export function configFrom(embedded: unknown, search: string): SandboxUIConfig {
  const record = asRecord(embedded)
  const text = (key: string) => {
    const value = record?.[key]
    return typeof value === "string" ? value : ""
  }
  const params = new URLSearchParams(search.startsWith("?") ? search.slice(1) : search)
  const scenario = text("scenario") || params.get("scenario") || ""
  const resource = text("resource")
  const documentURL =
    text("documentURL") ||
    (scenario ? `/api/scenarios/${encodeURIComponent(scenario)}/document` : "")
  return {
    resource,
    displayName: text("displayName") || resource || "Sandbox",
    scenario,
    documentURL,
    sandbox: params.get("sandbox") || "",
    service: params.get("service") || "",
  }
}

export function readConfig(): SandboxUIConfig {
  const script = document.getElementById(bootstrapId)
  let embedded: unknown = {}
  if (script?.textContent) {
    try {
      embedded = JSON.parse(script.textContent) as unknown
    } catch {
      embedded = {}
    }
  }
  return configFrom(embedded, window.location.search)
}

export function documentFromPayload<TState>(payload: unknown): ScenarioDocument<TState> {
  const record = asRecord(payload)
  const candidate = record && isDocument(record.document) ? record.document : payload
  if (!isDocument(candidate)) {
    throw new Error("Scenario document is missing")
  }
  return candidate as ScenarioDocument<TState>
}

export function liveDocument<TState>(
  payload: unknown,
  service: string,
  resource: string,
): ScenarioDocument<TState> {
  const services = asRecord(asRecord(payload)?.services)
  const raw = services?.[service]
  if (!raw) {
    throw new Error("This sandbox has no matching service")
  }
  const document = documentFromPayload<TState>(raw)
  if (resource && document.$resource !== resource) {
    throw new Error("This service is a different resource")
  }
  return document
}

export async function loadScenario<TState>(
  fetchImpl: typeof fetch = fetch,
): Promise<LoadedScenario<TState>> {
  const config = readConfig()
  if (config.sandbox && config.service) {
    const response = await fetchImpl(
      `/api/sessions/${encodeURIComponent(config.sandbox)}/state`,
      { credentials: "same-origin", headers: { accept: "application/json" } },
    )
    if (!response.ok) {
      throw new Error("Could not read the running sandbox")
    }
    const payload: unknown = await response.json()
    return {
      document: liveDocument<TState>(payload, config.service, config.resource),
      live: true,
    }
  }
  if (!config.documentURL) {
    throw new Error("This page has no scenario")
  }
  const response = await fetchImpl(config.documentURL, {
    credentials: "same-origin",
    headers: { accept: "application/json" },
  })
  if (!response.ok) {
    throw new Error("Could not read this scenario")
  }
  const payload: unknown = await response.json()
  const document = documentFromPayload<TState>(payload)
  if (config.resource && document.$resource !== config.resource) {
    throw new Error("This scenario belongs to a different resource")
  }
  return { document, live: false }
}

function asRecord(value: unknown): Record<string, unknown> | null {
  if (!value || typeof value !== "object" || Array.isArray(value)) return null
  return value as Record<string, unknown>
}

function isDocument(value: unknown): value is ScenarioDocument<unknown> {
  const record = asRecord(value)
  if (!record) return false
  return (
    typeof record.$id === "string" &&
    typeof record.$resource === "string" &&
    !!record.state &&
    typeof record.state === "object" &&
    !Array.isArray(record.state)
  )
}
