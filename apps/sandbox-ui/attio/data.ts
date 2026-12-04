import { formatMoney, includesQuery, personName } from "@fabricate/sandbox-ui"
import type { AttioObject, AttioRecord, AttioState, AttioValue } from "./types.ts"

export function recordId(record: AttioRecord): string {
  return record.id?.record_id || `${record.object}:${recordTitle(record)}`
}

export function firstValue(record: AttioRecord, key: string): AttioValue | undefined {
  return record.values?.[key]?.[0]
}

export function recordTitle(record: AttioRecord): string {
  return firstValue(record, "name")?.value || firstValue(record, "email_addresses")?.email_address || recordId(record)
}

export function recordSubtitle(record: AttioRecord): string {
  const domain = firstValue(record, "domains")?.domain
  const email = firstValue(record, "email_addresses")?.email_address
  const money = firstValue(record, "value")
  if (domain) return domain
  if (email) return email
  if (money?.currency_value !== undefined) return formatMoney(money.currency_value, money.currency_code || "USD")
  const invoice = firstValue(record, "invoice")?.value
  return invoice || ""
}

export function objectLabel(object: AttioObject | undefined, slug: string): string {
  return object?.plural_noun || slug
}

export function visibleRecords(state: AttioState, object: string, query: string): AttioRecord[] {
  return (state.records ?? [])
    .filter((record) => record.object === object)
    .filter((record) => includesQuery(query, [recordTitle(record), recordSubtitle(record), record.object]))
}

export function attributeEntries(record: AttioRecord): { key: string; value: string }[] {
  return Object.entries(record.values ?? {}).flatMap(([key, values]) => {
    const shown = (values ?? []).map(formatAttribute).filter(Boolean)
    if (shown.length === 0) return []
    return [{ key, value: shown.join(", ") }]
  })
}

function formatAttribute(value: AttioValue): string {
  if (value.value) return value.value
  if (value.domain) return value.domain
  if (value.email_address) return value.email_address
  if (value.currency_value !== undefined) return formatMoney(value.currency_value, value.currency_code || "USD")
  return ""
}

export function memberLabel(state: AttioState): string {
  const member = state.workspaceMembers?.[0]
  if (!member) return ""
  return personName(member.first_name, member.last_name, member.email_address || "Member")
}
