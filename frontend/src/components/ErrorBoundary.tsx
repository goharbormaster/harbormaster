import { Component, type ErrorInfo, type ReactNode } from "react";
import { RefreshCw, RotateCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";

/** Fallback rendered when a subtree throws during render. */
function ErrorFallback({ error, onRetry }: { error: Error; onRetry: () => void }) {
  const { t } = useT();
  return (
    <div className="mx-auto flex min-h-[50vh] w-full max-w-xl flex-col items-center justify-center gap-3 p-6 text-center">
      <h1 className="text-lg font-semibold">{t("error.boundary.title")}</h1>
      <p className="text-sm break-words text-muted-foreground">{error.message || String(error)}</p>
      <div className="flex flex-wrap justify-center gap-2">
        <Button variant="outline" onClick={onRetry}><RefreshCw />
          {t("error.boundary.retry")}
        </Button>
        <Button onClick={() => window.location.reload()}><RotateCw />{t("error.boundary.reload")}</Button>
      </div>
    </div>
  );
}

/**
 * Catches render errors of a subtree so one broken view cannot blank the
 * whole app (the header and navigation stay usable). Remounts on the
 * caller's `key` - the view id - so navigating away resets the error.
 */
export class ErrorBoundary extends Component<{ children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("Unhandled UI error", error, info.componentStack);
  }

  render() {
    if (this.state.error) {
      return (
        <ErrorFallback error={this.state.error} onRetry={() => this.setState({ error: null })} />
      );
    }
    return this.props.children;
  }
}
