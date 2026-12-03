import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { IntercomApp } from "./app.tsx"
import type { IntercomState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<IntercomState> render={(loaded) => <IntercomApp state={loaded.document.state} />} />,
)
