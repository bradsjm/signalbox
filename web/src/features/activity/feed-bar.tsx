import { Pause, Play } from "lucide-react";
import { Button } from "@/components/ui/button";

/** Props of `FeedBar`. */
type FeedBarProps = {
  /** True while new items join the feed. */
  stream: boolean;
  /** Called with the new state when the user pauses or resumes the updates. */
  onStream: (on: boolean) => void;
  /** Number of live items that wait. */
  pending: number;
  /** Plural noun of the items, for the button text: `calls` or `events`. */
  noun: "calls" | "events";
  /** Shows the waiting items and scrolls to the top. */
  onFlush: () => void;
};

/**
 * Controls of a live feed: while items wait, the button that shows them, then the button that
 * pauses or resumes the updates.
 */
export function FeedBar({ stream, onStream, pending, noun, onFlush }: FeedBarProps) {
  return (
    <div className="flex items-center gap-2">
      {pending > 0 ? (
        <Button variant="outline" size="sm" data-testid="feed-pending" onClick={onFlush}>
          {pending} new {pending === 1 ? noun.slice(0, -1) : noun}
        </Button>
      ) : null}
      <Button
        variant="outline"
        size="sm"
        data-testid="feed-stream"
        data-stream={stream}
        onClick={() => onStream(!stream)}
      >
        {stream ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
        {stream ? "Pause updates" : "Resume updates"}
      </Button>
    </div>
  );
}
