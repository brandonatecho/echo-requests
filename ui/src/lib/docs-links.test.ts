import { describe, expect, it } from "vitest"
import { resolveDocLink } from "@/lib/docs-links"

describe("resolveDocLink", () => {
  it("opens guides in the app, with or without the docs/ prefix and numeric order prefix", () => {
    expect(resolveDocLink("03-supported-files.md")).toEqual({ kind: "guide", slug: "supported-files", anchor: undefined })
    expect(resolveDocLink("docs/01-install.md")).toEqual({ kind: "guide", slug: "install", anchor: undefined })
    expect(resolveDocLink("./06-troubleshooting.md#symptoms")).toEqual({ kind: "guide", slug: "troubleshooting", anchor: "symptoms" })
  })
  it("maps the README to the overview", () => {
    expect(resolveDocLink("README.md")).toEqual({ kind: "guide", slug: "overview", anchor: undefined })
  })
  it("scrolls within the page for #anchors", () => {
    expect(resolveDocLink("#quick-start")).toEqual({ kind: "anchor", id: "quick-start" })
  })
  it("sends external links and GitHub-only files outside the app", () => {
    expect(resolveDocLink("https://example.com/x")).toEqual({ kind: "external", href: "https://example.com/x" })
    expect(resolveDocLink("CONTRIBUTING.md")).toMatchObject({ kind: "external", href: expect.stringContaining("echo-requests/blob/main/CONTRIBUTING.md") })
    expect(resolveDocLink("LICENSE")).toMatchObject({ kind: "external" })
  })
})
