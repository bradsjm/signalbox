import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";

/** Props of `FeedBar`. */
type FeedBarProps = {
  /** True while the stream is on. */
  stream: boolean;
  /** Called with the new state of the switch. */
  onStream: (on: boolean) => void;
  /** Number of live items that wait. */
  pending: number;
  /** Plural noun of the items, for the button text: `calls` or `events`. */
  noun: "calls" | "events";
  /** Shows the waiting items and scrolls to the top. */
  onFlush: () => void;
};

/** Bar above a live feed: the Stream switch and, while items wait, the button that shows them. */
export function FeedBar({ stream, onStream, pending, noun, onFlush }: FeedBarProps) {
  return (
    <div className="flex items-center gap-3">
      <Label>
        <Switch checked={stream} onCheckedChange={onStream} />
        Stream
      </Label>
      {pending > 0 ? (
        <Button variant="outline" size="sm" data-testid="feed-pending" onClick={onFlush}>
          {pending} new {pending === 1 ? noun.slice(0, -1) : noun}
        </Button>
      ) : null}
    </div>
  );
}
