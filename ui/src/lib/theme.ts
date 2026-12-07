import { useSyncExternalStore } from "react"

export type Theme = "light" | "dark" | "system"

const KEY = "echorequests-theme"
// Page background colors (match --background in index.css); used for the browser UI color.
const CHROME = { light: "#EFEFF1", dark: "#0E0E10" }

const listeners = new Set<() => void>()
const emit = () => listeners.forEach((l) => l())
const prefersDark = () => window.matchMedia("(prefers-color-scheme: dark)")

export function getTheme(): Theme {
  try {
    const v = localStorage.getItem(KEY)
    return v === "light" || v === "dark" || v === "system" ? v : "system"
  } catch {
    return "system"
  }
}

/** The theme actually shown: "system" resolves to the OS preference. */
export const resolveTheme = (t: Theme): "light" | "dark" => (t === "system" ? (prefersDark().matches ? "dark" : "light") : t)

export function applyTheme(t: Theme) {
  const r = resolveTheme(t)
  const root = document.documentElement
  root.classList.toggle("dark", r === "dark")
  root.style.colorScheme = r // native controls and scrollbars follow
  // An explicit choice overrides the media-specific defaults in index.html.
  document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((m) => {
    m.removeAttribute("media")
    m.content = CHROME[r]
  })
}

export function setTheme(t: Theme) {
  try {
    localStorage.setItem(KEY, t)
  } catch {
    /* private mode: the choice just will not persist */
  }
  applyTheme(t)
  emit()
}

/** Call once at startup. Applies the saved theme and keeps "system" in step with the OS. */
export function initTheme() {
  applyTheme(getTheme())
  prefersDark().addEventListener("change", () => {
    if (getTheme() === "system") applyTheme("system")
    emit()
  })
  window.addEventListener("storage", (e) => {
    if (e.key === KEY) {
      applyTheme(getTheme())
      emit()
    }
  })
}

const subscribe = (cb: () => void) => {
  listeners.add(cb)
  return () => listeners.delete(cb)
}

export function useTheme() {
  const theme = useSyncExternalStore(subscribe, getTheme, () => "system" as Theme)
  const resolved = useSyncExternalStore(subscribe, () => resolveTheme(getTheme()), () => "light" as const)
  return { theme, resolved, setTheme }
}
