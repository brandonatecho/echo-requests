import { describe, expect, it } from "vitest"
import { STATUSES, STATUS_HINT, STATUS_LABEL, requestStateLabel, statusClass, versionLabel } from "./status"

describe("status", () => {
  it("has a label, hint and colour for every status, missing first", () => {
    expect(STATUSES[0]).toBe("missing")
    for (const s of STATUSES) {
      expect(STATUS_LABEL[s]).toBeTruthy()
      expect(STATUS_HINT[s]).toBeTruthy()
      expect(statusClass[s]).toBeTruthy()
    }
  })
  it("marks versions that were resolved to the latest", () => {
    expect(versionLabel({ checked: "1.2.3", versionFrom: "pinned" })).toBe("1.2.3")
    expect(versionLabel({ checked: "9.9.9", versionFrom: "latest" })).toBe("9.9.9 (latest)")
    expect(versionLabel({})).toBe("—")
  })
  it("words the state of an already-requested value, with Echo's reason when it was refused", () => {
    expect(requestStateLabel({ status: "pending" })).toBe("received, waiting for Echo's review")
    expect(requestStateLabel({ status: "completed" })).toBe("in the Echo Store")
    expect(requestStateLabel({ status: "failed", failureReason: "not in the public registry" })).toBe("Echo is not adding it: not in the public registry")
    expect(requestStateLabel({})).toBe("")
  })
  it("never requests what is not on a public registry, and says why", () => {
    expect(STATUSES).toContain("not_public")
    expect(STATUS_HINT.not_public).toMatch(/not requested/)
  })
})
