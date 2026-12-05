import { useEffect, useState } from "react"
import { listName, memberName, visibleMembers } from "./data.ts"
import type { MailchimpSection, MailchimpState } from "./types.ts"

export function MailchimpApp({ state }: { state: MailchimpState }) {
  const [section, setSection] = useState<MailchimpSection>("audience")
  const [query, setQuery] = useState("")
  useEffect(() => {
    document.title = "Mailchimp"
  }, [])
  const members = visibleMembers(state, query)
  const campaigns = (state.campaigns ?? []).filter((campaign) =>
    `${campaign.settings?.subject_line ?? ""} ${campaign.status ?? ""}`.toLowerCase().includes(query.trim().toLowerCase()),
  )
  return (
    <div className="mc">
      <header>
        <strong>Mailchimp</strong>
        <nav>
          <button type="button" className={section === "audience" ? "is-active" : ""} onClick={() => setSection("audience")}>Audience</button>
          <button type="button" className={section === "campaigns" ? "is-active" : ""} onClick={() => setSection("campaigns")}>Campaigns</button>
        </nav>
        <form role="search" onSubmit={(event) => event.preventDefault()}>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search" aria-label="Search" />
        </form>
      </header>
      <main>
        {section === "audience" ? (
          members.length === 0 ? <p>{query ? "No contacts match." : "No contacts yet."}</p> : (
            <table>
              <thead><tr><th>Name</th><th>Email</th><th>Audience</th><th>Status</th></tr></thead>
              <tbody>
                {members.map((member) => (
                  <tr key={member.id}>
                    <td>{memberName(member)}</td>
                    <td>{member.email_address}</td>
                    <td>{listName(state, member.list_id)}</td>
                    <td><span className={member.status === "subscribed" ? "is-on" : "is-off"}>{member.status}</span></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )
        ) : null}
        {section === "campaigns" ? (
          campaigns.length === 0 ? <p>{query ? "No campaigns match." : "No campaigns yet."}</p> : (
            <ul>
              {campaigns.map((campaign) => (
                <li key={campaign.id}>
                  <strong>{campaign.settings?.subject_line || "Untitled campaign"}</strong>
                  <span>{campaign.settings?.from_name}</span>
                  <em>{campaign.status}</em>
                  <span>{listName(state, campaign.recipients?.list_id)}</span>
                </li>
              ))}
            </ul>
          )
        ) : null}
      </main>
    </div>
  )
}
