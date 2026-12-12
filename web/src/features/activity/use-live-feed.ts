import {
  type UseInfiniteQueryResult,
  useInfiniteQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { type RefObject, useEffect, useMemo, useRef, useState } from "react";
import { type FeedKey, useFeedRefresh } from "@/live/live-store";

/** One page of stored calls or events. */
type FeedPage<T> = {
  /** Items in descending time order. */
  items: T[] | null;
  /** Cursor for older items, absent at the end. */
  nextCursor?: string;
};

/** Options of `useLiveFeed`. */
type LiveFeedOptions<T> = {
  /** Key of the REST feed, including its filters. */
  queryKey: [FeedKey, unknown];
  /** Loads the first page or the page following a cursor. */
  fetchPage: (cursor: string | undefined, signal: AbortSignal) => Promise<FeedPage<T>>;
  /** Items from the live stream, newest first; they may include items that `matches` rejects. */
  live: T[];
  /** True for a live item that belongs in the feed (filters and time range). */
  matches: (item: T) => boolean;
  /** Returns the unique ID of an item. */
  getId: (item: T) => string;
  /** Returns the start time of an item as RFC 3339 text, to order the merged list. */
  getTime: (item: T) => string;
};

/** Result of `useLiveFeed`. */
type LiveFeed<T> = {
  /** Page status and controls for retry and Load more. */
  query: UseInfiniteQueryResult;
  /** Items to show, newest first, without repeated IDs. */
  rows: T[];
  /** IDs of the shown items that arrived live after the feed mounted; they get the highlight. */
  freshIds: ReadonlySet<string>;
  /** Number of matching live items that wait because the feed is frozen. */
  pending: number;
  /** True while new live items join the feed. */
  stream: boolean;
  /** Turns the stream on or off. */
  setStream: (on: boolean) => void;
  /** Reports the scroll position; leaving the top freezes the feed and returning unfreezes it. */
  onScrollTop: (atTop: boolean) => void;
  /** Scroll region element of the table, to scroll to the top on `flush`. */
  scroller: RefObject<HTMLElement | null>;
  /** Shows the waiting items and scrolls to the top. */
  flush: () => void;
};

/**
 * Maximum number of live items that a feed keeps in `joined` and in `waiting`. The oldest items
 * fall off, so a page that stays open does not grow without limit.
 */
const MAX_FEED_ROWS = 500;

/** Live items that joined the feed or wait for it, and the point of the live list that the feed has handled. */
export type FeedState<T> = {
  /** Matching live items that joined the feed, newest first, without repeated IDs. */
  joined: T[];
  /** Matching live items that arrived while the feed was frozen, newest first; they join on the next unfrozen render. */
  waiting: T[];
  /** ID of the newest live item that the feed has handled, or undefined when there was none. */
  cursor: string | undefined;
};

/** Returns the live items that are newer than the cursor; all of them when the cursor is unknown or dropped by the cap. */
function newerThan<T>(live: T[], cursor: string | undefined, getId: (item: T) => string): T[] {
  /** Position of the cursor item in the live list. */
  const at = cursor === undefined ? -1 : live.findIndex((item) => getId(item) === cursor);
  return at === -1 ? live : live.slice(0, at);
}

/** Returns the first state of a feed: the matching live items that exist at the mount. */
export function initialFeed<T>(
  live: T[],
  matches: (item: T) => boolean,
  getId: (item: T) => string,
): FeedState<T> {
  return {
    joined: live.filter(matches),
    waiting: [],
    cursor: live[0] ? getId(live[0]) : undefined,
  };
}

/**
 * Takes the live items that arrived after the cursor into the state, so the cap of the live list
 * cannot remove them later. Frozen, the matching ones go to `waiting`, and the result counts the
 * waiting items that the loaded list does not hold. Unfrozen, the waiting and the new matching
 * items join `joined`. Each list keeps its `MAX_FEED_ROWS` newest items. The cursor moves to the
 * newest live item. The same state object comes back when nothing changes.
 */
export function absorb<T>(
  state: FeedState<T>,
  live: T[],
  frozen: boolean,
  loaded: T[],
  matches: (item: T) => boolean,
  getId: (item: T) => string,
): { state: FeedState<T>; pending: number } {
  /** Live items that the feed has not handled yet. */
  const newer = newerThan(live, state.cursor, getId);
  /** IDs that the feed holds already. */
  const known = new Set([...state.joined, ...state.waiting].map(getId));
  /** New matching items without repeated IDs. */
  const added = newer.filter((item) => matches(item) && !known.has(getId(item)));
  /** Cursor after this step. */
  const cursor = newer[0] ? getId(newer[0]) : state.cursor;
  if (frozen) {
    /** State with the new items in `waiting`; the old state when nothing changed. */
    const next =
      newer.length === 0
        ? state
        : { ...state, waiting: [...added, ...state.waiting].slice(0, MAX_FEED_ROWS), cursor };
    /** IDs of the loaded items, which show the waiting items already. */
    const loadedIds = new Set(loaded.map(getId));
    return {
      state: next,
      pending: next.waiting.filter((item) => !loadedIds.has(getId(item))).length,
    };
  }
  if (newer.length === 0 && state.waiting.length === 0) {
    return { state, pending: 0 };
  }
  return {
    state: {
      joined: [...added, ...state.waiting, ...state.joined].slice(0, MAX_FEED_ROWS),
      waiting: [],
      cursor,
    },
    pending: 0,
  };
}

/**
 * Merges a REST list with live items. While the stream is on and the table is at the top, each
 * matching live item joins the list at once and stays in it. Otherwise the list is frozen: items
 * that arrive later are only counted, so the rows under the pointer do not move. `flush`
 * releases them. Mount the feed with a `key` of its filters, so a filter change starts a new feed.
 */
export function useLiveFeed<T>({
  queryKey,
  fetchPage,
  live,
  matches,
  getId,
  getTime,
}: LiveFeedOptions<T>): LiveFeed<T> {
  /** True while the stream is on. */
  const [stream, setStream] = useState(true);
  /** True while the table is scrolled to the top. */
  const [atTop, setAtTop] = useState(true);
  /** Pausing must also defer REST recovery after a reconnect or a full live buffer. */
  const frozen = !stream || !atTop;
  /** Query client for cancelling a background refresh that started before the pause. */
  const client = useQueryClient();
  /** A page request cannot satisfy a refresh that arrived after it started. */
  const requested = useFeedRefresh(queryKey[0]);
  /** The initial request covers signals that preceded this mount. */
  const handled = useRef<number | undefined>(requested);
  /** Disabled queries still allow explicit Load more. */
  const query = useInfiniteQuery({
    queryKey,
    queryFn: ({ pageParam, signal }) => fetchPage(pageParam || undefined, signal),
    initialPageParam: "",
    getNextPageParam: (last) => last.nextCursor || undefined,
    enabled: !frozen,
    // Only a recovery signal should reread pages on resume. A new mount missed earlier signals.
    staleTime: Infinity,
    refetchOnMount: "always",
  });
  /** Pagination and refreshes share a single request slot. */
  const { fetchStatus, isRefetching, refetch } = query;
  useEffect(() => {
    if (frozen && isRefetching) {
      handled.current = undefined;
      void client.cancelQueries({ queryKey, exact: true });
    } else if (!frozen && fetchStatus === "idle" && handled.current !== requested) {
      // A newer signal during this read schedules one more pass, even after a failed read.
      handled.current = requested;
      void refetch();
    }
  }, [client, fetchStatus, frozen, isRefetching, queryKey, refetch, requested]);
  /** Items of all loaded pages. */
  const loaded = useMemo(
    () => query.data?.pages.flatMap((page) => page.items ?? []) ?? [],
    [query.data],
  );
  /** Scroll region of the table. */
  const scroller = useRef<HTMLElement | null>(null);
  /** IDs of the live items that existed when the feed mounted. */
  const [mountIds] = useState(() => new Set(live.map(getId)));
  /** Joined live items and the cursor. */
  const [state, setState] = useState(() => initialFeed(live, matches, getId));

  /** The state after the newest live items, and the count of those that wait. */
  const next = absorb(state, live, frozen, loaded, matches, getId);
  if (next.state !== state) {
    // Derived state: React renders again at once with the new state, before it paints.
    setState(next.state);
  }

  /** Merged list without repeated IDs, newest start time first. */
  const rows = useMemo(() => {
    /** IDs that the list already holds. */
    const seen = new Set<string>();
    return [...next.state.joined, ...loaded]
      .filter((item) => !seen.has(getId(item)) && seen.add(getId(item)))
      .sort((a, b) => Date.parse(getTime(b)) - Date.parse(getTime(a)));
  }, [next.state.joined, loaded, getId, getTime]);

  /** IDs of the joined live items that are new since the mount. */
  const freshIds = useMemo(
    () => new Set(next.state.joined.map(getId).filter((id) => !mountIds.has(id))),
    [next.state.joined, getId, mountIds],
  );

  return {
    query,
    rows,
    freshIds,
    pending: next.pending,
    stream,
    scroller,
    setStream,
    onScrollTop: setAtTop,
    flush: () => {
      scroller.current?.scrollTo({ top: 0 });
      setState(absorb(state, live, false, loaded, matches, getId).state);
    },
  };
}
