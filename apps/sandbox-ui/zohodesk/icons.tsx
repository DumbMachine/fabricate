import type { ReactNode } from "react"

export function DeskMark() {
  return (
    <svg className="zd-mark" viewBox="0 0 32 32" aria-hidden="true">
      <rect width="32" height="32" rx="8" fill="#0a73eb" />
      <path
        fill="#fff"
        d="M9 14.5a7 7 0 0 1 14 0V16h-2.2v-1.5a4.8 4.8 0 0 0-9.6 0V20H9v-5.5zm-1.2 2.2h3.4V22a1.6 1.6 0 0 1-1.6 1.6h-.2a1.6 1.6 0 0 1-1.6-1.6v-5.3zm13 0H24.2V22a1.6 1.6 0 0 1-1.6 1.6h-.2a1.6 1.6 0 0 1-1.6-1.6v-5.3z"
      />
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
      <path fill="currentColor" d="M4 10.5 12 4l8 6.5V20a1 1 0 0 1-1 1h-5v-6H10v6H5a1 1 0 0 1-1-1v-9.5z" />
    </svg>
  )
}

export function IconTicket() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M4 7.5A1.5 1.5 0 0 1 5.5 6h13A1.5 1.5 0 0 1 20 7.5V10a2 2 0 0 0 0 4v2.5a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 16.5V14a2 2 0 0 0 0-4V7.5z"
      />
    </svg>
  )
}

export function IconBook() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M6 4.5h11.2A1.8 1.8 0 0 1 19 6.3V19.2a.8.8 0 0 1-.8.8H7.2A2.2 2.2 0 0 1 5 17.8V6.2A1.7 1.7 0 0 1 6 4.5zm1.2 2v10.2c.3-.1.7-.2 1-.2H17V6.5H7.2z"
      />
    </svg>
  )
}

export function IconPerson() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M12 12.2a3.6 3.6 0 1 0-3.6-3.6A3.6 3.6 0 0 0 12 12.2zm0 1.6c-3.2 0-6.4 1.6-6.4 3.6v1.1h12.8v-1.1c0-2-3.2-3.6-6.4-3.6z"
      />
    </svg>
  )
}

export function IconBuilding() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M5 20V5.5A1.5 1.5 0 0 1 6.5 4h7A1.5 1.5 0 0 1 15 5.5V20h2v-7h2.2v7H21v1.4H3V20h2zm2.2-11h2.2V6.8H7.2V9zm0 3.2h2.2v-2H7.2v2zm4.4-3.2h2.2V6.8h-2.2V9zm0 3.2h2.2v-2h-2.2v2zM7.2 16.6h2.2v-2H7.2v2zm4.4 0h2.2v-2h-2.2v2z" />
    </svg>
  )
}

export function IconTeam() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M9 11.2a2.7 2.7 0 1 0-2.7-2.7A2.7 2.7 0 0 0 9 11.2zm6.2.3a2.3 2.3 0 1 0-2.3-2.3 2.3 2.3 0 0 0 2.3 2.3zM3.8 17.8c.2-2.2 2.4-3.6 5.2-3.6s5 1.4 5.2 3.6v1H3.8v-1zm8.7-.2c.3-1.6 1.6-2.6 3.5-2.6 2.2 0 4 1.1 4.2 2.8v1h-7.4l-.3-1.2z"
      />
    </svg>
  )
}

export function IconBell() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M12 4.2a5.2 5.2 0 0 0-5.2 5.2v2.4L5 14.6v1.2h14v-1.2l-1.8-2.8V9.4A5.2 5.2 0 0 0 12 4.2zM10.2 17.2a1.8 1.8 0 0 0 3.6 0h-3.6z"
      />
    </svg>
  )
}

export function IconGear() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="m13.7 3.4.5 2.1a6.8 6.8 0 0 1 1.6.9l2-.8 1.3 2.2-1.5 1.4c.1.5.2 1 .2 1.5s-.1 1-.2 1.5l1.5 1.4-1.3 2.2-2-.8a6.8 6.8 0 0 1-1.6.9l-.5 2.1h-2.6l-.5-2.1a6.8 6.8 0 0 1-1.6-.9l-2 .8-1.3-2.2 1.5-1.4a7 7 0 0 1 0-3L4.2 7.8 5.5 5.6l2 .8a6.8 6.8 0 0 1 1.6-.9l.5-2.1h2.6zM12 9.2A2.8 2.8 0 1 0 14.8 12 2.8 2.8 0 0 0 12 9.2z"
      />
    </svg>
  )
}

export function RailIcon({ children }: { children: ReactNode }) {
  return <span className="zd-rail-icon">{children}</span>
}
