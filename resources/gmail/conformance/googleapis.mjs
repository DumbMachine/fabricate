import assert from "node:assert/strict";
import {readFile, writeFile} from "node:fs/promises";

import {google} from "googleapis";

const [mode] = process.argv.slice(2);
if (mode !== "direct" && mode !== "proxy") {
  throw new Error("usage: node googleapis.mjs <direct|proxy>");
}

const token = process.env.FAB_SUPPORT_MAIL_TOKEN;
if (!token) {
  throw new Error("FAB_SUPPORT_MAIL_TOKEN is required");
}

const auth = new google.auth.OAuth2("fab-client", "fab-secret");
let gmail;
if (mode === "direct") {
  const serviceURL = process.env.FAB_SUPPORT_MAIL_URL;
  if (!serviceURL) {
    throw new Error("FAB_SUPPORT_MAIL_URL is required in direct mode");
  }
  // google-auth-library refreshes within five minutes of expiry. Keep the
  // direct credential comfortably outside that window; proxy mode below is
  // deliberately expired to prove the synthetic refresh route.
  auth.setCredentials({access_token: token, expiry_date: Date.now() + 60 * 60 * 1_000});
  gmail = google.gmail({
    version: "v1",
    auth,
    rootUrl: `${serviceURL.replace(/\/$/, "")}/`,
  });
} else {
  // Do not configure a Fabricate URL here. The official client must refresh
  // against its normal OAuth host, then call gmail.googleapis.com via FAB's
  // process-scoped proxy and CA settings.
  auth.setCredentials({
    access_token: "expired",
    expiry_date: Date.now() - 60_000,
    refresh_token: "fab-refresh-token",
  });
  gmail = google.gmail({version: "v1", auth});
}

const operations = {};
const before = await gmail.users.messages.list({userId: "me", maxResults: 50});
assert.ok(before.data.messages?.length, "expected readable messages in the Acme environment");
const beforeProfile = await gmail.users.getProfile({userId: "me"});
assert.equal(beforeProfile.data.messagesTotal, 28, "expected the Acme environment");
operations.read = "passed";

const raw = Buffer.from(
  [
    "From: qa@acme.test",
    "To: support@acme.test",
    "Subject: SDK conformance",
    "",
    "Sent through the official Google APIs Node client.",
  ].join("\r\n"),
).toString("base64url");
const sent = await gmail.users.messages.send({userId: "me", requestBody: {raw}});
assert.ok(sent.data.id, "send should return a Gmail message ID");
operations.send = "passed";

// Mail that arrives during a run: insert it, then find it with the grouped,
// time-windowed search a poller sends.
const windowStart = Math.floor(Date.now() / 1000) - 300;
const arriving = Buffer.from(
  [
    "From: Quinn Park <quinn@contoso.example>",
    "To: support@acme.test",
    "Subject: SDK conformance arrival",
    "",
    "Inserted through the official Google APIs Node client.",
  ].join("\r\n"),
).toString("base64url");
const inserted = await gmail.users.messages.insert({userId: "me", requestBody: {raw: arriving, labelIds: ["INBOX", "UNREAD"]}});
assert.ok(inserted.data.id, "insert should return a Gmail message ID");
const arrived = await gmail.users.messages.list({userId: "me", q: `(in:inbox from:quinn@contoso.example) after:${windowStart}`});
assert.deepEqual(arrived.data.messages?.map((message) => message.id), [inserted.data.id], "windowed search should find only the inserted message");
operations.insert = "passed";

const afterProfile = await gmail.users.getProfile({userId: "me"});
assert.equal(afterProfile.data.messagesTotal, 30, "sent and inserted messages should persist");
operations.persistence = "passed";

// Drafts: create, read in each format, list, update, send, delete.
const draftRaw = (subject, body) =>
  Buffer.from(["From: qa@acme.test", "To: support@acme.test", `Subject: ${subject}`, "", body].join("\r\n")).toString("base64url");
