import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { CloseApp } from "./app.tsx"
import type { CloseState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<CloseState> render={(loaded) => <CloseApp state={loaded.document.state} />} />,
)
