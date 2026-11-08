package stripe

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/dumbmachine/fabricate/resources/stripe/generated"
)

const resourceMissingDoc = "https://stripe.com/docs/error-codes/resource-missing"

const missingKeyMessage = "You did not provide an API key. You need to provide your API key in the Authorization header, using Bearer auth (e.g. 'Authorization: Bearer YOUR_SECRET_KEY'). See https://stripe.com/docs/api#authentication for details, or we can help at https://support.stripe.com/."

func invalidRequest(message, param string) generated.Error {
	return stripeErrorBody(message, param, "", "", generated.InvalidRequestError)
}

func resourceMissing(noun, id, param string) generated.Error {
	return stripeErrorBody(
		fmt.Sprintf("No such %s: '%s'", noun, id),
		param,
		"resource_missing",
		resourceMissingDoc,
		generated.InvalidRequestError,
	)
}

func idempotencyMismatch(key string) generated.Error {
	return stripeErrorBody(
		fmt.Sprintf("Keys for idempotent requests can only be used with the same parameters they were first used with. Try using a key other than '%s' if you meant to execute a different request.", key),
		"",
		"",
		"",
		generated.IdempotencyError,
	)
}

func stripeErrorBody(message, param, code, doc string, kind generated.APIErrorType) generated.Error {
	body := generated.APIError{Message: message, Type: kind}
	if param != "" {
		body.Param = &param
	}
	if code != "" {
		body.Code = &code
	}
	if doc != "" {
		body.DocUrl = &doc
	}
	return generated.Error{Error: body}
}

func writeStripe(w http.ResponseWriter, status int, body generated.Error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Stripe-Version", APIVersion)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// redactKey matches Stripe's invalid-key text: keys of 12 characters or fewer
// are shown whole; longer keys keep the first 8 and last 4 characters.
func redactKey(key string) string {
	if len(key) <= 12 {
		return key
	}
	return key[:8] + strings.Repeat("*", len(key)-12) + key[len(key)-4:]
}

func invalidKeyBody(key string) generated.Error {
	return invalidRequest("Invalid API Key provided: "+redactKey(key), "")
}

func missingKeyBody() generated.Error {
	return invalidRequest(missingKeyMessage, "")
}
