import { createFileRoute } from "@tanstack/react-router";
import {
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListProfilesQueryOptions,
} from "@/api/gen/signalbox";
import { ClientsPage } from "@/features/clients/clients-page";
import { flag, optional, text } from "@/routes/-search";

/** Clients route: the client grid, the New client dialog, and the one-time token dialog. */
export const Route = createFileRoute("/_app/clients/")({
  /** URL state of the page: `add` opens the New client dialog, for example from the command palette, and `q` is the search text. */
  validateSearch: (search: Record<string, unknown>) =>
    optional({ add: flag(search.add), q: text(search.q) }),
  /**
   * Starts the lists that the Clients page needs.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getListProfilesQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the Clients page. */
  component: ClientsPage,
});
