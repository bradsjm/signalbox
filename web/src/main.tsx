import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./styles.css";

import { QueryCache, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createRouter, RouterProvider } from "@tanstack/react-router";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ApiError } from "@/api/errors";
import { routeTree } from "./routeTree.gen";

/** Query client whose queries do not retry client errors and retry other failures twice. */
const queryClient = new QueryClient({
  /** Cache whose error handler sends a query that fails with 401 to the login page. */
  queryCache: new QueryCache({
    /**
     * Redirects to `/login` with the current path when the session is gone. Later 401s from
     * queries that were already in flight are ignored once the app is on `/login`, so the
     * `redirect` parameter never points at the login page itself.
     */
    onError: (error) => {
      if (
        error instanceof ApiError &&
        error.status === 401 &&
        router.state.location.pathname !== "/login"
      ) {
        void router.navigate({ to: "/login", search: { redirect: router.state.location.href } });
      }
    },
  }),
  /** Defaults for every query and mutation. */
  defaultOptions: {
    /** Defaults for every query. */
    queries: {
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
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
