import { useInfiniteQuery } from "@tanstack/react-query";
import { Bot, Cpu, User } from "lucide-react";
import type { Ref } from "react";
import { type ActivityEvent, listActivity } from "@/api/gen/signalbox";
import { FeedTable } from "@/components/feed-table";
import { LoadError } from "@/components/load-error";
import { LoadMore } from "@/components/load-more";
import { Skeleton } from "@/components/ui/skeleton";
import { formatClock, formatDateTime } from "@/lib/format";

/**
 * Visible label and icon of each event actor; any other actor shows its raw value with the gateway
 * icon. Actor `client` is a client that used the Signalbox tools; the summary names the client.
 */
const ACTORS: Record<string, { label: string; icon: typeof User }> = {
  admin: { label: "Admin", icon: User },
  system: { label: "Gateway", icon: Cpu },
  client: { label: "Client", icon: Bot },
};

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
  /** `clock` shows only the time of day, for a feed of the last day or less; the default shows the date too. */
  timeFormat?: "clock" | "dateTime";
};

/** Table of activity events: time, actor, type, and summary. */
export function ActivityTable({
  rows,
  freshIds,
  scrollerRef,
  onScrollTop,
  timeFormat = "dateTime",
}: ActivityTableProps) {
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
            <time dateTime={event.at} className="whitespace-nowrap text-ink-2 tabular-nums">
              {timeFormat === "clock" ? formatClock(event.at) : formatDateTime(event.at)}
            </time>
          ),
        },
        {
          id: "actor",
          header: "Actor",
          cell: (event) => {
            /** Label and icon of the actor: a person for admin actions, a chip for the gateway. */
            const actor = ACTORS[event.actor] ?? { label: event.actor, icon: Cpu };
            return (
              <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
                <actor.icon className="size-3.5 text-muted-foreground" aria-hidden="true" />
                {actor.label}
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
    <section className="grid grid-cols-1 gap-3" aria-labelledby="subject-activity-heading">
      <h2 id="subject-activity-heading" className="sr-only">
        Activity
      </h2>
      <ActivityTable rows={events.data.pages.flatMap((page) => page.items ?? [])} />
      <LoadMore query={events} />
    </section>
  );
}
