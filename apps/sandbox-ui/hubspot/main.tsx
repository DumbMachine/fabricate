import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { HubSpotApp } from "./app.tsx"
import type { HubSpotState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<HubSpotState> render={(loaded) => <HubSpotApp state={loaded.document.state} />} />,
)
