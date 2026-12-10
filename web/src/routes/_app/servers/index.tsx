import { createFileRoute } from "@tanstack/react-router";
import { getListServersQueryOptions } from "@/api/gen/signalbox";
import { ServersPage } from "@/features/servers/servers-page";
import { flag, oneOf, optional, text } from "@/routes/-search";

/** Servers route: the server grid, the inspector, and the Add server wizard. */
export const Route = createFileRoute("/_app/servers/")({
  /**
   * URL state of the page, so reload, Back, and links from the sidebar, dashboard, and command
   * palette restore it: `state` is the triage filter, `q` the search text, `kind` the kind filter,
   * `inspect` the server ID in the inspector, and `add` opens the Add server wizard. The sign-in callback adds `signin` and `message`, which
   * the page shows once and removes. Every key is optional; a bad value is dropped.
   */
  validateSearch: (search: Record<string, unknown>) =>
    optional({
      state: oneOf(search.state, ["all", "ready", "attention", "stopped"]),
      q: text(search.q),
      kind: text(search.kind),
      inspect: text(search.inspect),
      add: flag(search.add),
      signin: oneOf(search.signin, ["ok", "error"]),
      message: text(search.message),
    }),
  /**
   * Starts the server list.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([context.queryClient.prefetchQuery(getListServersQueryOptions())]);
  },
  /** Renders the Servers page. */
  component: ServersPage,
});
