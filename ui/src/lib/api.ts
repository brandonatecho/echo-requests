import type { Status } from "./status"

export interface Entry {
  source: string
  name: string
  version?: string
  spec?: string
  file: string
  checked?: string
  versionFrom?: "pinned" | "latest"
  status: Status
  echoVersion?: string
  detail?: string
  request?: string
}

export interface RequestedState {
  value: string
  requestId: number
  status?: string
  failureReason?: string
}

export interface Filing {
  submitted: boolean
  toFile: string[]
  alreadyRequested: string[]
  alreadyDetail: RequestedState[]
  filed: string[]
  requestIds: number[]
  refused: { value: string; reason: string }[]
}

export interface CheckResponse {
  entries: Entry[]
  counts: Partial<Record<Status, number>>
  warnings?: string[]
  files: { file: string; format: string; deps: number }[]
  filing: Filing
  /** Who a request would be filed for; only present when there is something to file. */
  filingAs?: string
}

export async function call<T>(path: string, init: RequestInit): Promise<T> {
  const r = await fetch(path, init)
  let body: unknown = null
  try {
    body = await r.json()
  } catch {
    /* not JSON */
  }
  if (!r.ok) {
    const msg = (body as { error?: string } | null)?.error ?? `HTTP ${r.status}`
    throw new Error(msg)
  }
  return body as T
}

/** Check uploaded files and/or a pasted list. Files nothing. */
export function checkDependencies(files: File[], list: string): Promise<CheckResponse> {
  const fd = new FormData()
  for (const f of files) fd.append("files", f, f.name)
  if (list.trim()) fd.append("list", list)
  return call("/api/check", { method: "POST", body: fd })
}

/** File requests with Echo for the given source/name=version values. */
export function requestPackages(values: string[]): Promise<{ filing: Filing }> {
  return call("/api/request", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ values }),
  })
}

export interface Guide {
  slug: string
  title: string
  file: string
}

/** The built-in guides: the Markdown embedded in the program. */
export const guides = (): Promise<Guide[]> => call("/api/docs", {})

export async function guide(slug: string): Promise<string> {
  const r = await fetch(`/api/docs/${encodeURIComponent(slug)}`)
  if (!r.ok) throw new Error(r.status === 404 ? "That guide was not found." : `HTTP ${r.status}`)
  return r.text()
}
