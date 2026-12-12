import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";

/** Root route that wraps the app in the tooltip and toast providers. */
export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  /** Renders the matched child route with tooltips and toasts. */
  component: () => (
    <TooltipProvider>
      <Outlet />
      {/* Keep the sticky Save and Cancel buttons reachable when a toast appears or the bar wraps. */}
      <Toaster offset={{ bottom: "4.5rem" }} mobileOffset={{ bottom: "7rem" }} />
    </TooltipProvider>
  ),
  /** Renders when no route matches the path. */
  notFoundComponent: () => (
    <main className="p-8">
      <p className="text-muted-foreground">Page not found.</p>
    </main>
  ),
});
