import { createFileRoute } from "@tanstack/react-router";
import { ProfilesPage } from "@/features/profiles/profiles-page";

/** Profiles route: the profile grid. */
export const Route = createFileRoute("/_app/profiles/")({
  /** Renders the Profiles page. */
  component: ProfilesPage,
});
