import assert from "node:assert/strict"
import { test } from "node:test"
import { configFrom, documentFromPayload, liveDocument } from "./load.ts"

test("config prefers the injected scenario and still reads a live sandbox", () => {
  const config = configFrom(
    {
      resource: "zohodesk",
      displayName: "Zoho Desk",
      scenario: "zohodesk.acme-desk.v1",
      documentURL: "/api/scenarios/zohodesk.acme-desk.v1/document",
    },
    "?sandbox=sess_1&service=zohodesk&scenario=other",
  )
  assert.equal(config.scenario, "zohodesk.acme-desk.v1")
  assert.equal(config.documentURL, "/api/scenarios/zohodesk.acme-desk.v1/document")
  assert.equal(config.sandbox, "sess_1")
  assert.equal(config.service, "zohodesk")
  assert.equal(config.displayName, "Zoho Desk")
})

test("config builds a document URL from a scenario query in development", () => {
  const config = configFrom({ resource: "zohocrm", displayName: "Zoho CRM" }, "?scenario=zohocrm.acme-pipeline.v1")
  assert.equal(config.scenario, "zohocrm.acme-pipeline.v1")
  assert.equal(config.documentURL, "/api/scenarios/zohocrm.acme-pipeline.v1/document")
})

test("document payload accepts the console wrapper and a raw document", () => {
  const raw = {
    $contract: "fabricate.scenario",
    $contractVersion: 1,
    $id: "zohodesk.acme-desk.v1",
    $resource: "zohodesk",
    $resourceVersion: "v1",
    state: { orgName: "Acme" },
  }
  assert.equal(documentFromPayload<{ orgName: string }>(raw).state.orgName, "Acme")
  assert.equal(documentFromPayload({ document: raw, digest: "abc" }).$id, raw.$id)
  assert.throws(() => documentFromPayload({ document: { $id: "x" } }), /missing/)
})

test("live state picks the named service", () => {
  const document = liveDocument(
    {
      services: {
        desk: {
          $id: "zohodesk.acme-desk.v1",
          $resource: "zohodesk",
          state: { tickets: [] },
        },
      },
    },
    "desk",
    "zohodesk",
  )
  assert.deepEqual(document.state, { tickets: [] })
  assert.throws(() => liveDocument({ services: {} }, "desk", "zohodesk"), /matching service/)
  assert.throws(
    () =>
      liveDocument(
        { services: { desk: { $id: "x", $resource: "gmail", state: {} } } },
        "desk",
        "zohodesk",
      ),
    /different resource/,
  )
})
