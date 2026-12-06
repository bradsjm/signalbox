import { createFileRoute } from "@tanstack/react-router";
import { ClientsPage } from "@/features/clients/clients-page";

/** Clients route: the client grid, the New client dialog, and the one-time token dialog. */
export const Route = createFileRoute("/_app/clients/")({
  /** Renders the Clients page. */
  component: ClientsPage,
});
