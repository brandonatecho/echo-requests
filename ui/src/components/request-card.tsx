import { Check, Send } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { requestPackages, type Filing } from "@/lib/api"

/** Step 3: ask Echo for what it doesn't have. Nothing is filed until the button is pressed. */
export function RequestCard({ filing }: { filing: Filing }) {
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<Filing | null>(null)
  const [error, setError] = useState("")

  if (filing.toFile.length === 0 && filing.alreadyRequested.length === 0) return null

  const send = async () => {
    setBusy(true)
    setError("")
    try {
      const res = await requestPackages(filing.toFile)
      setDone(res.filing)
      toast.success(`Echo received your request for ${res.filing.filed.length} ${res.filing.filed.length === 1 ? "package" : "packages"}`)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Request what's missing</CardTitle>
        <CardDescription>
          Echo reviews each request. There is no delivery date; follow them under Artifact Requests in the Echo platform.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        {filing.toFile.length > 0 && (
          <ul className="grid gap-1 font-mono text-xs" aria-label="Packages to request">
            {filing.toFile.map((v) => <li key={v}>{v}</li>)}
          </ul>
        )}
        {filing.alreadyRequested.length > 0 && (
          <p className="text-xs text-muted-foreground">
            Already requested, left out ({filing.alreadyRequested.length}): <span className="font-mono">{filing.alreadyRequested.join(", ")}</span>
          </p>
        )}
        {done ? (
          <Alert>
            <Check />
            <AlertTitle>Echo received your request for {done.filed.length} {done.filed.length === 1 ? "package" : "packages"}.</AlertTitle>
            <AlertDescription>
              Request {done.requestIds.length === 1 ? "id" : "ids"}: {done.requestIds.join(", ")}.
              {done.refused.length > 0 && (
                <ul className="mt-1 list-disc pl-4">
                  {done.refused.map((r) => <li key={r.value}>Echo refused {r.value}: {r.reason}</li>)}
                </ul>
              )}
            </AlertDescription>
          </Alert>
        ) : (
          filing.toFile.length > 0 && (
            <div>
              <Button disabled={busy} onClick={send}>
                <Send />
                {busy ? "Sending…" : `Request ${filing.toFile.length} ${filing.toFile.length === 1 ? "package" : "packages"} from Echo`}
              </Button>
            </div>
          )
        )}
        {error && (
          <Alert variant="destructive">
            <AlertTitle>Not sent</AlertTitle>
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
      </CardContent>
    </Card>
  )
}
