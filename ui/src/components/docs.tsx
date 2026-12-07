import { Children, isValidElement, useEffect, useState, type ReactNode } from "react"
import ReactMarkdown from "react-markdown"
import rehypeSlug from "rehype-slug"
import remarkGfm from "remark-gfm"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { guides as fetchGuides, guide as fetchGuide, type Guide } from "@/lib/api"
import { resolveDocLink } from "@/lib/docs-links"

function textOf(node: ReactNode): string {
  if (typeof node === "string" || typeof node === "number") return String(node)
  if (Array.isArray(node)) return node.map(textOf).join("")
  if (isValidElement<{ children?: ReactNode }>(node)) return textOf(node.props.children)
  return ""
}

function CodeBlock({ children }: { children?: ReactNode }) {
  const [copied, setCopied] = useState(false)
  const text = textOf(Children.toArray(children)).replace(/\n$/, "")
  return (
    <div className="group relative">
      <pre>{children}</pre>
      <Button
        size="xs"
        variant="outline"
        className="absolute top-2 right-2 opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
        onClick={() => {
          void navigator.clipboard.writeText(text).then(() => {
            setCopied(true)
            setTimeout(() => setCopied(false), 1500)
          })
        }}
      >
        {copied ? "Copied" : "Copy"}
      </Button>
    </div>
  )
}

/** The built-in guides: the Markdown files embedded in the binary, rendered in the app. */
export function Docs({
  slug, anchor, onNavigate,
}: { slug: string; anchor?: string; onNavigate: (slug: string, anchor?: string) => void }) {
  const [guides, setGuides] = useState<Guide[]>([])
  const [md, setMd] = useState<{ slug: string; text: string } | null>(null)
  const [error, setError] = useState<string>()

  useEffect(() => {
    fetchGuides().then(setGuides, (e) => setError(e instanceof Error ? e.message : String(e)))
  }, [])

  useEffect(() => {
    let cancelled = false
    fetchGuide(slug).then(
      (text) => {
        if (!cancelled) {
          setMd({ slug, text })
          setError(undefined)
        }
      },
      (e) => !cancelled && setError(e instanceof Error ? e.message : String(e)),
    )
    return () => {
      cancelled = true
    }
  }, [slug])

  // After the guide renders, jump to the requested section (or to the top).
  useEffect(() => {
    if (!md || md.slug !== slug) return
    const el = anchor ? document.getElementById(anchor) : null
    if (el) el.scrollIntoView({ behavior: "smooth", block: "start" })
    else window.scrollTo({ top: 0 })
  }, [md, slug, anchor])

  return (
    <div className="grid gap-4 md:grid-cols-[14rem_1fr]">
      <nav aria-label="Guides" className="grid content-start gap-1">
        {guides.map((g) => (
          <button
            key={g.slug}
            onClick={() => onNavigate(g.slug)}
            className={`rounded-md px-3 py-1.5 text-left text-sm transition-colors hover:bg-muted ${
              g.slug === slug ? "bg-muted font-medium" : "text-muted-foreground"
            }`}
          >
            {g.title}
          </button>
        ))}
      </nav>
      <Card>
        <CardContent>
          {error && <p className="text-sm text-destructive">{error}</p>}
          {md && (
            <article className="prose prose-sm max-w-none dark:prose-invert prose-headings:font-heading prose-headings:tracking-tight prose-a:underline-offset-4 prose-code:rounded prose-code:bg-muted prose-code:px-1 prose-code:py-0.5 prose-code:font-normal prose-code:before:content-none prose-code:after:content-none prose-pre:bg-muted prose-pre:text-foreground prose-pre:[&_code]:bg-transparent prose-pre:[&_code]:p-0 prose-th:text-left">
              <ReactMarkdown
                skipHtml
                remarkPlugins={[remarkGfm]}
                rehypePlugins={[rehypeSlug]}
                components={{
                  a({ href, children }) {
                    if (!href) return <>{children}</>
                    const t = resolveDocLink(href)
                    if (t.kind === "external")
                      return <a href={t.href} target="_blank" rel="noreferrer">{children}</a>
                    return (
                      <a
                        href={href}
                        onClick={(e) => {
                          e.preventDefault()
                          if (t.kind === "anchor") document.getElementById(t.id)?.scrollIntoView({ behavior: "smooth", block: "start" })
                          else onNavigate(t.slug, t.anchor)
                        }}
                      >
                        {children}
                      </a>
                    )
                  },
                  pre: ({ children }) => <CodeBlock>{children}</CodeBlock>,
                  table: ({ children }) => (
                    <div className="overflow-x-auto">
                      <table>{children}</table>
                    </div>
                  ),
                }}
              >
                {md.text}
              </ReactMarkdown>
            </article>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
