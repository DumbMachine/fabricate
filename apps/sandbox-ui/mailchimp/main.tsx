import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { MailchimpApp } from "./app.tsx"
import type { MailchimpState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<MailchimpState> render={(loaded) => <MailchimpApp state={loaded.document.state} />} />,
)
