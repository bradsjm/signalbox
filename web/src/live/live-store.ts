import { useSyncExternalStore } from "react";
import { emptyLive, type LiveState } from "./live-state";

/** Connection status of the live stream. */
export type LiveStatus = "connecting" | "live" | "reconnecting" | "offline";

/** Small external store: a value, its listeners, and the three functions React needs. */
function createStore<T>(initial: T) {
  /** Current value. */
  let value = initial;
  /** Functions to call after each change. */
  const listeners = new Set<() => void>();
  return {
    /** Returns the current value. */
    get: (): T => value,
    /** Sets the value and notifies the listeners when it is a different value. */
    set: (next: T): void => {
      if (Object.is(next, value)) {
        return;
      }
      value = next;
      for (const listener of listeners) {
        listener();
      }
    },
    /** Adds a listener and returns the function that removes it. */
    subscribe: (listener: () => void): (() => void) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

/** Store of the live state. */
const liveStore = createStore<LiveState>(emptyLive());

/** Store of the stream status. */
const statusStore = createStore<LiveStatus>("connecting");

/** Activity feeds that can lose rows during a stream gap. */
export type FeedKey = "feed-calls" | "feed-events";

/** Each feed advances independently of its REST cache and any page request in flight. */
const refreshes = {
  /** Recover stored calls after the recorder flushes. */
  "feed-calls": createStore(0),
  /** Recover stored activity events. */
  "feed-events": createStore(0),
};

/** Signals that the feed needs its newest page again. */
export function requestFeedRefresh(key: FeedKey): void {
  refreshes[key].set(refreshes[key].get() + 1);
}

/** Returns the latest refresh request for the mounted feed. */
export function useFeedRefresh(key: FeedKey): number {
  return useSyncExternalStore(refreshes[key].subscribe, refreshes[key].get);
}

/** Returns the current live state. */
export const getLive = liveStore.get;

/** Replaces the live state and notifies subscribers when it is a different object. */
export const setLive = liveStore.set;

/** Subscribes to live state changes and returns the unsubscribe function. */
export const subscribeLive = liveStore.subscribe;

/** Returns the current stream status. */
export const getLiveStatus = statusStore.get;

/** Replaces the stream status and notifies subscribers when it changed. */
export const setLiveStatus = statusStore.set;

/**
 * Reads a part of the live state. The component renders again only when the selected value
 * changes, so the selector must return a stable reference (a state part or a primitive), never a
 * new object or array.
 */
export function useLive<T>(selector: (state: LiveState) => T): T {
  return useSyncExternalStore(liveStore.subscribe, () => selector(liveStore.get()));
}

/** Reads the stream status. */
export function useLiveStatus(): LiveStatus {
  return useSyncExternalStore(statusStore.subscribe, statusStore.get);
}
