import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { MailgunApp } from "./app.tsx"
import type { MailgunState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<MailgunState> render={(loaded) => <MailgunApp state={loaded.document.state} />} />,
)
