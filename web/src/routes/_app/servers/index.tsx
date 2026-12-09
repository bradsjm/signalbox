import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";
import { ServersPage } from "@/features/servers/servers-page";

/** Servers route: the server grid, the inspector, and the Add server wizard. */
export const Route = createFileRoute("/_app/servers/")({
  /**
   * URL state of the page, so reload, Back, and links from the sidebar, dashboard, and command
   * palette restore it: `state` is the triage filter, `inspect` the server ID in the inspector,
   * and `add` opens the Add server wizard. Every key is optional; a bad value is dropped.
   */
  validateSearch: z.object({
    state: z.enum(["all", "ready", "attention", "stopped"]).optional().catch(undefined),
    inspect: z.string().optional().catch(undefined),
    add: z.boolean().optional().catch(undefined),
  }),
  /** Renders the Servers page. */
  component: ServersPage,
});
