import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "@xyflow/react/dist/style.css";
import "./styles.css";

import { MutationCache, QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { LucideProvider } from "lucide-react";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ApiError } from "@/api/errors";
import { redirectToLogin } from "@/lib/session-redirect";
import { routeTree } from "./routeTree.gen";

// Mock mode (`bun run dev:mock`) answers the API in the browser. Production builds drop this
// branch, because Vite replaces the mode with a constant.
if (import.meta.env.MODE === "mock") {
  /** Mock gateway module. */
  const { installMockApi } = await import("./mock/install");
  installMockApi();
}

/** Sends the app to `/login` when a request fails because the session is gone. */
function onSessionLost(error: Error): void {
  if (error instanceof ApiError && error.status === 401) {
    redirectToLogin(router);
  }
}

/** Query client whose queries do not retry client errors and retry other failures twice. */
const queryClient = new QueryClient({
  /**
   * Cache whose error handler sends a mutation that fails with 401 to the login page. On `/login`
   * the redirect does nothing, so a wrong password still shows its error there.
   */
  mutationCache: new MutationCache({ onError: onSessionLost }),
  /** Cache whose error handler sends a query that fails with 401 to the login page. */
  queryCache: new QueryCache({
    /**
     * Redirects to `/login` with the current path when the session is gone. Later 401s from
     * queries that were already in flight are ignored once the app is on `/login`, so the
     * `redirect` parameter never points at the login page itself.
     */
    onError: onSessionLost,
  }),
  /** Defaults for every query and mutation. */
  defaultOptions: {
    /** Defaults for every query. */
    queries: {
      /**
       * Time in milliseconds that fetched data counts as fresh. A route loader prefetches the data
       * of a page when the pointer rests on a link, so a click right after must not fetch it twice.
       * The live stream and the mutations invalidate the queries whose data changes, so a fresh
       * entry is not out of date for longer than the stream is down.
       */
      staleTime: 10_000,
      /** Retries only failures that are not an API error with a status below 500. */
      retry: (failureCount, error) =>
        !(error instanceof ApiError && error.status < 500) && failureCount < 2,
    },
  },
});

/** Router for the app; routes read the query client from their context. */
const router = createRouter({
  /** Route tree that the router plugin generates from `src/routes`. */
  routeTree,
  /** Context that every route loader can read. */
  context: { queryClient },
  /** Preloads a route when the pointer rests on a link to it. */
  defaultPreload: "intent",
  /** Runs a loader on every preload, because the query client decides whether its data is fresh. */
  defaultPreloadStaleTime: 0,
});

declare module "@tanstack/react-router" {
  /** Registers the router type so links and hooks are type-checked. */
  interface Register {
    /** Router type of the app. */
    router: typeof router;
  }
}

/** Mount element from `index.html`. */
const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Root element not found");
}
createRoot(rootElement).render(
  <StrictMode>
    {/* Every Lucide icon uses the 1.75px stroke of the design system. */}
    <LucideProvider strokeWidth={1.75}>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </LucideProvider>
  </StrictMode>,
);
