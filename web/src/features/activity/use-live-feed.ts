import { type RefObject, useMemo, useRef, useState } from "react";

/** Options of `useLiveFeed`. */
type LiveFeedOptions<T> = {
  /** Items from the REST API, newest first. */
  loaded: T[];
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
 * Splits the live items of a feed into those that join the list and the count of those that wait.
 * Unfrozen, every matching item joins. Frozen, the items up to the anchor (the newest item that
 * was accepted when the freeze began) join, and the newer matching items wait, except those that
 * the loaded list holds already. A frozen feed without an anchor, or with an anchor that the cap
 * dropped, holds every live item.
 */
export function splitLive<T>(
  live: T[],
  anchor: string | undefined,
  frozen: boolean,
  loaded: T[],
  matches: (item: T) => boolean,
  getId: (item: T) => string,
): { accepted: T[]; pending: number } {
  if (!frozen) {
    return { accepted: live.filter(matches), pending: 0 };
  }
  /** Position of the anchor, or -1 when there is none or the cap dropped it. */
  const at = anchor === undefined ? -1 : live.findIndex((item) => getId(item) === anchor);
  /** IDs of the loaded items, which show whatever the freeze holds. */
  const loadedIds = new Set(loaded.map(getId));
  return {
    accepted: (at === -1 ? [] : live.slice(at)).filter(matches),
    pending: (at === -1 ? live : live.slice(0, at)).filter(
      (item) => matches(item) && !loadedIds.has(getId(item)),
    ).length,
  };
}

/**
 * Merges a REST list with live items. While the stream is on and the table is at the top, each
 * matching live item joins the list at once. Otherwise the list is frozen: items that arrive
 * later are only counted, so the rows under the pointer do not move. `flush` releases them.
 */
export function useLiveFeed<T>({
  loaded,
  live,
  matches,
  getId,
  getTime,
}: LiveFeedOptions<T>): LiveFeed<T> {
  /** True while the stream is on. */
  const [stream, setStreamState] = useState(true);
  /** True while the table is scrolled to the top. */
  const [atTop, setAtTop] = useState(true);
  /** Freeze marker: the newest live item that was accepted when the feed froze, or undefined when it held none. Undefined as a whole means not frozen. */
  const [held, setHeld] = useState<{ anchor: string | undefined }>();
  /** Scroll region of the table. */
  const scroller = useRef<HTMLElement | null>(null);
  /** IDs of the live items that existed when the feed mounted. */
  const [mountIds] = useState(() => new Set(live.map(getId)));

  /** Newest live item, the anchor of a new freeze. */
  const newest = live[0] ? getId(live[0]) : undefined;
  /** Freezes the feed at the current newest live item, unless it is frozen already. */
  const hold = () => setHeld((current) => current ?? { anchor: newest });

  /** Live items that join the list, and the count of matching items that wait. */
  const { accepted, pending } = useMemo(
    () => splitLive(live, held?.anchor, held !== undefined, loaded, matches, getId),
    [held, live, loaded, matches, getId],
  );

  /** Merged list without repeated IDs, newest start time first. */
  const rows = useMemo(() => {
    /** IDs that the list already holds. */
    const seen = new Set<string>();
    return [...accepted, ...loaded]
      .filter((item) => !seen.has(getId(item)) && seen.add(getId(item)))
      .sort((a, b) => Date.parse(getTime(b)) - Date.parse(getTime(a)));
  }, [accepted, loaded, getId, getTime]);

  /** IDs of the accepted live items that are new since the mount. */
  const freshIds = useMemo(
    () => new Set(accepted.map(getId).filter((id) => !mountIds.has(id))),
    [accepted, getId, mountIds],
  );

  return {
    rows,
    freshIds,
    pending,
    stream,
    scroller,
    setStream: (on) => {
      setStreamState(on);
      if (!on) {
        hold();
      } else if (atTop) {
        setHeld(undefined);
      }
    },
    onScrollTop: (top) => {
      setAtTop(top);
      if (!top) {
        hold();
      } else if (stream) {
        setHeld(undefined);
      }
    },
    flush: () => {
      scroller.current?.scrollTo({ top: 0 });
      setHeld(stream ? undefined : { anchor: newest });
    },
  };
}
