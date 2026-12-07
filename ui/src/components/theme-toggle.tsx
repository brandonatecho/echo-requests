import { Monitor, Moon, Sun } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useTheme, type Theme } from "@/lib/theme"

const OPTIONS: { value: Theme; label: string; hint: string; Icon: typeof Sun }[] = [
  { value: "light", label: "Light", hint: "Always use the light theme", Icon: Sun },
  { value: "system", label: "System", hint: "Match your operating system's light or dark setting", Icon: Monitor },
  { value: "dark", label: "Dark", hint: "Always use the dark theme", Icon: Moon },
]

/** Light / system / dark switch. The choice is remembered in this browser. */
export function ThemeToggle() {
  const { theme, setTheme } = useTheme()
  return (
    <div role="radiogroup" aria-label="Color theme" className="inline-flex items-center gap-0.5 rounded-lg border bg-card p-0.5">
      {OPTIONS.map(({ value, label, hint, Icon }) => (
        <Tooltip key={value}>
          <TooltipTrigger
            render={
              <Button
                role="radio"
                aria-checked={theme === value}
                aria-label={label}
                size="icon-sm"
                variant={theme === value ? "secondary" : "ghost"}
                onClick={() => setTheme(value)}
              />
            }
          >
            <Icon />
          </TooltipTrigger>
          <TooltipContent>{hint}</TooltipContent>
        </Tooltip>
      ))}
    </div>
  )
}
