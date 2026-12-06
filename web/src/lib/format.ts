/** Formats a duration in milliseconds as days, hours, and minutes, dropping the zero leading units. */
export function formatUptime(ms: number): string {
  /** Whole minutes of the duration; a negative duration counts as zero. */
  const totalMinutes = Math.max(0, Math.floor(ms / 60_000));
  /** Whole days. */
  const days = Math.floor(totalMinutes / 1440);
  /** Hours after the whole days. */
  const hours = Math.floor((totalMinutes % 1440) / 60);
  /** Minutes after the whole hours. */
  const minutes = totalMinutes % 60;
  if (days > 0) {
    return `${days}d ${hours}h`;
  }
  if (hours > 0) {
    return `${hours}h ${minutes}m`;
  }
  return `${minutes}m`;
}
