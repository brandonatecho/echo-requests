import { FileText, Upload, X } from "lucide-react"
import { useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"

const FORMATS =
  "requirements.txt · package.json · package-lock.json · go.mod · pom.xml · *.csproj · packages.config · Pipfile.lock · poetry.lock · CycloneDX SBOM (.json)"

export function UploadCard({ busy, onCheck, onOpenDoc }: { busy: boolean; onCheck: (files: File[], list: string) => void; onOpenDoc: (slug: string) => void }) {
  const [files, setFiles] = useState<File[]>([])
  const [list, setList] = useState("")
  const [over, setOver] = useState(false)
  const picker = useRef<HTMLInputElement>(null)

  const add = (incoming: FileList | null) => {
    if (incoming) setFiles((f) => [...f, ...Array.from(incoming)])
  }
  const empty = files.length === 0 && list.trim() === ""

  return (
    <Card>
      <CardHeader>
        <CardTitle>Add your dependencies</CardTitle>
        <CardDescription>
          A version the file pins is checked as written. Anything without one (no version, or a range like ^1.2) is checked at its latest
          version.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        <button
          type="button"
          onClick={() => picker.current?.click()}
          onDragEnter={(e) => { e.preventDefault(); setOver(true) }}
          onDragOver={(e) => { e.preventDefault(); setOver(true) }}
          onDragLeave={() => setOver(false)}
          onDrop={(e) => { e.preventDefault(); setOver(false); add(e.dataTransfer.files) }}
          className={`grid cursor-pointer justify-items-center gap-1 rounded-xl border-2 border-dashed px-6 py-8 text-center transition-colors outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 ${
            over ? "border-ring bg-muted" : "border-input hover:bg-muted/50"
          }`}
        >
          <Upload className="size-5 text-muted-foreground" aria-hidden />
          <span className="text-sm font-medium">Drop files here, or click to choose</span>
          <span className="max-w-xl text-xs text-muted-foreground">{FORMATS}</span>
        </button>
        <p className="-mt-2 text-xs text-muted-foreground">
          What is read from each file, and what is left out:{" "}
          <button type="button" className="underline underline-offset-4 hover:text-foreground" onClick={() => onOpenDoc("supported-files")}>
            supported files
          </button>
          .
        </p>
        <input ref={picker} type="file" multiple hidden onChange={(e) => { add(e.target.files); e.target.value = "" }} />

        {files.length > 0 && (
          <ul className="flex flex-wrap gap-2" aria-label="Files to check">
            {files.map((f, i) => (
              <li key={`${f.name}-${i}`} className="flex items-center gap-1.5 rounded-full border bg-card py-0.5 pr-1 pl-2.5 text-sm">
                <FileText className="size-3.5 text-muted-foreground" aria-hidden />
                {f.name}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  aria-label={`Remove ${f.name}`}
                  onClick={() => setFiles((all) => all.filter((_, j) => j !== i))}
                >
                  <X />
                </Button>
              </li>
            ))}
          </ul>
        )}

        <div className="grid gap-2">
          <Label htmlFor="list">Or paste a list</Label>
          <Textarea
            id="list"
            value={list}
            onChange={(e) => setList(e.target.value)}
            spellCheck={false}
            className="min-h-24 font-mono text-xs md:text-xs"
            placeholder={"npm/axios=1.6.7\nmaven/org.apache.logging.log4j:log4j-core=2.17.1\npypi/requests"}
          />
          <p className="text-xs text-muted-foreground">
            One <code>source/name=version</code> per line, or <code>source/name</code> for the latest.
          </p>
        </div>

        <div>
          <Button disabled={busy || empty} onClick={() => onCheck(files, list)}>
            {busy ? "Checking…" : "Check against Echo"}
          </Button>
          {busy && <span role="status" className="ml-3 text-sm text-muted-foreground">Looking up latest versions and asking Echo. Large files take a moment.</span>}
        </div>
      </CardContent>
    </Card>
  )
}
