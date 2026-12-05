import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { AsanaApp } from "./app.tsx"
import type { AsanaState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<AsanaState> render={(loaded) => <AsanaApp state={loaded.document.state} />} />,
)
