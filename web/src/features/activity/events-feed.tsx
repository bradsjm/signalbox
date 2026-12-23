import { useCallback, useMemo } from "react";
import { createPortal } from "react-dom";
import {
  type ActivityEvent,
  type ActivityItem,
  listActivity,
  type Server,
} from "@/api/gen/signalbox";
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
  /** All servers, for the links of the server events. */
  servers: Server[];
  /** Toolbar element that takes the feed controls, as in `CallsFeed`. */
  controls: HTMLElement | null;
};

/** Returns the ID of an event. */
const eventId = (event: ActivityEvent): string => event.id;

/** Returns the time of an event. */
const eventTime = (event: ActivityEvent): string => event.at;

/**
 * System events tab: the activity log with a type filter, 50 events per page, and live events on
 * top, under the same rules as the call feed.
 */
export function EventsFeed({ type, range, servers, controls }: EventsFeedProps) {
  /** Actors to keep as a comma-separated list, or undefined for all actors. */
  const actor = ACTOR_OF_TYPE[type];
  /** Start of the time range; it changes only when the range changes. */
  const from = useRangeStart(range);
  /** Query parameters without the cursor. */
  const params = useMemo(() => ({ actor, from, limit: 50 }), [actor, from]);
  /** Events that the stream delivered, newest first. */
  const liveEvents = useLive((state) => state.activity);
  /** True for a live event that passes the type filter and the time range. */
  const matches = useCallback(
    (event: ActivityItem) =>
      (actor === undefined || actor.split(",").includes(event.actor)) &&
      Date.parse(event.at) >= Date.parse(from),
    [actor, from],
  );
  /** Merged list and the stream state. */
  const feed = useLiveFeed({
    queryKey: ["feed-events", params],
    fetchPage: (cursor, signal) => listActivity({ ...params, cursor }, { signal }),
    live: liveEvents,
    matches,
    getId: eventId,
    getTime: eventTime,
  });
  /** REST status and controls shared by the feed and Load more. */
  const { query } = feed;
  if (!query.data) {
    return query.isError ? <LoadError queries={[query]} /> : <Skeleton className="h-64" />;
  }
  return (
    <div className="grid grid-cols-1 gap-3">
      {controls
        ? createPortal(
            <FeedBar
              stream={feed.stream}
              onStream={feed.setStream}
              pending={feed.pending}
              noun="events"
              onFlush={feed.flush}
            />,
            controls,
          )
        : null}
      <ActivityTable
        rows={feed.rows}
        servers={servers}
        freshIds={feed.freshIds}
        scrollerRef={feed.scroller}
        onScrollTop={feed.onScrollTop}
      />
      <LoadMore query={query} />
    </div>
  );
}
