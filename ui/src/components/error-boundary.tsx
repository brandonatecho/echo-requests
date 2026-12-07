import { Component, type ErrorInfo, type ReactNode } from "react"
import { Button } from "@/components/ui/button"

/** Shows what went wrong instead of a blank page if rendering ever throws. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null }

  static getDerivedStateFromError(error: Error) {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Echo Requests UI error:", error, info.componentStack)
  }

  render() {
    if (!this.state.error) return this.props.children
    return (
      <div className="mx-auto grid max-w-xl gap-4 p-10">
        <h1 className="text-xl font-extrabold tracking-tight">Something went wrong</h1>
        <p className="text-sm text-muted-foreground">
          The page hit an error while drawing itself. Reloading usually fixes it; if it
          happens again, please report it with the message below.
        </p>
        <pre className="overflow-x-auto rounded-lg bg-muted p-3 text-xs">{this.state.error.message}</pre>
        <div>
          <Button onClick={() => window.location.reload()}>Reload the page</Button>
        </div>
      </div>
    )
  }
}
