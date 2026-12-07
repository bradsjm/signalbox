import { useInfiniteQuery } from "@tanstack/react-query";
import { Cpu, User } from "lucide-react";
import type { Ref } from "react";
import { type ActivityEvent, listActivity } from "@/api/gen/signalbox";
import { FeedTable } from "@/components/feed-table";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";

/** Props of `ActivityTable`. */
type ActivityTableProps = {
  /** Events to list, newest first. */
  rows: ActivityEvent[];
  /** IDs of the rows that show the new-row highlight. */
  freshIds?: ReadonlySet<string>;
  /** Receives the scroll region element of the table. */
  scrollerRef?: Ref<HTMLElement>;
  /** Called on every scroll with true when the table is at the top. */
  onScrollTop?: (atTop: boolean) => void;
};

/** Table of activity events: time, actor icon, type, and summary. */
export function ActivityTable({ rows, freshIds, scrollerRef, onScrollTop }: ActivityTableProps) {
  return (
    <FeedTable
      caption="Activity events"
      rows={rows}
      getId={(event) => event.id}
      freshIds={freshIds}
      scrollerRef={scrollerRef}
      onScrollTop={onScrollTop}
      empty="No events yet."
      columns={[
        {
          id: "time",
          header: "Time",
          cell: (event) => (
            <time dateTime={event.at} className="font-mono text-xs">
              {new Date(event.at).toLocaleString("en-GB")}
            </time>
          ),
        },
        {
          id: "actor",
          header: "Actor",
          cell: (event) => {
            /** Icon of the actor: a person for admin actions, a chip for the gateway. */
            const Icon = event.actor === "admin" ? User : Cpu;
            return (
              <span className="inline-flex items-center gap-1">
                <Icon className="size-4" aria-hidden="true" />
                <span className="sr-only">{event.actor}</span>
              </span>
            );
          },
        },
        {
          id: "type",
          header: "Type",
          cell: (event) => <span className="font-mono text-xs">{event.type}</span>,
        },
        {
          id: "summary",
          header: "Summary",
          className: "max-w-xl truncate",
          cell: (event) => event.summary,
        },
      ]}
    />
  );
}

/** Props of `SubjectActivity`. */
type SubjectActivityProps = {
  /** ID of the server or client whose events the list shows. */
  subjectId: string;
};

/** Activity tab body: the events of one subject, 50 at a time, with a Load more button. */
export function SubjectActivity({ subjectId }: SubjectActivityProps) {
  /** Pages of events; the key starts with `/activity`, so the live stream refreshes it. */
  const events = useInfiniteQuery({
    queryKey: ["/activity", "subject", subjectId],
    queryFn: ({ pageParam, signal }) =>
      listActivity({ subjectId, limit: 50, cursor: pageParam || undefined }, { signal }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  if (!events.data) {
    return events.isError ? <LoadError queries={[events]} /> : <Skeleton className="h-40" />;
  }
  return (
    <section className="grid gap-3" aria-labelledby="subject-activity-heading">
      <h2 id="subject-activity-heading" className="text-lg font-medium">
        Activity
      </h2>
      <ActivityTable rows={events.data.pages.flatMap((page) => page.items ?? [])} />
      {events.hasNextPage ? (
        <div>
          <Button
            variant="outline"
            disabled={events.isFetchingNextPage}
            onClick={() => void events.fetchNextPage()}
          >
            Load more
          </Button>
        </div>
      ) : null}
    </section>
  );
}
