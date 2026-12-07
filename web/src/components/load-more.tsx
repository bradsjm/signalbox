import type { UseInfiniteQueryResult } from "@tanstack/react-query";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";

/** Props of `LoadMore`. */
type LoadMoreProps = {
  /** Infinite query whose next page the button loads. */
  query: Pick<
    UseInfiniteQueryResult,
    "hasNextPage" | "isFetchingNextPage" | "isFetchNextPageError" | "error" | "fetchNextPage"
  >;
};

/**
 * Load more button of a paged list. When the next page fails to load, it shows the error with a
 * Retry button that requests the same page again.
 */
export function LoadMore({ query }: LoadMoreProps) {
  if (!query.hasNextPage) {
    return null;
  }
  return (
    <div className="grid gap-2">
      {query.isFetchNextPageError ? (
        <LoadError
          queries={[
            {
              isError: true,
              error: query.error,
              isFetching: query.isFetchingNextPage,
              refetch: query.fetchNextPage,
            },
          ]}
        />
      ) : null}
      <div>
        <Button
          variant="outline"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          Load more
        </Button>
      </div>
    </div>
  );
}
