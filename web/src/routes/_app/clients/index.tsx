import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";
import { ClientsPage } from "@/features/clients/clients-page";

/** Clients route: the client grid, the New client dialog, and the one-time token dialog. */
export const Route = createFileRoute("/_app/clients/")({
  /** URL state of the page: `add` opens the New client dialog, for example from the command palette. */
  validateSearch: z.object({
    add: z.boolean().optional().catch(undefined),
  }),
  /** Renders the Clients page. */
  component: ClientsPage,
});
