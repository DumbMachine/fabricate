import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import test from "node:test";

import {productScreens} from "./product-screens.ts";

const repo = fileURLToPath(new URL("../../../../", import.meta.url));
const pagesDir = path.join(repo, "packages/docs-content/resources/integrations");
const publicDir = path.join(repo, "apps/docs/public/product-screens");

function registeredScreens(): string[] {
  const source = fs.readFileSync(path.join(repo, "sandboxui/apps.go"), "utf8");
  return [...source.matchAll(/Resource:\s*"([^"]+)"/g)].map((match) => match[1]);
}

test("connector pages state whether a product screen exists", () => {
  const pages = fs.readdirSync(pagesDir).filter((name) => name.endsWith(".mdx") && name !== "index.mdx");
  assert.ok(pages.length > 0);
  for (const page of pages) {
    const id = page.slice(0, -4);
    const body = fs.readFileSync(path.join(pagesDir, page), "utf8");
    assert.match(body, /## Product screen\n\n<ProductScreen resource="([^"]+)" \/>/);
    const found = body.match(/<ProductScreen resource="([^"]+)" \/>/);
    assert.equal(found?.[1], id, page);
  }
});

test("product screens match sandboxui.Apps and shipped screenshots", () => {
  const registered = new Set(registeredScreens());
  const pages = new Set(
    fs
      .readdirSync(pagesDir)
      .filter((name) => name.endsWith(".mdx") && name !== "index.mdx")
      .map((name) => name.slice(0, -4)),
  );
  assert.deepEqual([...registered].filter((id) => !pages.has(id)).sort(), ["zohocrm", "zohodesk"]);
  for (const id of registered) {
    if (!pages.has(id)) continue;
    assert.ok(productScreens[id], id);
  }
  for (const [id, screen] of Object.entries(productScreens)) {
    assert.equal(registered.has(id), true, id);
    assert.ok(screen.shots.length > 0, id);
    for (const shot of screen.shots) {
      assert.equal(shot.src.startsWith("/docs/product-screens/"), true, shot.src);
      const file = path.join(publicDir, path.basename(shot.src));
      assert.equal(fs.existsSync(file), true, file);
    }
  }
});
