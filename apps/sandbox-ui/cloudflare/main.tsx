import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { CloudflareApp } from "./app.tsx"
import type { CloudflareState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<CloudflareState> render={(loaded) => <CloudflareApp state={loaded.document.state} />} />,
)
