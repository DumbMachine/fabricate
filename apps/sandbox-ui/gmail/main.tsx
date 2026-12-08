import "@fontsource/roboto/latin-400.css"
import "@fontsource/roboto/latin-500.css"
import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { GmailApp } from "./app.tsx"
import type { GmailState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<GmailState> render={(loaded) => <GmailApp state={loaded.document.state} />} />,
)
