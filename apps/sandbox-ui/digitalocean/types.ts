export type Droplet = {
  id: string
  name?: string
  region?: string
  status?: string
  size?: string
  tags?: string[]
}
export type Volume = { id: string; name?: string; droplet_id?: string; size_gigabytes?: number; region?: string }
export type Domain = { id: string; name?: string; ttl?: number }
export type SshKey = { id: string; name?: string; fingerprint?: string }
export type DigitalOceanState = {
  droplets?: Droplet[]
  volumes?: Volume[]
  domains?: Domain[]
  keys?: SshKey[]
}
export type DigitalOceanSection = "droplets" | "volumes" | "domains" | "keys"
