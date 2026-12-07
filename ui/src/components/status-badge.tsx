import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { STATUS_HINT, STATUS_LABEL, statusClass, type Status } from "@/lib/status"

export function StatusPill({ status, count }: { status: Status; count?: number }) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span className={`inline-block cursor-default rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap ${statusClass[status]}`} />
        }
      >
        {count !== undefined ? `${count} ` : ""}
        {STATUS_LABEL[status]}
      </TooltipTrigger>
      <TooltipContent>{STATUS_HINT[status]}</TooltipContent>
    </Tooltip>
  )
}
