import { createFileRoute } from "@tanstack/react-router";

/** Clients route; slice 6c replaces this placeholder with the client list. */
export const Route = createFileRoute("/_app/clients/")({
  /** Renders the page heading. */
  component: () => <h1 className="text-xl font-semibold">Clients</h1>,
});
