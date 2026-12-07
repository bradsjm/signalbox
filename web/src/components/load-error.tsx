import { CircleX, RotateCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

/** Fields of a TanStack Query result that `LoadError` reads; every query result has them. */
export type LoadErrorQuery = {
  /** True when the last fetch of the query failed. */
  isError: boolean;
  /** Error of the failed fetch; an `ApiError` carries the problem detail in its message. */
  error: unknown;
  /** True while a fetch of the query runs. */
  isFetching: boolean;
  /** Starts a new fetch of the query. */
  refetch: () => unknown;
};

/** Props of `LoadError`. */
type LoadErrorProps = {
  /** Queries whose data the view needs; only the failed ones set the message and refetch. */
  queries: readonly LoadErrorQuery[];
  /** Extra classes of the alert box, for example the width of the skeleton that it replaces. */
  className?: string;
};

/**
 * Alert that replaces the loading skeleton of a view when its data failed to load: it shows the
 * reason of the first failed query and a Retry button that refetches every failed query.
 */
export function LoadError({ queries, className }: LoadErrorProps) {
  /** Queries whose last fetch failed. */
  const failed = queries.filter((query) => query.isError);
  /** Error of the first failed query. */
  const error = failed[0]?.error;
  /** Reason text: the error message, which for an `ApiError` is the problem detail or title. */
  const reason = error instanceof Error ? error.message : String(error ?? "");
  /** True while a refetch of a failed query runs. */
  const retrying = failed.some((query) => query.isFetching);
  return (
    <div
      data-testid="load-error"
      role="alert"
      className={cn(
        "flex flex-wrap items-center gap-3 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2",
        className,
      )}
    >
      <CircleX className="size-4 shrink-0 text-destructive" aria-hidden="true" />
      <span className="min-w-0 flex-1 break-words">Loading failed. {reason}</span>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={retrying}
        onClick={() => {
          for (const query of failed) {
            void query.refetch();
          }
        }}
      >
        <RotateCw className={cn(retrying && "motion-safe:animate-spin")} aria-hidden="true" />
        Retry
      </Button>
    </div>
  );
}