const draft = await gmail.users.drafts.create({userId: "me", requestBody: {message: {raw: draftRaw("SDK draft", "First version.")}}});
assert.ok(draft.data.id && draft.data.message?.id, "drafts.create should return a draft id and message");
assert.ok(draft.data.message.labelIds.includes("DRAFT"), "a draft's message carries the DRAFT label");
const draftRaw2 = await gmail.users.drafts.get({userId: "me", id: draft.data.id, format: "raw"});
assert.match(Buffer.from(draftRaw2.data.message.raw, "base64url").toString(), /Subject: SDK draft/);
const draftListed = await gmail.users.drafts.list({userId: "me"});
assert.deepEqual(draftListed.data.drafts?.map((entry) => entry.id), [draft.data.id]);
const draftInMessages = await gmail.users.messages.list({userId: "me", q: "in:drafts"});
assert.deepEqual(draftInMessages.data.messages?.map((message) => message.id), [draft.data.message.id]);
const updatedDraft = await gmail.users.drafts.update({
  userId: "me", id: draft.data.id, requestBody: {message: {raw: draftRaw("SDK draft v2", "Second version.")}},
});
assert.equal(updatedDraft.data.id, draft.data.id, "update keeps the draft id");
const sentDraft = await gmail.users.drafts.send({userId: "me", requestBody: {id: draft.data.id}});
assert.ok(sentDraft.data.labelIds.includes("SENT") && !sentDraft.data.labelIds.includes("DRAFT"), "send moves the draft into SENT");
await assert.rejects(gmail.users.drafts.get({userId: "me", id: draft.data.id}), (error) => error.code === 404);
const doomed = await gmail.users.drafts.create({userId: "me", requestBody: {message: {raw: draftRaw("SDK doomed", "Delete me.")}}});
await gmail.users.drafts.delete({userId: "me", id: doomed.data.id});
await assert.rejects(gmail.users.drafts.get({userId: "me", id: doomed.data.id}), (error) => error.code === 404);
operations.drafts = "passed";

// An operation the sandbox lacks answers like Google's front end (a 404
// page), not with a Fabricate-specific error.
await assert.rejects(gmail.users.settings.filters.list({userId: "me"}), (error) => {
  assert.equal(Number(error.status ?? error.response?.status ?? error.code), 404);
  assert.doesNotMatch(String(error.message) + JSON.stringify(error.response?.data ?? ""), /INVALID_ARGUMENT|no matching operation/);
  return true;
});
operations.unimplemented = "passed";

const modeReport = {
  messagesAfter: afterProfile.data.messagesTotal,
  messagesBefore: beforeProfile.data.messagesTotal,
  operations,
  status: "passed",
};
const reportPath = process.env.FAB_COMPATIBILITY_REPORT;
if (reportPath) {
  let report = {
    api: "Gmail API v1",
    environment: {label: "Acme Gmail", manifest: "environments/acme-gmail.yaml", messages: 28},
    integration: "gmail",
    modes: {},
    operationLabels: {
      drafts: "Create, update, send and delete drafts",
      insert: "Deliver and search new mail",
      persistence: "Confirm persistence",
      read: "Read mailbox",
      send: "Send message",
      unimplemented: "Unknown operation answers like Google",
    },
    testedAt: new Date().toISOString(),
    testedCommit: process.env.FAB_COMPATIBILITY_COMMIT ?? "unknown",
    verification: {
      client: `googleapis@${process.env.FAB_COMPATIBILITY_SDK_VERSION ?? "unknown"}`,
      kind: "official-sdk",
      label: "Official SDK",
      title: "Official SDK verification",
    },
  };
  try {
    report = JSON.parse(await readFile(reportPath, "utf8"));
  } catch (error) {
    if (error?.code !== "ENOENT") throw error;
  }
  report.modes[mode] = modeReport;
  report.testedAt = new Date().toISOString();
  await writeFile(reportPath, `${JSON.stringify(report, null, 2)}\n`);
}

console.log(JSON.stringify({mode, ...modeReport, sentID: sent.data.id}));
