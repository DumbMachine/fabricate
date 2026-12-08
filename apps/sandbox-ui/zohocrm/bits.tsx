import type { ReactNode } from "react"
import { avatarTone, initials } from "@fabricate/sandbox-ui"

export function CrmMark() {
  return (
    <svg className="crm-mark" viewBox="0 0 32 32" aria-hidden="true">
      <rect width="32" height="32" rx="8" fill="#1b6ce0" />
      <rect x="7" y="17" width="4.5" height="8" rx="1" fill="#fff" />
      <rect x="13.75" y="12" width="4.5" height="13" rx="1" fill="#fff" />
      <rect x="20.5" y="7" width="4.5" height="18" rx="1" fill="#fff" />
    </svg>
  )
}

export function SearchIcon() {
  return (
    <svg viewBox="0 0 20 20" aria-hidden="true">
      <circle cx="8.5" cy="8.5" r="5.25" fill="none" stroke="currentColor" strokeWidth="1.6" />
      <path d="M12.5 12.5 17 17" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
    </svg>
  )
}

export function IconHome() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="#1b6ce0" d="M4 10.5 12 4l8 6.5V20a1 1 0 0 1-1 1h-5v-6H10v6H5a1 1 0 0 1-1-1v-9.5z" />
    </svg>
  )
}

export function IconLead() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <circle cx="12" cy="8" r="3.2" fill="#e07a1b" />
      <path fill="#e07a1b" d="M6.2 18.5c.4-2.8 2.7-4.3 5.8-4.3s5.4 1.5 5.8 4.3v.7H6.2v-.7z" />
    </svg>
  )
}

export function IconContact() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <circle cx="12" cy="8" r="3.2" fill="#1b6ce0" />
      <path fill="#1b6ce0" d="M6.2 18.5c.4-2.8 2.7-4.3 5.8-4.3s5.4 1.5 5.8 4.3v.7H6.2v-.7z" />
    </svg>
  )
}

export function IconAccount() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="#7c3aed" d="M5 20V5.5A1.5 1.5 0 0 1 6.5 4h7A1.5 1.5 0 0 1 15 5.5V20h2v-7h2.2v7H21v1.4H3V20h2zm2.2-11h2.2V6.8H7.2V9zm0 3.2h2.2v-2H7.2v2zm4.4-3.2h2.2V6.8h-2.2V9zm0 3.2h2.2v-2h-2.2v2z" />
    </svg>
  )
}

export function IconDeal() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="#12805c" d="M12 3.5 14.2 8l5 .7-3.6 3.5.9 5.1L12 15.8 7.5 17.3l.9-5.1L4.8 8.7 9.8 8 12 3.5z" />
    </svg>
  )
}

export function IconTask() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <rect x="5" y="4" width="14" height="16" rx="2" fill="#d14343" />
      <path d="m8.2 12.2 2.2 2.2 5-5" fill="none" stroke="#fff" strokeWidth="1.7" strokeLinecap="round" />
    </svg>
  )
}

export function Avatar({ name, id }: { name: string; id: string }) {
  return (
    <span className={`crm-avatar crm-avatar-${avatarTone(id || name)}`} aria-hidden="true">
      {initials(name)}
    </span>
  )
}

export function Empty({ children }: { children: string }) {
  return <p className="crm-empty">{children}</p>
}

export function RecordFrame({
  onBack,
  backLabel,
  title,
  subtitle,
  avatarId,
  fields,
  children,
}: {
  onBack: () => void
  backLabel: string
  title: string
  subtitle?: string
  avatarId: string
  fields: { label: string; value: ReactNode }[]
  children?: ReactNode
}) {
  return (
    <article className="crm-record">
      <button type="button" className="crm-back" onClick={onBack}>
        {backLabel}
      </button>
      <header>
        <Avatar name={title} id={avatarId} />
        <div>
          <h1>{title}</h1>
          {subtitle ? <p>{subtitle}</p> : null}
        </div>
      </header>
      <dl>
        {fields.map((field) => (
          <div key={field.label}>
            <dt>{field.label}</dt>
            <dd>{field.value}</dd>
          </div>
        ))}
      </dl>
      {children}
    </article>
  )
}
