import { useEffect, useState } from "react";

/**
 * Returns `value` after it stays unchanged for `ms` milliseconds. The value must compare by
 * value (a string or number), because an object that changes identity on every render would
 * restart the timer on every render.
 */
export function useDebounced<T extends string | number>(value: T, ms: number): T {
  /** Last value that stayed unchanged for `ms`. */
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    /** Timer that publishes the value. */
    const timer = setTimeout(() => setSettled(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return settled;
}
