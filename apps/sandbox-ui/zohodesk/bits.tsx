import { avatarTone, initials } from "@fabricate/sandbox-ui"

export function Avatar({ name, id }: { name: string; id: string }) {
  return (
    <span className={`zd-avatar zd-avatar-${avatarTone(id || name)}`} aria-hidden="true">
      {initials(name)}
    </span>
  )
}

export function Empty({ children }: { children: string }) {
  return <p className="zd-empty">{children}</p>
}

export function statusTone(status: string | undefined): string {
  const value = (status ?? "").toLowerCase()
  if (value === "open") return "open"
  if (value.includes("hold")) return "hold"
  if (value === "closed") return "closed"
  if (value.includes("escalat")) return "escalated"
  return "neutral"
}

export function StatusText({ status }: { status?: string }) {
  return (
    <span className={`zd-status zd-status-${statusTone(status)}`}>
      <span className="zd-dot" />
      {status || "—"}
    </span>
  )
}
