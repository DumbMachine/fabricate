import "@fontsource/lato/latin-400.css"
import "@fontsource/lato/latin-700.css"
import { createRoot } from "react-dom/client"
import { SandboxApp } from "@fabricate/sandbox-ui"
import { DeskApp } from "./app.tsx"
import type { DeskState } from "./types.ts"
import "./styles.css"

const root = document.getElementById("root")
if (!root) throw new Error("missing root")

createRoot(root).render(
  <SandboxApp<DeskState> render={(loaded) => <DeskApp state={loaded.document.state} />} />,
)
