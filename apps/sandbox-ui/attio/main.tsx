import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { AttioApp } from "./app.tsx"
import type { AttioState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<AttioState> render={(loaded) => <AttioApp state={loaded.document.state} />} />,
)
