import { createFileRoute } from "@tanstack/react-router";

/** Topology route; the live graph arrives in a later step. */
export const Route = createFileRoute("/_app/topology")({
  /** Renders the placeholder page. */
  component: TopologyPage,
});

/** Placeholder Topology page with its heading. */
function TopologyPage() {
  return <h1 className="text-xl font-semibold">Topology</h1>;
}
