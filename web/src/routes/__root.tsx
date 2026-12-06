import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";

/** Root route that renders the matched child route, the toast region, and the not-found page. */
export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  /** Renders the matched child route inside the tooltip provider, with the toast region. */
  component: () => (
    <TooltipProvider>
      <Outlet />
      <Toaster />
    </TooltipProvider>
  ),
  /** Renders when no route matches the path. */
  notFoundComponent: () => (
    <main>
      <p>Page not found.</p>
    </main>
  ),
});
