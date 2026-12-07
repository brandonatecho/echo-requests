import { lazy, Suspense, useRef, useState } from "react"
import { toast } from "sonner"
import { ThemeToggle } from "@/components/theme-toggle"
import { Results } from "@/components/results"
import { RequestCard } from "@/components/request-card"
import { UploadCard } from "@/components/upload-card"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import { checkDependencies, type CheckResponse } from "@/lib/api"
// The Markdown renderer is only needed for the Docs tab, so it loads on demand.
const Docs = lazy(() => import("@/components/docs").then((m) => ({ default: m.Docs })))

import logoDark from "@/assets/echo-logo-dark.svg"
import logoLight from "@/assets/echo-logo-light.svg"

export default function App() {
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<CheckResponse | null>(null)
  const [error, setError] = useState("")
  const top = useRef<HTMLDivElement>(null)
  const [tab, setTab] = useState("check")
  const [doc, setDoc] = useState<{ slug: string; anchor?: string }>({ slug: "overview" })
  const openDoc = (slug: string, anchor?: string) => {
    setDoc({ slug, anchor })
    setTab("docs")
  }

  const check = async (files: File[], list: string) => {
    setBusy(true)
    setError("")
    try {
      setResult(await checkDependencies(files, list))
      requestAnimationFrame(() => top.current?.scrollIntoView({ behavior: "smooth", block: "start" }))
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e)
      setError(msg)
      toast.error(msg)
    } finally {
      setBusy(false)
    }
  }

  return (
    <TooltipProvider delay={250}>
      <div className="mx-auto grid max-w-6xl gap-6 p-6">
        <header className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-4">
            <a href="https://echohq.com" target="_blank" rel="noreferrer" aria-label="Echo">
              <img src={logoLight} alt="Echo" className="h-7 dark:hidden" />
              <img src={logoDark} alt="Echo" className="hidden h-7 dark:block" />
            </a>
            <span aria-hidden className="h-6 w-px bg-border" />
            <div className="grid gap-0.5">
              <h1 className="text-xl font-extrabold tracking-tight">Echo Requests</h1>
              <p className="text-sm text-muted-foreground">Check your dependencies against Echo, and request the ones it doesn’t have.</p>
            </div>
          </div>
          <ThemeToggle />
        </header>

        <Tabs value={tab} onValueChange={(v) => setTab(String(v))}>
          <TabsList className="w-full">
            <TabsTrigger value="check" className="flex-1">Check</TabsTrigger>
            <TabsTrigger value="docs" className="flex-1">Docs</TabsTrigger>
          </TabsList>

          <TabsContent value="check" className="grid gap-6 pt-2">
            <UploadCard busy={busy} onCheck={check} onOpenDoc={openDoc} />
            {error && !busy && <p role="alert" className="text-sm text-destructive">{error}</p>}
            {result && (
              <div ref={top} className="grid scroll-mt-6 gap-4">
                <Results result={result} />
                <RequestCard key={result.entries.length + result.filing.toFile.join()} filing={result.filing} filingAs={result.filingAs} />
              </div>
            )}
          </TabsContent>

          <TabsContent value="docs" className="pt-2">
            <Suspense fallback={<p className="text-sm text-muted-foreground">Loading guides…</p>}>
              <Docs slug={doc.slug} anchor={doc.anchor} onNavigate={openDoc} />
            </Suspense>
          </TabsContent>
        </Tabs>

        <footer className="flex flex-wrap items-center justify-between gap-2 border-t pt-4 text-xs text-muted-foreground">
          <span>Built by <a className="underline-offset-4 hover:underline" href="https://echohq.com" target="_blank" rel="noreferrer">Echo</a></span>
          <span className="flex gap-4">
            <a className="underline-offset-4 hover:underline" href="https://docs.echohq.com" target="_blank" rel="noreferrer">Echo docs</a>
            <a className="underline-offset-4 hover:underline" href="https://app.echohq.com" target="_blank" rel="noreferrer">Echo platform</a>
          </span>
        </footer>
      </div>
      <Toaster />
    </TooltipProvider>
  )
}
