import { createFileRoute, Outlet, redirect } from "@tanstack/react-router";
import { useState } from "react";
import { ApiError } from "@/api/errors";
import { getSetupStatus, me } from "@/api/gen/signalbox";
import { CommandPalette } from "@/features/shell/command-palette";
import { Sidebar } from "@/features/shell/sidebar";
import { TopBar } from "@/features/shell/top-bar";
import { LiveProvider } from "@/live/live-provider";

/**
 * Pathless layout of every signed-in page. Its `beforeLoad` checks the session: without one it
 * redirects to `/setup` while setup is open, and otherwise to `/login` with the current path.
 */
export const Route = createFileRoute("/_app")({
  /** Checks the session before any child route loads. */
  beforeLoad: async ({ location }) => {
    try {
      await me();
    } catch (error) {
      if (!(error instanceof ApiError) || error.status !== 401) {
        throw error;
      }
      /** Setup state that decides between the setup and login pages. */
      const status = await getSetupStatus();
      if (status.required) {
        throw redirect({ to: "/setup" });
      }
      throw redirect({ to: "/login", search: { redirect: location.href } });
    }
  },
  /** Renders the shell around the child route. */
  component: AppLayout,
});

/** Shell with the live stream, sidebar, consolidated top bar, `⌘K` palette, and page canvas. */
function AppLayout() {
  /** True while the global `⌘K` command palette is open. */
  const [commandOpen, setCommandOpen] = useState(false);
  return (
    <div className="flex min-h-svh bg-background">
      <LiveProvider />
      <Sidebar />
      <div className="flex min-w-0 flex-1 flex-col">
        <TopBar onOpenCommand={() => setCommandOpen(true)} />
        <main className="mx-auto w-full max-w-[90rem] flex-1 p-5 sm:p-6">
          <Outlet />
        </main>
      </div>
      <CommandPalette open={commandOpen} onOpenChange={setCommandOpen} />
    </div>
  );
}
