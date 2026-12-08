import { useCallback, useEffect, useRef, useState } from "react"

/** What the program reports about updates (GET /api/update). */
export interface UpdateStatus {
  current: string
  disabled: boolean
  disabledReason?: string
  checking: boolean
  checkedAt?: string
  error?: string
  latest?: string
  available: boolean
  skipped: boolean
  /** Show the startup prompt: a newer release exists, it wasn't skipped, and it isn't installed yet. */
  prompt: boolean
  notes?: string
  releaseUrl?: string
  publishedAt?: string
  canInstall: boolean
  cannotInstallReason?: string
  /** The version that was installed and is waiting for a restart. */
  installed?: string
}

export type Phase = "off" | "uptodate" | "available" | "manual" | "installed"

/** Which screen the update sheet should show. */
export function phaseOf(s: UpdateStatus | null): Phase {
  if (!s || s.disabled) return "off"
  if (s.installed) return "installed"
  if (!s.available) return "uptodate"
  return s.canInstall ? "available" : "manual"
}

/** Open the prompt on page load? Not for a version the user already put off in this tab. */
export function shouldPrompt(s: UpdateStatus | null, dismissed: string | null): boolean {
  return !!s && s.prompt && !!s.latest && s.latest !== dismissed
}

/** GitHub release notes start with a "## [v0.2.0] - date" heading the sheet already shows. */
export function releaseNotesBody(notes: string | undefined): string {
  return (notes ?? "").replace(/^\s*##\s*\[[^\]]*\][^\n]*\n+/, "").trim()
}

const DISMISSED = "update-dismissed"
export const dismissedVersion = () => {
  try {
    return sessionStorage.getItem(DISMISSED)
  } catch {
    return null
  }
}
export const dismissVersion = (v: string) => {
  try {
    sessionStorage.setItem(DISMISSED, v)
  } catch {
    /* private mode: it just prompts again on reload */
  }
}

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const r = await fetch(path, init)
  let body: unknown = null
  try {
    body = await r.json()
  } catch {
    /* not JSON */
  }
  if (!r.ok) throw new Error((body as { error?: string } | null)?.error ?? `HTTP ${r.status}`)
  return body as T
}

const get = (refresh: boolean) => call<UpdateStatus>(`/api/update${refresh ? "?refresh=1" : ""}`, {})
const post = <T,>(path: string, body?: unknown) =>
  call<T>(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) })

export type Busy = "checking" | "installing" | "restarting" | null

/** The update state and what can be done with it. Never throws: a failure is in `error`. */
export function useUpdate() {
  const [status, setStatus] = useState<UpdateStatus | null>(null)
  const [busy, setBusy] = useState<Busy>(null)
  const [error, setError] = useState("")
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // the startup check runs in the background; the server waits a few seconds for it before answering
  useEffect(() => {
    get(false).then((s) => alive.current && setStatus(s), () => {})
  }, [])

  const run = useCallback(async <T,>(kind: Busy, f: () => Promise<T>): Promise<T | undefined> => {
    setBusy(kind)
    setError("")
    try {
      return await f()
    } catch (e) {
      if (alive.current) setError(e instanceof Error ? e.message : String(e))
    } finally {
      if (alive.current) setBusy((b) => (b === kind ? null : b))
    }
  }, [])

  /** Ask GitHub now. Resolves to the new status. */
  const check = useCallback(
    () => run("checking", async () => {
      const s = await get(true)
      if (alive.current) setStatus(s)
      return s
    }),
    [run],
  )

  const skip = useCallback(
    (version: string) => run(null, async () => {
      await post("/api/update/skip", { version })
      const s = await get(false)
      if (alive.current) setStatus(s)
    }),
    [run],
  )

  const install = useCallback(
    () => run("installing", async () => {
      const r = await post<{ version: string }>("/api/update/install")
      const s = await get(false)
      if (alive.current) setStatus(s)
      return r
    }),
    [run],
  )

  /** Restart into the installed version, then reload the page when the new version answers. */
  const restart = useCallback(
    () => run("restarting", async () => {
      await post("/api/update/restart")
      const want = status?.installed
      for (let i = 0; i < 90; i++) {
        await new Promise((r) => setTimeout(r, 1000))
        try {
          const s = await get(false)
          if (!want || s.current === want) {
            window.location.reload()
            return
          }
        } catch {
          /* still restarting */
        }
      }
      throw new Error("The program did not come back. Start it again by hand; the update is installed.")
    }),
    [run, status?.installed],
  )

  return { status, busy, error, check, skip, install, restart }
}
