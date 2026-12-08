import { describe, expect, it } from "vitest"
import { phaseOf, releaseNotesBody, shouldPrompt, type UpdateStatus } from "./update"

const base: UpdateStatus = { current: "0.1.0", disabled: false, checking: false, available: false, skipped: false, prompt: false, canInstall: false }

describe("update phases", () => {
  it("shows nothing for a development build or when checks are off", () => {
    expect(phaseOf(null)).toBe("off")
    expect(phaseOf({ ...base, disabled: true })).toBe("off")
  })
  it("tells apart up to date, installable, manual and installed", () => {
    expect(phaseOf(base)).toBe("uptodate")
    expect(phaseOf({ ...base, available: true, latest: "0.2.0", canInstall: true })).toBe("available")
    expect(phaseOf({ ...base, available: true, latest: "0.2.0", canInstall: false, cannotInstallReason: "container" })).toBe("manual")
    expect(phaseOf({ ...base, available: true, latest: "0.2.0", installed: "0.2.0" })).toBe("installed")
  })
})

describe("startup prompt", () => {
  const s: UpdateStatus = { ...base, available: true, latest: "0.2.0", prompt: true, canInstall: true }
  it("prompts for a new, unskipped release", () => {
    expect(shouldPrompt(s, null)).toBe(true)
  })
  it("does not prompt for a skipped release, but it stays available", () => {
    const skipped = { ...s, skipped: true, prompt: false }
    expect(shouldPrompt(skipped, null)).toBe(false)
    expect(phaseOf(skipped)).toBe("available")
  })
  it("does not prompt again in this tab after 'remind me later', but does for a newer release", () => {
    expect(shouldPrompt(s, "0.2.0")).toBe(false)
    expect(shouldPrompt({ ...s, latest: "0.3.0" }, "0.2.0")).toBe(true)
    expect(shouldPrompt(null, null)).toBe(false)
  })
})

describe("release notes", () => {
  it("drops the version heading the sheet already shows", () => {
    expect(releaseNotesBody("## [v0.2.0] - 2026-12-07\n### Added\n- a thing\n")).toBe("### Added\n- a thing")
    expect(releaseNotesBody("No heading here")).toBe("No heading here")
    expect(releaseNotesBody(undefined)).toBe("")
  })
})
