export type IntegrationEntry = {
  id: string;
  label: string;
  planned?: boolean;
  icon?: string;
};

export const integrations: IntegrationEntry[] = [
  {id: "airbyte", label: "Airbyte"},
  {id: "asana", label: "Asana"},
  {id: "attio", label: "Attio"},
  {id: "bamboohr", label: "BambooHR"},
  {id: "canny", label: "Canny"},
  {id: "carta", label: "Carta"},
  {id: "chargebee", label: "Chargebee"},
  {id: "close", label: "Close"},
  {id: "cloudflare", label: "Cloudflare"},
  {id: "datadog", label: "Datadog"},
  {id: "digitalocean", label: "DigitalOcean"},
  {id: "docusign", label: "DocuSign"},
  {id: "ga4", label: "Google Analytics 4"},
  {id: "gainsight", label: "Gainsight"},
  {id: "gmail", label: "Gmail"},
  {id: "googlecalendar", label: "Google Calendar"},
  {id: "googledrive", label: "Google Drive"},
  {id: "greenhouse", label: "Greenhouse"},
  {id: "gupshup", label: "Gupshup"},
  {id: "github", label: "GitHub"},
  {id: "highlevel", label: "HighLevel"},
  {id: "hubspot", label: "HubSpot"},
  {id: "impact", label: "impact.com"},
  {id: "intercom", label: "Intercom"},
  {id: "ironclad", label: "Ironclad"},
  {id: "jsm", label: "Jira Service Management"},
  {id: "mailchimp", label: "Mailchimp"},
  {id: "mailgun", label: "Mailgun"},
  {id: "monid", label: "Monid"},
  {id: "okta", label: "Okta"},
  {id: "outreach", label: "Outreach"},
  {id: "pipedrive", label: "Pipedrive"},
  {id: "razorpay", label: "Razorpay"},
  {id: "redshift", label: "Amazon Redshift"},
  {id: "resend", label: "Resend"},
  {id: "sendgrid", label: "SendGrid"},
  {id: "shiprocket", label: "Shiprocket", icon: "shiprocket.png"},
  {id: "shopify", label: "Shopify"},
  {id: "slack", label: "Slack"},
  {id: "statuspage", label: "Statuspage"},
  {id: "stripe", label: "Stripe"},
  {id: "vanta", label: "Vanta"},
  {id: "zohobooks", label: "Zoho Books"},
  {id: "zohoinventory", label: "Zoho Inventory"},
];

export function integrationIcon(id: string): string {
  if (id === "monid") return "/logos/monid.png";
  const icon = integrations.find((entry) => entry.id === id)?.icon;
  return `/integrations/${icon ?? `${id}.svg`}`;
}

export function integrationSidebarItems(): {href: string; icon?: string; label: string}[] {
  return [
    {label: "All", href: "/resources/integrations"},
    ...integrations
      .map((entry) => ({
        label: entry.planned ? `${entry.label} (planned)` : entry.label,
        href: `/resources/integrations/${entry.id}`,
        icon: integrationIcon(entry.id),
      }))
      .sort((left, right) => left.label.localeCompare(right.label)),
  ];
}
