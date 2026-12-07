import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { StatusPill } from "@/components/status-badge"
import type { CheckResponse } from "@/lib/api"
import { STATUSES, STATUS_LABEL, versionLabel } from "@/lib/status"

export function Results({ result }: { result: CheckResponse }) {
  const total = result.entries.length
  return (
    <div className="grid gap-4">
      <div className="grid grid-cols-[repeat(auto-fit,minmax(9rem,1fr))] gap-3">
        {STATUSES.filter((s) => result.counts[s]).map((s) => (
          <Card key={s} size="sm">
            <CardContent className="grid gap-1">
              <span className="font-heading text-3xl font-extrabold tracking-tight">{result.counts[s]}</span>
              <span className="text-xs text-muted-foreground">{STATUS_LABEL[s]}</span>
            </CardContent>
          </Card>
        ))}
      </div>

      {result.warnings && result.warnings.length > 0 && (
        <Alert>
          <AlertTitle>Not checked ({result.warnings.length})</AlertTitle>
          <AlertDescription>
            <ul className="list-disc pl-4">
              {result.warnings.map((w, i) => <li key={i}>{w}</li>)}
            </ul>
          </AlertDescription>
        </Alert>
      )}

      <Card>
        <CardHeader>
          <CardTitle>Dependencies</CardTitle>
          <CardDescription>
            {total} checked from {result.files.length} {result.files.length === 1 ? "source" : "sources"}. What needs attention is first.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Package</TableHead>
                <TableHead>Version checked</TableHead>
                <TableHead>Echo</TableHead>
                <TableHead>Where</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {result.entries.map((e, i) => (
                <TableRow key={`${e.source}/${e.name}@${e.checked}/${i}`}>
                  <TableCell className="font-mono text-xs break-all whitespace-normal">{e.source}/{e.name}</TableCell>
                  <TableCell className="font-mono text-xs whitespace-normal">{versionLabel(e)}</TableCell>
                  <TableCell className="whitespace-normal">
                    <StatusPill status={e.status} />
                    {e.echoVersion && e.echoVersion !== e.checked && (
                      <div className="mt-1 font-mono text-xs text-muted-foreground">as {e.echoVersion}</div>
                    )}
                    {e.detail && e.status !== "patched" && e.status !== "available" && (
                      <div className="mt-1 text-xs text-muted-foreground">{e.detail}</div>
                    )}
                  </TableCell>
                  <TableCell className="text-xs whitespace-normal text-muted-foreground">
                    {e.file}
                    {e.spec ? ` (${e.spec})` : ""}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </CardContent>
      </Card>
    </div>
  )
}
