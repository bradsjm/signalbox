import { createFileRoute } from "@tanstack/react-router";

/** Activity route; the event and call feed arrives in a later step. */
export const Route = createFileRoute("/_app/activity")({
  /** Renders the placeholder page. */
  component: ActivityPage,
});

/** Placeholder Activity page with its heading. */
function ActivityPage() {
  return <h1 className="text-xl font-semibold">Activity</h1>;
}
