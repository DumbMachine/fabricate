# Sandbox product UI

`@fabricate/sandbox-ui` is the shared runtime for product screens that show a
Fabricate scenario. Every resource app uses this library and the same
deployment: one Vite project, one embedded bundle, one console route.

An app renders the scenario `state`. It does not need to implement the
provider's workflows. The page exists so a person can see that data in the
product's own interface.

## Page

The console serves an app at:

```text
/apps/<resource>/<scenario id>/
```

The HTML carries a bootstrap script, `#fabricate-sandbox-ui`, with the
resource, scenario id, and document URL. `SandboxApp` fetches
`GET /api/scenarios/<id>/document` and calls `render` with the document.

A running sandbox opens the same page with `?sandbox=<sandbox id>&service=<service name>`.
`SandboxApp` then reads `GET /api/sessions/<id>/state` and uses that service's
current document. The product component still receives `state`.

## Add an app

1. Create `apps/sandbox-ui/<resource>/` with `index.html`, `main.tsx`, and the
   product view. Copy the bootstrap script from `zohodesk/index.html` and set
   `resource` and `displayName`.
2. Mount the view with `SandboxApp` from `@fabricate/sandbox-ui`:

```tsx
import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { Product } from "./app.tsx"
import type { ProductState } from "./types.ts"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")
createRoot(root).render(
  <SandboxApp<ProductState>
    render={(loaded) => <Product state={loaded.document.state} />}
  />,
)
```

3. Add the HTML entry to `rollupOptions.input` in `apps/sandbox-ui/vite.config.ts`.
4. Register the resource id and display name in `sandboxui/apps.go`.
5. Run `make sandbox-ui`. That writes the bundle the console embeds from
   `sandboxui/ui`.

The scenario page and the running sandbox page link here when the resource has
an app. API scenarios keep their normal start action. A resource that does not
have an API yet can still ship a view: put scenario documents in
`sandboxui/scenarios/<resource>/*.json`. They appear in the catalog and open
the product UI, and they cannot be started as API sandboxes.

During UI work, `pnpm --filter @fabricate/sandbox-apps dev` serves the apps at
`http://127.0.0.1:4174/apps/<resource>/?scenario=<id>` and proxies `/api` to a
console on port 4173.
