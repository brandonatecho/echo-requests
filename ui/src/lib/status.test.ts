import { describe, expect, it } from "vitest"
import { STATUSES, STATUS_HINT, STATUS_LABEL, statusClass, versionLabel } from "./status"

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
})
