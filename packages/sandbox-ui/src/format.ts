const timestamp = new Intl.DateTimeFormat("en-GB", {
  day: "2-digit",
  month: "short",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hour12: true,
  timeZone: "UTC",
})

const dateOnly = new Intl.DateTimeFormat("en-GB", {
  day: "2-digit",
  month: "short",
  year: "numeric",
  timeZone: "UTC",
})

export function formatTimestamp(value: string | undefined): string {
  if (!value) return "—"
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return timestamp.format(date).replace(",", "")
}

export function formatDate(value: string | undefined): string {
  if (!value) return "—"
  const date = new Date(value.length <= 10 ? `${value}T00:00:00Z` : value)
  if (Number.isNaN(date.getTime())) return value
  return dateOnly.format(date)
}

export function formatMoney(amount: number | undefined, currency = "USD"): string {
  if (amount === undefined || Number.isNaN(amount)) return "—"
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency,
    maximumFractionDigits: 0,
  }).format(amount)
}

export function personName(
  first: string | undefined,
  last: string | undefined,
  fallback = "—",
): string {
  const name = [first, last].filter((part) => part && part.trim() !== "").join(" ")
  return name || fallback
}

export function initials(name: string): string {
  const parts = name
    .split(/\s+/)
    .map((part) => part.trim())
    .filter((part) => part !== "" && part !== "—")
  if (parts.length === 0) return "?"
  const letters = parts.slice(0, 2).map((part) => part.slice(0, 1).toUpperCase())
  return letters.join("")
}

const avatarColors = ["#0a73eb", "#0f9d78", "#d97706", "#7c3aed", "#e11d48", "#0891b2"]

export function avatarColor(key: string): string {
  return avatarColors[avatarIndex(key)] ?? avatarColors[0]
}

// avatarTone is a CSS class suffix. Product pages forbid inline styles, so
// avatars pick a class instead of a background declaration.
export function avatarTone(key: string): string {
  return String(avatarIndex(key))
}

function avatarIndex(key: string): number {
  let hash = 0
  for (let i = 0; i < key.length; i += 1) {
    hash = (hash + key.charCodeAt(i) * (i + 1)) % avatarColors.length
  }
  return hash
}

export function includesQuery(query: string, parts: Array<string | undefined>): boolean {
  const needle = query.trim().toLowerCase()
  if (!needle) return true
  return parts.some((part) => (part ?? "").toLowerCase().includes(needle))
}
