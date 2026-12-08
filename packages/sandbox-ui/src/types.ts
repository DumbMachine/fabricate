// ScenarioDocument is the immutable Fabricate scenario envelope. Product UIs
// render `state`. They do not invent a second data model.
export type ScenarioDocument<TState> = {
  $contract: string
  $contractVersion: number
  $id: string
  $resource: string
  $resourceVersion: string
  state: TState
}

// SandboxUIConfig is the bootstrap the console injects into each app page.
export type SandboxUIConfig = {
  resource: string
  displayName: string
  scenario: string
  documentURL: string
  sandbox: string
  service: string
}

export type LoadedScenario<TState> = {
  document: ScenarioDocument<TState>
  live: boolean
}
