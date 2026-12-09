import type { QueryClient } from "@tanstack/react-query";
import { createRootRouteWithContext, Outlet } from "@tanstack/react-router";
import { domMax, LazyMotion, MotionConfig } from "motion/react";
import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";

/** Root route that wraps the app in motion, tooltip, and toast providers. */
export const Route = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  /** Renders the matched child route inside LazyMotion, reduced-motion config, tooltips, and toasts. */
  component: () => (
    <LazyMotion features={domMax}>
      <MotionConfig reducedMotion="user">
        <TooltipProvider>
          <Outlet />
          <Toaster />
        </TooltipProvider>
      </MotionConfig>
    </LazyMotion>
  ),
  /** Renders when no route matches the path. */
  notFoundComponent: () => (
    <main className="p-8">
      <p className="text-muted-foreground">Page not found.</p>
    </main>
  ),
});
