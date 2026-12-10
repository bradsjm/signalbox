import { createFileRoute, Outlet, redirect, useRouterState } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { ApiError } from "@/api/errors";
import { getSetupStatus, me } from "@/api/gen/signalbox";
import { Button } from "@/components/ui/button";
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

/**
 * Shell with the live stream, sidebar, top bar, command palette, and page canvas. Below `md` the
 * sidebar moves into a sheet that the top bar opens; the page column never scrolls sideways.
 * A change of the page path moves the focus to the page canvas, so a screen reader announces the
 * new page. The first focusable element is the skip link, which moves the focus to the canvas too.
 */
function AppLayout() {
  /** True while the global command palette is open. */
  const [commandOpen, setCommandOpen] = useState(false);
  /** Page canvas that takes the focus after a page change. */
  const main = useRef<HTMLElement>(null);
  /** Path of the shown page; undefined until the router resolves the first page. */
  const pathname = useRouterState({ select: (state) => state.resolvedLocation?.pathname });
  /** Path at the last focus decision, so the first page and search-only changes keep the focus. */
  const shownPath = useRef(pathname);

  // A dialog, a sheet, or the command palette that holds the focus also owns where it goes next.
  useEffect(() => {
    /** Path before this change. */
    const previous = shownPath.current;
    shownPath.current = pathname;
    if (previous === undefined || previous === pathname) {
      return;
    }
    if (document.activeElement?.closest('[role="dialog"], [role="alertdialog"]')) {
      return;
    }
    main.current?.focus({ preventScroll: true });
  }, [pathname]);

  return (
    <div className="flex min-h-svh bg-background">
      {/* Hidden until it gets the keyboard focus; then it floats over the top-left corner of the shell. */}
      <Button
        render={<a href="#main" />}
        variant="outline"
        className="fixed top-2.5 left-2.5 z-50 not-focus:sr-only"
        onClick={(event) => {
          // Focuses the canvas in place, so the router does not handle the fragment as a navigation.
          event.preventDefault();
          main.current?.focus();
        }}
      >
        Skip to content
      </Button>
      <LiveProvider />
      <Sidebar />
      <div className="flex min-w-0 flex-1 flex-col">
        <TopBar onOpenCommand={() => setCommandOpen(true)} />
        <main
          ref={main}
          id="main"
          tabIndex={-1}
          className="mx-auto w-full max-w-[90rem] min-w-0 flex-1 p-4 outline-none sm:p-6"
        >
          <Outlet />
        </main>
      </div>
      <CommandPalette open={commandOpen} onOpenChange={setCommandOpen} />
    </div>
  );
}
