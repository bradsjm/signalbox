import { createFileRoute } from "@tanstack/react-router";

/** Profiles route; slice 6c replaces this placeholder with the profile list. */
export const Route = createFileRoute("/_app/profiles/")({
  /** Renders the page heading. */
  component: () => <h1 className="text-xl font-semibold">Profiles</h1>,
});
