export function GmailMark() {
  return (
    <svg className="gm-logo" viewBox="0 0 192 192" aria-hidden="true">
      <path fill="url(#gm-mark-side)" d="M146 44h38v110c0 6.627-5.373 12-12 12h-20a6 6 0 0 1-6-6z" />
      <path fill="#fc413d" d="M46 44H8v110c0 6.627 5.373 12 12 12h20a6 6 0 0 0 6-6z" />
      <path
        fill="url(#gm-mark-flap)"
        d="M39.226 30.456c-8.033-6.752-20.018-5.714-26.77 2.319-6.752 8.032-5.714 20.017 2.319 26.77l76.078 63.949a8 8 0 0 0 10.295 0l76.078-63.95c8.032-6.752 9.07-18.737 2.318-26.77-6.752-8.032-18.737-9.07-26.769-2.318L96 78.18z"
      />
      <defs>
        <linearGradient id="gm-mark-side" x1="165" x2="165" y1="44" y2="166" gradientUnits="userSpaceOnUse">
          <stop stopColor="#60d673" />
          <stop offset=".17" stopColor="#42c868" />
          <stop offset=".39" stopColor="#0ebc5f" />
          <stop offset=".62" stopColor="#00a9bb" />
          <stop offset=".86" stopColor="#3c90ff" />
          <stop offset="1" stopColor="#3186ff" />
        </linearGradient>
        <linearGradient id="gm-mark-flap" x1="8" x2="184" y1="46.13" y2="46.13" gradientUnits="userSpaceOnUse">
          <stop offset=".08" stopColor="#ff63a0" />
          <stop offset=".3" stopColor="#fc413d" />
          <stop offset=".72" stopColor="#fc5c30" />
          <stop offset=".86" stopColor="#feb10c" />
          <stop offset=".96" stopColor="#ffdb0f" />
        </linearGradient>
      </defs>
    </svg>
  )
}

export function IconMenu() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M4 7h16v1.6H4zm0 4.2h16v1.6H4zM4 15.4h16V17H4z" />
    </svg>
  )
}

export function IconSearch() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M15.5 14h-.8l-.3-.3a6.5 6.5 0 1 0-.7.7l.3.3v.8l5 5 1.5-1.5-5-5zm-6 0a4.5 4.5 0 1 1 0-9 4.5 4.5 0 0 1 0 9z"
      />
    </svg>
  )
}

export function IconPencil() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M3 17.2V21h3.8L18.8 8.9l-3.7-3.7L3 17.2zm16.7-9.6a1 1 0 0 0 0-1.4l-2-2a1 1 0 0 0-1.4 0l-1.6 1.6 3.7 3.7 1.3-1.9z" />
    </svg>
  )
}

export function IconInbox() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        fillRule="evenodd"
        d="M19 3H4.99C3.88 3 3 3.89 3 5L3.01 19c0 1.1.88 2 1.99 2H19c1.1 0 2-.9 2-2V5c0-1.11-.9-2-2-2zm0 12h-4c0 1.66-1.35 3-3 3s-3-1.34-3-3H4.99V5H19v10z"
      />
    </svg>
  )
}

export function IconStar({ filled }: { filled: boolean }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill={filled ? "#f4b400" : "none"}
        stroke={filled ? "#f4b400" : "currentColor"}
        strokeWidth="1.6"
        d="m12 3.6 2.4 5.1 5.6.7-4.1 3.8 1.1 5.5L12 16.1 6.9 18.7l1.1-5.5L4 9.4l5.6-.7z"
      />
    </svg>
  )
}

export function IconSend() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M3.4 20.6 21 12 3.4 3.4l-.1 6.7L15.2 12 3.3 13.9z" />
    </svg>
  )
}

export function IconDraft() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M6 2h9l5 5v13a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2zm8 1.5V8h4.5z" />
    </svg>
  )
}

export function IconSpam() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path
        fill="currentColor"
        d="M15.73 3H8.27L3 8.27v7.46L8.27 21h7.46L21 15.73V8.27L15.73 3zM12 17.3a1.3 1.3 0 1 1 0-2.6 1.3 1.3 0 0 1 0 2.6zM13 13h-2V7h2v6z"
      />
    </svg>
  )
}

export function IconTrash() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M7 21a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2V8H7zm11-14h-3.5l-1-1h-5l-1 1H4v2h14z" />
    </svg>
  )
}

export function IconLabel() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <path fill="currentColor" d="M17.6 3H10L3 10.1 10.9 18l7.1-7.1V4.4A1.4 1.4 0 0 0 17.6 3zM15 8.2A1.2 1.2 0 1 1 15 5.8a1.2 1.2 0 0 1 0 2.4z" />
    </svg>
  )
}
