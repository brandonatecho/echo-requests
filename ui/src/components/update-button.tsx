import { ArrowUpCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { phaseOf, type UpdateStatus } from "@/lib/update"

/** The header button that keeps an update findable after the prompt was skipped or dismissed. */
export function UpdateButton({ status, onClick }: { status: UpdateStatus | null; onClick: () => void }) {
  const phase = phaseOf(status)
  if (phase !== "available" && phase !== "manual" && phase !== "installed") return null
  const installed = phase === "installed"
  const label = installed ? "Restart to finish updating" : `Update available: ${status?.latest}`
  return (
    <Tooltip>
      <TooltipTrigger render={<Button variant={status?.skipped && !installed ? "outline" : "default"} size="sm" onClick={onClick} />}>
        <ArrowUpCircle />
        <span className="hidden sm:inline">{installed ? "Restart to update" : "Update available"}</span>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}
