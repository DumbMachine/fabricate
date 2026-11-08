import assert from "node:assert/strict";
import {readFile, writeFile} from "node:fs/promises";

import {google} from "googleapis";

const [mode] = process.argv.slice(2);
if (mode !== "direct" && mode !== "proxy") {
  throw new Error("usage: node googleapis.mjs <direct|proxy>");
}

const token = process.env.FAB_GOOGLECALENDAR_TOKEN;
if (!token) {
  throw new Error("FAB_GOOGLECALENDAR_TOKEN is required");
}

const auth = new google.auth.OAuth2("fab-client", "fab-secret");
let calendar;
if (mode === "direct") {
  const serviceURL = process.env.FAB_GOOGLECALENDAR_URL;
  if (!serviceURL) {
    throw new Error("FAB_GOOGLECALENDAR_URL is required in direct mode");
  }
  // google-auth-library refreshes within five minutes of expiry. Keep the
  // direct credential comfortably outside that window; proxy mode below is
  // deliberately expired to prove the synthetic refresh route.
  auth.setCredentials({access_token: token, expiry_date: Date.now() + 60 * 60 * 1_000});
  calendar = google.calendar({
    version: "v3",
    auth,
    rootUrl: `${serviceURL.replace(/\/$/, "")}/`,
  });
} else {
  // Do not configure a Fabricate URL here. The official client must refresh
  // against oauth2.googleapis.com, then call www.googleapis.com via FAB's
  // process-scoped proxy and CA settings.
  auth.setCredentials({
    access_token: "expired",
    expiry_date: Date.now() - 60_000,
    refresh_token: "fab-refresh-token",
  });
  calendar = google.calendar({version: "v3", auth});
}

const operations = {};
const primary = await calendar.calendars.get({calendarId: "primary"});
assert.equal(primary.data.id, "ops@acme.example", "primary should resolve to the viewer");
operations.read = "passed";

const inserted = await calendar.events.insert({
  calendarId: "primary",
  requestBody: {
    summary: "SDK conformance",
    start: {dateTime: "2026-11-08T18:00:00Z"},
    end: {dateTime: "2026-11-08T18:30:00Z"},
  },
});
assert.ok(inserted.data.id, "insert should return a Calendar event id");
operations.insert = "passed";

// Seeded Acme events were last modified before September 2026. The inserted
// event is the only one in this window, and updated order is ascending.
const listed = await calendar.events.list({
  calendarId: "primary",
  updatedMin: "2026-09-01T00:00:00.000Z",
  orderBy: "updated",
  singleEvents: true,
  showDeleted: false,
  maxResults: 250,
});
const ids = (listed.data.items ?? []).map((item) => item.id);
assert.deepEqual(ids, [inserted.data.id], "updated order should place the inserted event last");
operations.list = "passed";

const modeReport = {
  messagesAfter: 10,
  messagesBefore: 9,
  operations,
  status: "passed",
};
const reportPath = process.env.FAB_COMPATIBILITY_REPORT;
if (reportPath) {
  let report = {
    api: "Google Calendar API v3",
    environment: {label: "Acme Google Calendar", manifest: "environments/acme-googlecalendar.yaml", messages: 9},
    integration: "googlecalendar",
    modes: {},
    operationLabels: {
      insert: "Insert event",
      list: "List events by updated",
      read: "Resolve primary calendar",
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

console.log(JSON.stringify({mode, ...modeReport, eventID: inserted.data.id}));
