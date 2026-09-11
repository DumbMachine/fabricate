export type IntegrationEntry = {
  id: string;
  label: string;
  planned?: boolean;
};

export const integrations: IntegrationEntry[] = [
  {id: "asana", label: "Asana"},
  {id: "attio", label: "Attio"},
  {id: "close", label: "Close"},
  {id: "cloudflare", label: "Cloudflare"},
  {id: "digitalocean", label: "DigitalOcean"},
  {id: "gmail", label: "Gmail"},
  {id: "github", label: "GitHub", planned: true},
  {id: "hubspot", label: "HubSpot"},
  {id: "intercom", label: "Intercom"},
  {id: "mailchimp", label: "Mailchimp"},
  {id: "mailgun", label: "Mailgun"},
  {id: "monid", label: "Monid"},
  {id: "pipedrive", label: "Pipedrive"},
  {id: "resend", label: "Resend"},
  {id: "sendgrid", label: "SendGrid"},
  {id: "shopify", label: "Shopify", planned: true},
];

const localLogoIds = new Set(["monid"]);

export function integrationLogo(id: string, base = "", theme?: "dark"): string {
  if (localLogoIds.has(id)) {
    return `${base.replace(/\/$/, "")}/logos/${id}.png`;
  }
  return `https://logos.composio.dev/api/${id}${theme === "dark" ? "?theme=dark" : ""}`;
}

export function integrationSidebarItems(base = "/docs"): {href: string; icon?: string; label: string}[] {
  return [
    {label: "All", href: "/resources/integrations"},
    ...integrations
      .map((entry) => ({
        label: entry.planned ? `${entry.label} (planned)` : entry.label,
        href: `/resources/integrations/${entry.id}`,
        icon: integrationLogo(entry.id, base),
      }))
      .sort((left, right) => left.label.localeCompare(right.label)),
  ];
}
