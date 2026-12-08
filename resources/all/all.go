// Package all is the single compile-time registry for official HTTP
// resources. The CLI, engine, and supervisor must receive this same object.
package all

import (
	"fmt"
	"github.com/dumbmachine/fabricate/resources/instagram"
	"github.com/dumbmachine/fabricate/resources/linkedin"
	"github.com/dumbmachine/fabricate/resources/meta-ads"
	"github.com/dumbmachine/fabricate/resources/x"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/airbyte"
	"github.com/dumbmachine/fabricate/resources/asana"
	"github.com/dumbmachine/fabricate/resources/attio"
	"github.com/dumbmachine/fabricate/resources/bamboohr"
	"github.com/dumbmachine/fabricate/resources/canny"
	"github.com/dumbmachine/fabricate/resources/carta"
	"github.com/dumbmachine/fabricate/resources/chargebee"
	"github.com/dumbmachine/fabricate/resources/close"
	"github.com/dumbmachine/fabricate/resources/cloudflare"
	"github.com/dumbmachine/fabricate/resources/datadog"
	"github.com/dumbmachine/fabricate/resources/digitalocean"
	"github.com/dumbmachine/fabricate/resources/docusign"
	"github.com/dumbmachine/fabricate/resources/freshdesk"
	"github.com/dumbmachine/fabricate/resources/ga4"
	"github.com/dumbmachine/fabricate/resources/gainsight"
	"github.com/dumbmachine/fabricate/resources/github"
	"github.com/dumbmachine/fabricate/resources/gmail"
	"github.com/dumbmachine/fabricate/resources/googlecalendar"
	"github.com/dumbmachine/fabricate/resources/googledrive"
	"github.com/dumbmachine/fabricate/resources/greenhouse"
	"github.com/dumbmachine/fabricate/resources/gupshup"
	"github.com/dumbmachine/fabricate/resources/helpscout"
	"github.com/dumbmachine/fabricate/resources/highlevel"
	"github.com/dumbmachine/fabricate/resources/hubspot"
	"github.com/dumbmachine/fabricate/resources/impact"
	"github.com/dumbmachine/fabricate/resources/intercom"
	"github.com/dumbmachine/fabricate/resources/ironclad"
	"github.com/dumbmachine/fabricate/resources/jsm"
	"github.com/dumbmachine/fabricate/resources/mailchimp"
	"github.com/dumbmachine/fabricate/resources/mailgun"
	"github.com/dumbmachine/fabricate/resources/monid"
	"github.com/dumbmachine/fabricate/resources/okta"
	"github.com/dumbmachine/fabricate/resources/outreach"
	"github.com/dumbmachine/fabricate/resources/pipedrive"
	"github.com/dumbmachine/fabricate/resources/razorpay"
	"github.com/dumbmachine/fabricate/resources/redshift"
	"github.com/dumbmachine/fabricate/resources/resend"
	"github.com/dumbmachine/fabricate/resources/searchmarketing"
	"github.com/dumbmachine/fabricate/resources/sendgrid"
	"github.com/dumbmachine/fabricate/resources/shiprocket"
	"github.com/dumbmachine/fabricate/resources/shopify"
	"github.com/dumbmachine/fabricate/resources/slack"
	"github.com/dumbmachine/fabricate/resources/statuspage"
	"github.com/dumbmachine/fabricate/resources/stripe"
	"github.com/dumbmachine/fabricate/resources/vanta"
	"github.com/dumbmachine/fabricate/resources/zendesk"
	"github.com/dumbmachine/fabricate/resources/zohobooks"
	"github.com/dumbmachine/fabricate/resources/zohodesk"
	"github.com/dumbmachine/fabricate/resources/zohoinventory"
)

func Registry() *httpresource.Registry {
	registry, err := httpresource.NewRegistry(
		metaads.NewResource(),
		instagram.NewResource(),
		x.NewResource(),
		linkedin.NewResource(),
		airbyte.NewResource(),
		asana.NewResource(),
		attio.NewResource(),
		bamboohr.NewResource(),
		canny.NewResource(),
		carta.NewResource(),
		chargebee.NewResource(),
		close.NewResource(),
		cloudflare.NewResource(),
		datadog.NewResource(),
		digitalocean.NewResource(),
		docusign.NewResource(),
		freshdesk.NewResource(),
		ga4.NewResource(),
		gainsight.NewResource(),
		github.NewResource(),
		gmail.NewResource(),
		googlecalendar.NewResource(),
		googledrive.NewResource(),
		greenhouse.NewResource(),
		highlevel.NewResource(),
		gupshup.NewResource(),
		helpscout.NewResource(),
		hubspot.NewResource(),
		impact.NewResource(),
		intercom.NewResource(),
		ironclad.NewResource(),
		jsm.NewResource(),
		mailchimp.NewResource(),
		mailgun.NewResource(),
		monid.NewResource(),
		okta.NewResource(),
		outreach.NewResource(),
		pipedrive.NewResource(),
		razorpay.NewResource(),
		redshift.NewResource(),
		resend.NewResource(),
		searchmarketing.New("search-console"),
		searchmarketing.New("serp"),
		searchmarketing.New("wordpress"),
		sendgrid.NewResource(),
		shiprocket.NewResource(),
		shopify.NewResource(),
		slack.NewResource(),
		statuspage.NewResource(),
		stripe.NewResource(),
		vanta.NewResource(),
		zohobooks.NewResource(),
		zohoinventory.NewResource(),
		zendesk.NewResource(),
		zohodesk.NewResource(),
	)
	if err != nil {
		panic(fmt.Sprintf("official HTTP resource registry: %v", err))
	}
	return registry
}
