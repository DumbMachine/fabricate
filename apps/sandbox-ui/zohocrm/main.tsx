import "@fontsource/lato/latin-400.css"
import "@fontsource/lato/latin-700.css"
import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { CrmApp } from "./app.tsx"
import type { CrmState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<CrmState> render={(loaded) => <CrmApp state={loaded.document.state} />} />,
)
