import { createFileRoute } from "@tanstack/react-router";

/** Servers route; slice 6b replaces this placeholder with the server list. */
export const Route = createFileRoute("/_app/servers/")({
  /** Renders the page heading. */
  component: () => <h1 className="text-xl font-semibold">Servers</h1>,
});
