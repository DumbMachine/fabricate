import { defineConfig } from "vite"
import react from "@vitejs/plugin-react"

// One build publishes every resource app under /apps/. Asset URLs are
// absolute, so a scenario path of any depth can load the same bundle.
export default defineConfig({
  base: "/apps/",
  build: {
    outDir: "../../sandboxui/ui",
    emptyOutDir: true,
    rollupOptions: {
      input: {
        asana: "asana/index.html",
        attio: "attio/index.html",
        close: "close/index.html",
        cloudflare: "cloudflare/index.html",
        digitalocean: "digitalocean/index.html",
        gmail: "gmail/index.html",
        hubspot: "hubspot/index.html",
        intercom: "intercom/index.html",
        mailchimp: "mailchimp/index.html",
        mailgun: "mailgun/index.html",
        pipedrive: "pipedrive/index.html",
        resend: "resend/index.html",
        sendgrid: "sendgrid/index.html",
        zohodesk: "zohodesk/index.html",
        zohocrm: "zohocrm/index.html",
      },
    },
  },
  plugins: [react()],
  server: {
    port: 4174,
    strictPort: true,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:4173",
        changeOrigin: true,
      },
    },
  },
})
