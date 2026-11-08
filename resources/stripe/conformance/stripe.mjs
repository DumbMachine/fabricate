import assert from "node:assert/strict";
import http from "node:http";
import {readFile, writeFile} from "node:fs/promises";
import tls from "node:tls";

import Stripe from "stripe";

const [mode] = process.argv.slice(2);
if (mode !== "direct" && mode !== "proxy") {
  throw new Error("usage: node stripe.mjs <direct|proxy>");
}

const token = process.env.FAB_STRIPE_TOKEN;
if (!token) {
  throw new Error("FAB_STRIPE_TOKEN is required");
}

// stripe-node's Node HTTP client sets TLS ciphers, and Node then ignores a
// custom agent. Proxy mode uses fetch over an explicit CONNECT tunnel.
function responseFromRaw(buf) {
  const text = buf.toString("latin1");
  const split = text.indexOf("\r\n\r\n");
  if (split < 0) throw new Error("stripe proxy: short HTTP response");
  const head = text.slice(0, split).split("\r\n");
  const status = Number(head[0].split(" ")[1]);
  const headers = new Headers();
  for (const line of head.slice(1)) {
    const index = line.indexOf(":");
    if (index > 0) headers.append(line.slice(0, index).trim(), line.slice(index + 1).trim());
  }
  let body = buf.subarray(Buffer.byteLength(text.slice(0, split + 4), "latin1"));
  if ((headers.get("transfer-encoding") || "").includes("chunked")) {
    const parts = [];
    let offset = 0;
    while (offset < body.length) {
      const lineEnd = body.indexOf("\r\n", offset);
      if (lineEnd < 0) break;
      const size = Number.parseInt(body.subarray(offset, lineEnd).toString(), 16);
      if (!Number.isFinite(size)) break;
      const start = lineEnd + 2;
      if (size === 0) break;
      parts.push(body.subarray(start, start + size));
      offset = start + size + 2;
    }
    body = Buffer.concat(parts);
  }
  return new Response(body, {status, headers});
}

function proxyFetch(proxyURL) {
  const proxy = new URL(proxyURL);
  return (input, init = {}) => new Promise((resolve, reject) => {
    const url = new URL(typeof input === "string" ? input : input.url);
    const port = url.port || (url.protocol === "https:" ? "443" : "80");
    const connect = http.request({
      host: proxy.hostname,
      port: proxy.port,
      method: "CONNECT",
      path: `${url.hostname}:${port}`,
      headers: {Host: `${url.hostname}:${port}`},
    });
    const fail = (error) => {
      connect.destroy();
      reject(error);
    };
    connect.once("error", fail);
    connect.once("connect", (res, socket) => {
      if (res.statusCode !== 200) {
        socket.destroy();
        fail(new Error(`proxy CONNECT failed: ${res.statusCode}`));
        return;
      }
      const secure = tls.connect({socket, servername: url.hostname});
      secure.once("error", fail);
      secure.once("secureConnect", () => {
        const headers = new Headers(init.headers || {});
        headers.set("host", url.hostname);
        headers.set("connection", "close");
        const body = init.body == null ? Buffer.alloc(0) : Buffer.from(init.body);
        if (body.length > 0) headers.set("content-length", String(body.length));
        const lines = [`${init.method || "GET"} ${url.pathname}${url.search} HTTP/1.1`];
        headers.forEach((value, key) => lines.push(`${key}: ${value}`));
        secure.write(`${lines.join("\r\n")}\r\n\r\n`);
        if (body.length > 0) secure.write(body);
        const chunks = [];
        secure.on("data", (chunk) => chunks.push(chunk));
        secure.on("end", () => {
          try {
            resolve(responseFromRaw(Buffer.concat(chunks)));
          } catch (error) {
            fail(error);
          }
        });
        secure.on("error", fail);
      });
    });
    connect.end();
  });
}

const options = {telemetry: false, maxNetworkRetries: 0};
if (mode === "direct") {
  const serviceURL = process.env.FAB_STRIPE_URL;
  if (!serviceURL) {
    throw new Error("FAB_STRIPE_URL is required in direct mode");
  }
  const url = new URL(serviceURL);
  options.host = url.hostname;
  options.port = Number(url.port || (url.protocol === "https:" ? 443 : 80));
  options.protocol = url.protocol.replace(":", "");
} else {
  const proxy = process.env.HTTPS_PROXY || process.env.https_proxy;
  if (!proxy) {
    throw new Error("HTTPS_PROXY is required in proxy mode");
  }
  options.httpClient = Stripe.createFetchHttpClient(proxyFetch(proxy));
}

const stripe = new Stripe(token, options);
const before = await stripe.customers.list({limit: 100});
assert.ok(before.data.some((customer) => customer.email === "dana@northwind.example"), "expected the Acme customers");

const created = await stripe.customers.create({
  email: "sdk@acme.example",
  name: "SDK Check",
  metadata: {source: "sdk"},
});
assert.equal(created.object, "customer");
assert.equal(created.metadata.source, "sdk");

const events = await stripe.events.list({limit: 1, type: "customer.created"});
assert.equal(events.data[0]?.type, "customer.created");
assert.equal(events.data[0]?.data.object.id, created.id);

const again = await stripe.customers.retrieve(created.id);
assert.equal(again.email, "sdk@acme.example");
assert.equal(again.name, "SDK Check");

const modeReport = {
  messagesAfter: before.data.length + 1,
  messagesBefore: before.data.length,
  operations: {read: "passed", write: "passed", persistence: "passed"},
  status: "passed",
};
const reportPath = process.env.FAB_COMPATIBILITY_REPORT;
if (reportPath) {
  let report = {
    api: "Stripe API 2026-09-30.endive",
    environment: {label: "Acme Stripe", manifest: "environments/acme-stripe.yaml", messages: 3},
    integration: "stripe",
    modes: {},
    operationLabels: {
      persistence: "Read the customer back",
      read: "List customers and events",
      write: "Create a customer",
    },
    testedAt: new Date().toISOString(),
    testedCommit: process.env.FAB_COMPATIBILITY_COMMIT ?? "unknown",
    verification: {
      client: `stripe@${process.env.FAB_COMPATIBILITY_SDK_VERSION ?? "unknown"}`,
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
  report.verification = {
    client: `stripe@${process.env.FAB_COMPATIBILITY_SDK_VERSION ?? "unknown"}`,
    kind: "official-sdk",
    label: "Official SDK",
    title: "Official SDK verification",
  };
  await writeFile(reportPath, `${JSON.stringify(report, null, 2)}\n`);
}

console.log(JSON.stringify({mode, ...modeReport, customer: created.id}));
