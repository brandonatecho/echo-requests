export type Status = "patched" | "available" | "under_review" | "restricted" | "missing" | "unknown"

/** Worst first: what needs attention leads. */
export const STATUSES: Status[] = ["missing", "restricted", "unknown", "under_review", "available", "patched"]

export const STATUS_LABEL: Record<Status, string> = {
  patched: "Has it, patched",
  available: "Has it",
  under_review: "Under review",
  restricted: "Blocked",
  missing: "Missing",
  unknown: "Could not check",
}

export const STATUS_HINT: Record<Status, string> = {
  patched: "Echo serves a patched build of this version.",
  available: "Echo serves this version.",
  under_review: "In Echo's vetting window. Most reviews complete within 48 hours; it can't be installed until then.",
  restricted: "Echo blocks this version (flagged malicious). Pick another version; Echo does not offer a way around it.",
  missing: "Echo doesn't have it. It can be requested.",
  unknown: "The lookup failed, so it isn't known whether Echo has it. It is never requested.",
}

export const statusClass: Record<Status, string> = {
  patched: "bg-emerald-600 text-white",
  available: "bg-emerald-600 text-white",
  under_review: "bg-sky-500 text-white",
  restricted: "bg-red-600 text-white",
  missing: "bg-amber-400 text-black",
  unknown: "bg-muted text-foreground",
}

/** "react 19.3.1 (latest)" style label for the version that was checked. */
export function versionLabel(e: { checked?: string; versionFrom?: string }): string {
  if (!e.checked) return "—"
  return e.versionFrom === "latest" ? `${e.checked} (latest)` : e.checked
}
