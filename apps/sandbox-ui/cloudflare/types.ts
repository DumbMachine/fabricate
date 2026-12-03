export type CloudflareZone = {
  id: string
  name?: string
  status?: string
  type?: string
  description?: string
  account?: { id?: string }
}
export type CloudflareDns = { id: string; zone_id?: string; type?: string; name?: string; content?: string; ttl?: number }
export type CloudflareScript = { id: string; name?: string; account_id?: string }
export type CloudflareNamespace = { id: string; title?: string; account_id?: string }
export type CloudflareAccount = { id: string; name?: string }
export type CloudflareState = {
  accounts?: CloudflareAccount[]
  zones?: CloudflareZone[]
  dns_records?: CloudflareDns[]
  scripts?: CloudflareScript[]
  namespaces?: CloudflareNamespace[]
}
export type CloudflareSection = "zones" | "workers" | "kv"
