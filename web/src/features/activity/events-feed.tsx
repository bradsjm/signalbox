import { useInfiniteQuery } from "@tanstack/react-query";
import { useCallback, useMemo } from "react";
import { type ActivityEvent, type ActivityItem, listActivity } from "@/api/gen/signalbox";
import { ActivityTable } from "@/components/activity-list";
import { LoadError } from "@/components/load-error";
import { LoadMore } from "@/components/load-more";
import { Skeleton } from "@/components/ui/skeleton";
import { useLive } from "@/live/live-store";
import { FeedBar } from "./feed-bar";
import { type ActivityRange, useRangeStart } from "./range";
import { useLiveFeed } from "./use-live-feed";

/** Event types of the type filter. */
export type EventType = "all" | "configuration" | "lifecycle";

/**
 * Actors that each type filter keeps, as the comma-separated `actor` query: changes by the admin
 * and by clients through the Signalbox tools are configuration, gateway events are lifecycle.
 */
const ACTOR_OF_TYPE = {
  all: undefined,
  configuration: "admin,client",
  lifecycle: "system",
} as const;

/** Props of `EventsFeed`. */
type EventsFeedProps = {
  /** Type filter. */
  type: EventType;
  /** Time range of the feed. */
  range: ActivityRange;
};

/** Returns the ID of an event. */
const eventId = (event: ActivityEvent): string => event.id;

/** Returns the time of an event. */
const eventTime = (event: ActivityEvent): string => event.at;

/**
 * System events tab: the activity log with a type filter, 50 events per page, and live events on
 * top, under the same rules as the call feed.
 */
export function EventsFeed({ type, range }: EventsFeedProps) {
  /** Actors to keep as a comma-separated list, or undefined for all actors. */
  const actor = ACTOR_OF_TYPE[type];
  /** Start of the time range; it changes only when the range changes. */
  const from = useRangeStart(range);
  /** Query parameters without the cursor. */
  const params = useMemo(() => ({ actor, from, limit: 50 }), [actor, from]);
  /** Pages of events from the API; the key does not start with `/activity`, so a stream refresh does not move the rows. */
  const query = useInfiniteQuery({
    queryKey: ["feed-events", params],
    queryFn: ({ pageParam, signal }) =>
      listActivity({ ...params, cursor: pageParam || undefined }, { signal }),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor || undefined,
  });
  /** Events that the stream delivered, newest first. */
  const liveEvents = useLive((state) => state.activity);
  /** Events of all loaded pages. */
  const loaded = useMemo(
    () => query.data?.pages.flatMap((page) => page.items ?? []) ?? [],
    [query.data],
  );
  /** True for a live event that passes the type filter and the time range. */
  const matches = useCallback(
    (event: ActivityItem) =>
      (actor === undefined || actor.split(",").includes(event.actor)) &&
      Date.parse(event.at) >= Date.parse(from),
    [actor, from],
  );
  /** Merged list and the stream state. */
  const feed = useLiveFeed({
    loaded,
    live: liveEvents,
    matches,
    getId: eventId,
    getTime: eventTime,
  });
  if (!query.data) {
    return query.isError ? <LoadError queries={[query]} /> : <Skeleton className="h-64" />;
  }
  return (
    <div className="grid grid-cols-1 gap-3">
      <FeedBar
        id="events-stream"
        stream={feed.stream}
        onStream={feed.setStream}
        pending={feed.pending}
        noun="events"
        onFlush={feed.flush}
      />
      <ActivityTable
        rows={feed.rows}
        freshIds={feed.freshIds}
        scrollerRef={feed.scroller}
        onScrollTop={feed.onScrollTop}
        timeFormat={range === "1h" || range === "24h" ? "clock" : "dateTime"}
      />
      <LoadMore query={query} />
    </div>
  );
}
