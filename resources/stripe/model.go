package stripe

import (
	"encoding/json"

	"github.com/dumbmachine/fabricate/resources/stripe/generated"
)

type customerRow struct {
	ID               string
	Seq              int64
	Created          int64
	Email            *string
	Name             *string
	Description      *string
	Metadata         map[string]string
	InvoicePrefix    string
	Deleted          bool
	Balance          int64
	Currency         *string
	Delinquent       bool
	TaxExempt        string
	PreferredLocales []string
}

type productRow struct {
	ID                string
	Seq               int64
	Active            bool
	Created           int64
	Updated           int64
	Name              string
	Description       *string
	Metadata          map[string]string
	URL               *string
	Images            []string
	MarketingFeatures []string
}

type eventRow struct {
	ID              string
	Seq             int64
	Type            string
	Created         int64
	APIVersion      string
	RequestID       *string
	IdempotencyKey  *string
	DeliverySuccess bool
	PendingWebhooks int64
	DataObject      json.RawMessage
	Previous        json.RawMessage
}

type idempotencyRow struct {
	Key         string
	Fingerprint string
	Status      int
	Body        string
}

func (c customerRow) api() generated.Customer {
	return generated.Customer{
		Id: c.ID, Object: generated.CustomerObjectCustomer, Created: c.Created,
		Email: c.Email, Name: c.Name, Description: c.Description,
		Metadata: metaOrEmpty(c.Metadata), Livemode: false, Balance: c.Balance,
		Currency: c.Currency, Delinquent: c.Delinquent, InvoicePrefix: c.InvoicePrefix,
		PreferredLocales: sliceOrEmpty(c.PreferredLocales), TaxExempt: generated.CustomerTaxExempt(c.TaxExempt),
	}
}

func (c customerRow) deletedAPI() generated.DeletedCustomer {
	return generated.DeletedCustomer{Id: c.ID, Object: generated.DeletedCustomerObjectCustomer, Deleted: generated.True}
}

func (c customerRow) timed() timedRow { return timedRow{ID: c.ID, Created: c.Created, Seq: c.Seq} }

func (p productRow) api() generated.Product {
	return generated.Product{
		Id: p.ID, Object: generated.ProductObjectProduct, Active: p.Active,
		Created: p.Created, Updated: p.Updated, Name: p.Name, Description: p.Description,
		Metadata: metaOrEmpty(p.Metadata), Livemode: false, Images: sliceOrEmpty(p.Images),
		MarketingFeatures: sliceOrEmpty(p.MarketingFeatures), Type: generated.Service, Url: p.URL,
	}
}

func (p productRow) timed() timedRow { return timedRow{ID: p.ID, Created: p.Created, Seq: p.Seq} }

func (e eventRow) api() generated.Event {
	data := generated.EventData{Object: append(json.RawMessage(nil), e.DataObject...)}
	if len(e.Previous) > 0 {
		prev := append(json.RawMessage(nil), e.Previous...)
		data.PreviousAttributes = &prev
	}
	return generated.Event{
		Id: e.ID, Object: generated.EventObjectEvent, ApiVersion: e.APIVersion,
		Created: e.Created, Data: data, Livemode: false, PendingWebhooks: e.PendingWebhooks,
		Request: generated.EventRequest{Id: e.RequestID, IdempotencyKey: e.IdempotencyKey},
		Type:    e.Type,
	}
}

func (e eventRow) timed() timedRow { return timedRow{ID: e.ID, Created: e.Created, Seq: e.Seq} }

func metaOrEmpty(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func sliceOrEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func cloneMeta(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func jsonString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func sameString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func emptyToNil(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

var customerFields = map[string]struct{}{
	"description": {}, "email": {}, "metadata": {}, "name": {},
}

var productFields = map[string]struct{}{
	"active": {}, "description": {}, "metadata": {}, "name": {}, "url": {},
}

func applyCustomer(row *customerRow, form formFields) {
	if v, ok := form.values["email"]; ok {
		row.Email = emptyToNil(v)
	}
	if v, ok := form.values["name"]; ok {
		row.Name = emptyToNil(v)
	}
	if v, ok := form.values["description"]; ok {
		row.Description = emptyToNil(v)
	}
	applyMetadata(&row.Metadata, form)
}

func applyProduct(row *productRow, form formFields) *queryFailure {
	if v, ok := form.values["name"]; ok {
		if v == "" {
			return fail(400, invalidRequest("Missing required param: name.", "name"))
		}
		row.Name = v
	}
	if v, ok := form.values["description"]; ok {
		row.Description = emptyToNil(v)
	}
	if v, ok := form.values["url"]; ok {
		row.URL = emptyToNil(v)
	}
	if v, ok := form.values["active"]; ok {
		active, failure := parseBoolParam(v, "active")
		if failure != nil {
			return failure
		}
		row.Active = active
	}
	applyMetadata(&row.Metadata, form)
	return nil
}

func applyMetadata(dest *map[string]string, form formFields) {
	if !form.metadataSet && !form.metadataClear {
		return
	}
	if form.metadataClear && len(form.metadata) == 0 && !nestedMetadata(form) {
		*dest = map[string]string{}
		return
	}
	if *dest == nil {
		*dest = map[string]string{}
	}
	if form.metadataClear {
		*dest = map[string]string{}
	}
	for k, v := range form.metadata {
		if v == "" {
			delete(*dest, k)
			continue
		}
		(*dest)[k] = v
	}
}

func nestedMetadata(form formFields) bool {
	return form.metadataSet && !form.metadataClear
}

func customerPrevious(before, after customerRow) json.RawMessage {
	prev := map[string]any{}
	if !sameString(before.Email, after.Email) {
		prev["email"] = jsonString(before.Email)
	}
	if !sameString(before.Name, after.Name) {
		prev["name"] = jsonString(before.Name)
	}
	if !sameString(before.Description, after.Description) {
		prev["description"] = jsonString(before.Description)
	}
	if meta := metadataPrevious(before.Metadata, after.Metadata); meta != nil {
		prev["metadata"] = meta
	}
	if len(prev) == 0 {
		return nil
	}
	raw, _ := json.Marshal(prev)
	return raw
}

func productPrevious(before, after productRow) json.RawMessage {
	prev := map[string]any{}
	if before.Name != after.Name {
		prev["name"] = before.Name
	}
	if !sameString(before.Description, after.Description) {
		prev["description"] = jsonString(before.Description)
	}
	if !sameString(before.URL, after.URL) {
		prev["url"] = jsonString(before.URL)
	}
	if before.Active != after.Active {
		prev["active"] = before.Active
	}
	if meta := metadataPrevious(before.Metadata, after.Metadata); meta != nil {
		prev["metadata"] = meta
	}
	if len(prev) == 0 {
		return nil
	}
	raw, _ := json.Marshal(prev)
	return raw
}

func metadataPrevious(before, after map[string]string) map[string]any {
	if before == nil {
		before = map[string]string{}
	}
	if after == nil {
		after = map[string]string{}
	}
	out := map[string]any{}
	seen := map[string]struct{}{}
	for k := range before {
		seen[k] = struct{}{}
	}
	for k := range after {
		seen[k] = struct{}{}
	}
	for k := range seen {
		b, bok := before[k]
		a, aok := after[k]
		if bok == aok && b == a {
			continue
		}
		if !bok {
			out[k] = nil
			continue
		}
		out[k] = b
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
