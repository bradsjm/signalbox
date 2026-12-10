import { useCallback, useSyncExternalStore } from "react";

/** Returns true while the media query matches; the value updates when the match changes. */
export function useMediaQuery(query: string): boolean {
  /** Subscribes to changes of the match; returns the unsubscribe function. */
  const subscribe = useCallback(
    (onChange: () => void) => {
      /** Media query list of the query. */
      const list = window.matchMedia(query);
      list.addEventListener("change", onChange);
      return () => list.removeEventListener("change", onChange);
    },
    [query],
  );
  return useSyncExternalStore(subscribe, () => window.matchMedia(query).matches);
}
