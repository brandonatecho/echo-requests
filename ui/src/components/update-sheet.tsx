import { ArrowUpCircle, ExternalLink, Loader2 } from "lucide-react"
import { lazy, Suspense } from "react"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { phaseOf, type Busy, type UpdateStatus } from "@/lib/update"

const ReleaseNotes = lazy(() => import("@/components/release-notes"))

/**
 * The update prompt. It opens on startup when there is a new release, and again from the header
 * button for anyone who skipped it or wants to read the notes first.
 */
export function UpdateSheet({
  name, open, status, busy, error, onClose, onInstall, onRestart, onSkip,
}: {
  name: string
  open: boolean
  status: UpdateStatus | null
  busy: Busy
  error: string
  onClose: () => void
  onInstall: () => void
  onRestart: () => void
  onSkip: (version: string) => void
}) {
  const phase = phaseOf(status)
  if (!status || phase === "off") return null
  const latest = status.latest ?? ""
  const working = busy === "installing" || busy === "restarting"

  return (
    <Sheet open={open} onOpenChange={(o) => !o && !working && onClose()}>
      <SheetContent className="data-[side=right]:w-full data-[side=right]:sm:max-w-lg">
        {phase === "installed" ? (
          <>
            <SheetHeader>
              <SheetTitle>Updated to {status.installed}</SheetTitle>
              <SheetDescription>Restart {name} to start using the new version. Nothing is lost: your work is not stored in the program.</SheetDescription>
            </SheetHeader>
            <div className="px-4 text-sm">
              {busy === "restarting" && (
                <p className="flex items-center gap-2 text-muted-foreground"><Loader2 className="size-4 animate-spin" /> Restarting. This page reloads when the new version is up.</p>
              )}
              {error && <p role="alert" className="text-destructive">{error}</p>}
            </div>
            <SheetFooter className="flex-row justify-end gap-2">
              <Button variant="outline" onClick={onClose} disabled={working}>Later</Button>
              <Button onClick={onRestart} disabled={working}>{busy === "restarting" ? "Restarting…" : "Restart now"}</Button>
            </SheetFooter>
          </>
        ) : phase === "uptodate" ? (
          <SheetHeader>
            <SheetTitle>{name} is up to date</SheetTitle>
            <SheetDescription>You have version {status.current}, the latest release.</SheetDescription>
          </SheetHeader>
        ) : (
          <>
            <SheetHeader>
              <SheetTitle>Update available: {latest}</SheetTitle>
              <SheetDescription>
                You have {status.current}. {status.skipped ? "You skipped this version earlier." : ""}
              </SheetDescription>
            </SheetHeader>
            <div className="grid gap-3 overflow-y-auto px-4 text-sm">
              <Suspense fallback={<p className="text-muted-foreground">Loading release notes…</p>}>
                <ReleaseNotes notes={status.notes} />
              </Suspense>
              {phase === "manual" && (
                <div className="grid gap-2 rounded-lg border bg-muted/40 p-3">
                  <p className="font-medium">{name} can't update itself here</p>
                  <p className="text-muted-foreground">{status.cannotInstallReason}</p>
                </div>
              )}
              {status.releaseUrl && (
                <a className="inline-flex items-center gap-1 underline underline-offset-4" href={status.releaseUrl} target="_blank" rel="noreferrer">
                  View this release on GitHub <ExternalLink className="size-3.5" />
                </a>
              )}
              {busy === "installing" && (
                <p className="flex items-center gap-2 text-muted-foreground"><Loader2 className="size-4 animate-spin" /> Downloading and verifying {latest}…</p>
              )}
              {error && <p role="alert" className="text-destructive">{error}</p>}
            </div>
            <SheetFooter className="flex-row flex-wrap justify-end gap-2">
              {!status.skipped && (
                <Button variant="ghost" onClick={() => onSkip(latest)} disabled={working}>Skip this version</Button>
              )}
              <Button variant="outline" onClick={onClose} disabled={working}>{status.skipped ? "Close" : "Remind me later"}</Button>
              {phase === "available" && (
                <Button onClick={onInstall} disabled={working}>
                  <ArrowUpCircle />
                  {busy === "installing" ? "Installing…" : `Update to ${latest}`}
                </Button>
              )}
            </SheetFooter>
          </>
        )}
      </SheetContent>
    </Sheet>
  )
}
