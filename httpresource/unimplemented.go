package httpresource

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/routers"
)

// UnimplementedHeader marks every response Fabricate produced because the
// resource has no such operation. Clients should not depend on it; it is for
// developers to tell "the sandbox lacks this" from genuine upstream behavior.
// The value is "<METHOD> <path>". The request log copies it into the entry's
// `unimplemented` field.
const UnimplementedHeader = "X-Fabricate-Unimplemented"

// UnimplementedResponse is what the real upstream sends for a method or path
// it does not serve. Resources declare it on their Descriptor so a missing
// operation looks like the provider's own "no such endpoint" answer instead
// of a Fabricate-specific error, which can mislead a client (for example into
// thinking an OAuth scope is missing).
//
// Body may contain the placeholders {method}, {path} and {id} (a random
// correlation id). Values are escaped for the content type.
type UnimplementedResponse struct {
	Status      int
	ContentType string
	Headers     map[string]string
	Body        string
}

// DefaultUnimplemented is used by resources that declare nothing.
var DefaultUnimplemented = UnimplementedResponse{
	Status: http.StatusNotFound, ContentType: "application/json",
	Body: `{"error":"not_found","message":"No route matches {method} {path}"}`,
}

// Upstream answers for unknown operations. Each is the shape the named
// provider's front end returns for a path or method it does not serve.
var (
	// UnimplementedGoogle is the Google front end's HTML 404 page, returned
	// by every *.googleapis.com host for an unknown URL.
	UnimplementedGoogle = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "text/html; charset=UTF-8",
		Body: "<!DOCTYPE html>\n<html lang=en>\n  <meta charset=utf-8>\n" +
			"  <meta name=viewport content=\"initial-scale=1, minimum-scale=1, width=device-width\">\n" +
			"  <title>Error 404 (Not Found)!!1</title>\n" +
			"  <a href=//www.google.com/><span id=logo aria-label=Google></span></a>\n" +
			"  <p><b>404.</b> <ins>That’s an error.</ins>\n" +
			"  <p>The requested URL <code>{path}</code> was not found on this server.  <ins>That’s all we know.</ins>\n",
	}
	// UnimplementedSlack is Slack's answer for an unknown Web API method:
	// HTTP 200 with ok=false.
	UnimplementedSlack = UnimplementedResponse{
		Status: http.StatusOK, ContentType: "application/json; charset=utf-8",
		Body: `{"ok":false,"error":"unknown_method"}`,
	}
	// UnimplementedHubSpot is HubSpot's 404 error body.
	UnimplementedHubSpot = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "application/json;charset=utf-8",
		Body: `{"status":"error","message":"resource not found","correlationId":"{id}","category":"OBJECT_NOT_FOUND"}`,
	}
	UnimplementedGitHub = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "application/json; charset=utf-8",
		Body: `{"message":"Not Found","documentation_url":"https://docs.github.com/rest","status":"404"}`,
	}
	UnimplementedStripe = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "application/json",
		Body: `{"error":{"message":"Unrecognized request URL ({method}: {path}). Please see https://stripe.com/docs or we can help at https://support.stripe.com/.","type":"invalid_request_error"}}`,
	}
	UnimplementedShopify = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "application/json; charset=utf-8",
		Body: `{"errors":"Not Found"}`,
	}
	UnimplementedOkta = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "application/json",
		Body: `{"errorCode":"E0000007","errorSummary":"Not found: Resource not found: {path} (path)","errorLink":"E0000007","errorId":"{id}","errorCauses":[]}`,
	}
	UnimplementedCloudflare = UnimplementedResponse{
		Status: http.StatusNotFound, ContentType: "application/json",
		Body: `{"success":false,"errors":[{"code":7003,"message":"No route for that URI"}],"messages":[],"result":null}`,
	}
)

type unimplementedKey struct{}

// UnimplementedMiddleware makes the descriptor's declared unknown-operation
// response available to the resource's route-miss handling. The shared HTTP
// service applies it to every resource; tests that call a resource's Handler
// directly apply it the same way.
func UnimplementedMiddleware(descriptor Descriptor, next http.Handler) http.Handler {
	response := DefaultUnimplemented
	if descriptor.Unimplemented != nil {
		response = *descriptor.Unimplemented
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), unimplementedKey{}, response)))
	})
}

// IsRouteMiss reports whether err is the OpenAPI router's "no such operation"
// (unknown path or method), as opposed to a validation failure.
func IsRouteMiss(err error) bool {
	return errors.Is(err, routers.ErrPathNotFound) || errors.Is(err, routers.ErrMethodNotAllowed)
}

// HandleRouteMiss answers an unknown operation with the resource's declared
// upstream behavior and reports true. Resources call it first in their
// OpenAPI validator's error handler; it does nothing for any other error.
func HandleRouteMiss(err error, w http.ResponseWriter, r *http.Request) bool {
	if !IsRouteMiss(err) {
		return false
	}
	WriteUnimplemented(w, r)
	return true
}

// WriteUnimplemented writes the unknown-operation response for r.
func WriteUnimplemented(w http.ResponseWriter, r *http.Request) {
	response, ok := r.Context().Value(unimplementedKey{}).(UnimplementedResponse)
	if !ok {
		response = DefaultUnimplemented
	}
	if response.Status == 0 {
		response.Status = http.StatusNotFound
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	correlation := hex.EncodeToString(id)
	correlation = correlation[:8] + "-" + correlation[8:12] + "-" + correlation[12:16] + "-" + correlation[16:20] + "-" + correlation[20:]
	escape := escapeJSON
	if strings.HasPrefix(response.ContentType, "text/html") {
		escape = html.EscapeString
	}
	body := strings.NewReplacer(
		"{method}", escape(r.Method), "{path}", escape(r.URL.Path), "{id}", correlation,
	).Replace(response.Body)
	for name, value := range response.Headers {
		w.Header().Set(name, value)
	}
	if response.ContentType != "" {
		w.Header().Set("Content-Type", response.ContentType)
	}
	w.Header().Set(UnimplementedHeader, r.Method+" "+r.URL.Path)
	w.WriteHeader(response.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write([]byte(body))
	}
}

func escapeJSON(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded[1 : len(encoded)-1])
}
