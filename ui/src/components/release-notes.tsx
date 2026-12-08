import ReactMarkdown from "react-markdown"
import remarkGfm from "remark-gfm"
import { releaseNotesBody } from "@/lib/update"

/** A release's notes as Markdown. Loaded on demand, like the Docs tab, because the renderer is large. */
export default function ReleaseNotes({ notes }: { notes?: string }) {
  const body = releaseNotesBody(notes)
  if (!body) return <p className="text-sm text-muted-foreground">No release notes were published for this version.</p>
  return (
    <article className="prose prose-sm max-w-none dark:prose-invert prose-headings:font-heading prose-headings:tracking-tight prose-a:underline-offset-4 prose-code:rounded prose-code:bg-muted prose-code:px-1 prose-code:py-0.5 prose-code:font-normal prose-code:before:content-none prose-code:after:content-none">
      <ReactMarkdown skipHtml remarkPlugins={[remarkGfm]} components={{ a: ({ href, children }) => <a href={href} target="_blank" rel="noreferrer">{children}</a> }}>
        {body}
      </ReactMarkdown>
    </article>
  )
}
