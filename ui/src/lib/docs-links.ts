/** Where a link inside a guide points. */
export type DocTarget =
  | { kind: "anchor"; id: string }
  | { kind: "guide"; slug: string; anchor?: string }
  | { kind: "external"; href: string }

const REPO = "https://github.com/brandonatecho/echo-requests/blob/main/"

/** Classify a Markdown link. Guides link to each other as "03-using-the-ui.md#anchor" (and the
 *  README as "docs/03-using-the-ui.md"), which GitHub renders too; inside the app they open the
 *  guide instead. Other relative files (LICENSE, CONTRIBUTING.md) open on GitHub. */
export function resolveDocLink(href: string): DocTarget {
  if (href.startsWith("#")) return { kind: "anchor", id: decodeURIComponent(href.slice(1)) }
  if (/^[a-z][a-z0-9+.-]*:/i.test(href)) return { kind: "external", href }
  const [path, anchor] = href.split("#")
  const file = path.replace(/^\.\//, "").replace(/^docs\//, "")
  const m = /^(?:\d+-)?([a-z0-9-]+)\.md$/i.exec(file)
  if (m && !["contributing", "license", "security"].includes(m[1].toLowerCase())) {
    const slug = m[1].toLowerCase() === "readme" ? "overview" : m[1].toLowerCase()
    return { kind: "guide", slug, anchor: anchor ? decodeURIComponent(anchor) : undefined }
  }
  return { kind: "external", href: REPO + path.replace(/^\.\//, "") }
}
