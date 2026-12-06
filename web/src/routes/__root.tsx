import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";

/** Root route that renders the matched child route and the not-found page. */
export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  /** Renders the matched child route. */
  component: () => <Outlet />,
  /** Renders when no route matches the path. */
  notFoundComponent: () => (
    <main>
      <p>Page not found.</p>
    </main>
  ),
});
