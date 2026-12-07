// Product screens registered in sandboxui/apps.go that also have a connector
// page. Zoho Desk and Zoho CRM are registered and have no page here.
// Screenshots ship with the docs site from apps/docs/public/product-screens/.

export type ProductShot = {
  src: string;
  alt: string;
  width: number;
  height: number;
};

export type ProductScreenInfo = {
  product: string;
  shots: ProductShot[];
};

function shot(file: string, alt: string, width = 1280, height = 800): ProductShot {
  return {src: `/docs/product-screens/${file}`, alt, width, height};
}

export const productScreens: Record<string, ProductScreenInfo> = {
  asana: {
    product: "Asana",
    shots: [
      shot("asana-project.png", "Asana project with tasks grouped by section"),
      shot("asana-task.png", "An Asana task with notes and activity"),
    ],
  },
  attio: {
    product: "Attio",
    shots: [
      shot("attio-companies.png", "Attio companies"),
      shot("attio-record.png", "An Attio company record"),
      shot("attio-deals.png", "Attio deals"),
    ],
  },
  close: {
    product: "Close",
    shots: [
      shot("close-leads.png", "Close lead inbox"),
      shot("close-lead.png", "A Close lead with contacts and opportunities"),
    ],
  },
  cloudflare: {
    product: "Cloudflare",
    shots: [
      shot("cloudflare-zones.png", "Cloudflare websites"),
      shot("cloudflare-dns.png", "DNS records for a Cloudflare zone"),
      shot("cloudflare-workers.png", "Cloudflare Workers"),
    ],
  },
  digitalocean: {
    product: "DigitalOcean",
    shots: [
      shot("digitalocean-droplets.png", "DigitalOcean droplets"),
      shot("digitalocean-droplet.png", "A DigitalOcean droplet and its volumes"),
      shot("digitalocean-domains.png", "DigitalOcean domains"),
    ],
  },
  gmail: {
    product: "Gmail",
    shots: [
      shot("gmail-inbox.png", "Acme Gmail inbox with labeled threads", 1440, 900),
      shot("gmail-thread.png", "An open Acme Gmail thread", 1440, 900),
    ],
  },
  hubspot: {
    product: "HubSpot",
    shots: [
      shot("hubspot-deals.png", "HubSpot deal board"),
      shot("hubspot-deal.png", "A HubSpot deal"),
      shot("hubspot-contacts.png", "HubSpot contacts"),
    ],
  },
  intercom: {
    product: "Intercom",
    shots: [
      shot("intercom-inbox.png", "Intercom inbox"),
      shot("intercom-articles.png", "Intercom help articles"),
      shot("intercom-article.png", "An Intercom help article"),
    ],
  },
  mailchimp: {
    product: "Mailchimp",
    shots: [
      shot("mailchimp-audience.png", "Mailchimp audience"),
      shot("mailchimp-campaigns.png", "Mailchimp campaigns"),
    ],
  },
  mailgun: {
    product: "Mailgun",
    shots: [
      shot("mailgun-logs.png", "Mailgun sending logs"),
      shot("mailgun-messages.png", "Mailgun stored messages"),
      shot("mailgun-message.png", "A Mailgun message"),
    ],
  },
  pipedrive: {
    product: "Pipedrive",
    shots: [
      shot("pipedrive-pipeline.png", "Pipedrive pipeline"),
      shot("pipedrive-deal.png", "A Pipedrive deal"),
      shot("pipedrive-people.png", "Pipedrive people"),
    ],
  },
  resend: {
    product: "Resend",
    shots: [
      shot("resend-emails.png", "Resend outbox"),
      shot("resend-email.png", "A Resend email"),
    ],
  },
  sendgrid: {
    product: "SendGrid",
    shots: [
      shot("sendgrid-activity.png", "SendGrid email activity"),
      shot("sendgrid-message.png", "A SendGrid message"),
      shot("sendgrid-suppressions.png", "SendGrid suppressions"),
    ],
  },
};

export function productScreen(resource: string | undefined): ProductScreenInfo | null {
  if (!resource) return null;
  return productScreens[resource] ?? null;
}
