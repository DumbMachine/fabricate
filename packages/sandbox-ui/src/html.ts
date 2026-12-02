const allowedTags = new Set(["P", "BR", "STRONG", "B", "EM", "I", "A", "UL", "OL", "LI", "DIV", "SPAN"])

export function escapeText(value: string): string {
  return value.replace(/[&<>"']/g, (char) => {
    switch (char) {
      case "&":
        return "&amp;"
      case "<":
        return "&lt;"
      case ">":
        return "&gt;"
      case '"':
        return "&quot;"
      case "'":
        return "&#39;"
      default:
        return char
    }
  })
}

export function plainHtml(value: string): string {
  const body = escapeText(value).replace(/\n/g, "<br>")
  return `<p>${body}</p>`
}

// richHtml keeps the small set of markup scenario documents use for article
// and email bodies. Anything else becomes text.
export function richHtml(value: string): string {
  if (typeof DOMParser === "undefined") {
    return plainHtml(value.replace(/<[^>]*>/g, ""))
  }
  const parsed = new DOMParser().parseFromString(`<div>${value}</div>`, "text/html")
  const root = parsed.body.firstElementChild
  if (!root) return ""
  return serialize(root)
}

function serialize(node: Node): string {
  let out = ""
  for (const child of node.childNodes) {
    if (child.nodeType === Node.TEXT_NODE) {
      out += escapeText(child.textContent ?? "")
      continue
    }
    if (child.nodeType !== Node.ELEMENT_NODE) continue
    const element = child as HTMLElement
    if (!allowedTags.has(element.tagName)) {
      out += serialize(element)
      continue
    }
    if (element.tagName === "BR") {
      out += "<br>"
      continue
    }
    const name = element.tagName.toLowerCase()
    const attrs = element.tagName === "A" ? anchorAttrs(element.getAttribute("href")) : ""
    out += `<${name}${attrs}>${serialize(element)}</${name}>`
  }
  return out
}

function anchorAttrs(href: string | null): string {
  if (!href) return ""
  const trimmed = href.trim()
  if (!/^https?:\/\//i.test(trimmed) && !/^mailto:/i.test(trimmed)) return ""
  return ` href="${escapeText(trimmed)}" rel="noreferrer" target="_blank"`
}
