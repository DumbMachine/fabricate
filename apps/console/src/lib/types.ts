export type StartKind = "environment" | "scenario"
export type SandboxKind = StartKind | "composition"
export type AuthSession = { required: boolean; authenticated: boolean }

export type ConsoleConfig = {
  proxy: boolean
  durable: boolean
  maxSandboxes: number
  maxServicesPerSandbox: number
  operator: boolean
  project: {
    id: string
    maxSandboxes: number
    defaultTTLSeconds: number
    maxTTLSeconds: number
  }
  publicUrl?: string
}

export type CatalogService = {
  name: string
  resource: string
  displayName: string
  scenario: string
  providerHosts: string[]
}

export type CatalogEnvironment = {
  name: string
  label: string
  services: CatalogService[]
}

export type CatalogScenario = {
  id: string
  resource: string
  displayName: string
  name: string
  description: string
  resourceVersion: string
  providerHosts: string[]
  appUrl?: string
  appName?: string
  runnable?: boolean
}

export type Catalog = {
  environments: CatalogEnvironment[]
  scenarios: CatalogScenario[]
}

export type ScenarioScalar = {
  key: string
  value: string
}

export type ScenarioCollection = {
  key: string
  total: number
  shown: number
  columns: string[]
  rows: Record<string, string>[]
}

export type ScenarioView = {
  id: string
  resource: string
  displayName: string
  name: string
  description: string
  resourceVersion: string
  providerHosts: string[]
  scalars: ScenarioScalar[]
  collections: ScenarioCollection[]
  appUrl?: string
  appName?: string
  runnable?: boolean
}

export type Variable = {
  name: string
  value: string
}

export type SessionService = {
  name: string
  resource: string
  displayName: string
  scenario: string
  url: string
  token: string
  urlVariable: string
  tokenVariable: string
  providerHosts: string[]
  appUrl?: string
}

export type ProxyConnection = {
  url: string
  caPath: string
  hosts: string[]
}

export type RequestLogEntry = {
  timestamp: string
  service: string
  method: string
  path: string
  status: number
  durationMs: number
  error?: string
}

export type RequestLogView = {
  id: string
  entries: RequestLogEntry[]
  truncated: boolean
}

export type Session = {
  id: string
  project: string
  expiresAt?: string
  name: string
  label: string
  kind: SandboxKind
  status: string
  proxy: boolean
  startedAt: string
  requestLog: string
  logs?: string
  services: SessionService[]
  variables: Variable[]
  proxyConnection?: ProxyConnection
  connectShell: string
  agentPrompt: string
  anchored: boolean
}
