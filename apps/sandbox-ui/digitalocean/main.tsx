import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { DigitalOceanApp } from "./app.tsx"
import type { DigitalOceanState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<DigitalOceanState> render={(loaded) => <DigitalOceanApp state={loaded.document.state} />} />,
)
