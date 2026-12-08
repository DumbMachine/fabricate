package sandboxui

import "net/url"

// App is one product screen. The built files live at ui/<resource>/.
type App struct {
	Resource    string
	DisplayName string
}

// Apps is the compile-time list of product screens. Adding a screen registers
// it here and adds an HTML entry in apps/sandbox-ui.
func Apps() []App {
	return []App{
		{Resource: "asana", DisplayName: "Asana"},
		{Resource: "attio", DisplayName: "Attio"},
		{Resource: "close", DisplayName: "Close"},
		{Resource: "cloudflare", DisplayName: "Cloudflare"},
		{Resource: "digitalocean", DisplayName: "DigitalOcean"},
		{Resource: "gmail", DisplayName: "Gmail"},
		{Resource: "hubspot", DisplayName: "HubSpot"},
		{Resource: "intercom", DisplayName: "Intercom"},
		{Resource: "mailchimp", DisplayName: "Mailchimp"},
		{Resource: "mailgun", DisplayName: "Mailgun"},
		{Resource: "pipedrive", DisplayName: "Pipedrive"},
		{Resource: "resend", DisplayName: "Resend"},
		{Resource: "sendgrid", DisplayName: "SendGrid"},
		{Resource: "zohodesk", DisplayName: "Zoho Desk"},
		{Resource: "zohocrm", DisplayName: "Zoho CRM"},
	}
}

func LookupApp(resource string) (App, bool) {
	for _, app := range Apps() {
		if app.Resource == resource {
			return app, true
		}
	}
	return App{}, false
}

func Has(resource string) bool {
	_, ok := LookupApp(resource)
	return ok
}

// AppPath is the console page for one scenario.
func AppPath(resource, scenario string) string {
	return "/apps/" + url.PathEscape(resource) + "/" + url.PathEscape(scenario) + "/"
}

// LivePath is AppPath plus the running sandbox the page should read.
func LivePath(resource, scenario, sandbox, service string) string {
	if !Has(resource) || scenario == "" || sandbox == "" || service == "" {
		return ""
	}
	values := url.Values{}
	values.Set("sandbox", sandbox)
	values.Set("service", service)
	return AppPath(resource, scenario) + "?" + values.Encode()
}
