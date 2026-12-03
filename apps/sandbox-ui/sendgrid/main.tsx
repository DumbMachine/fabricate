import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { SendGridApp } from "./app.tsx"
import type { SendGridState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<SendGridState> render={(loaded) => <SendGridApp state={loaded.document.state} />} />,
)
