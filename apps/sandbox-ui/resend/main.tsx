import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { ResendApp } from "./app.tsx"
import type { ResendState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<ResendState> render={(loaded) => <ResendApp state={loaded.document.state} />} />,
)
