import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { PipedriveApp } from "./app.tsx"
import type { PipedriveState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<PipedriveState> render={(loaded) => <PipedriveApp state={loaded.document.state} />} />,
)
