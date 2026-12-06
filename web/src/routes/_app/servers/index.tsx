import { createFileRoute } from "@tanstack/react-router";
import { ServersPage } from "@/features/servers/servers-page";

/** Servers route: the server grid and the Add server wizard. */
export const Route = createFileRoute("/_app/servers/")({
  /** Renders the Servers page. */
  component: ServersPage,
});
