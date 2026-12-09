import { createFileRoute } from "@tanstack/react-router";
import {
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListProfilesQueryOptions,
} from "@/api/gen/signalbox";
import { ProfilesPage } from "@/features/profiles/profiles-page";

/** Profiles route: the profile grid. */
export const Route = createFileRoute("/_app/profiles/")({
  /** Starts the lists that the Profiles page needs. */
  loader: ({ context }) =>
    Promise.all([
      context.queryClient.prefetchQuery(getListProfilesQueryOptions()),
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]),
  /** Renders the Profiles page. */
  component: ProfilesPage,
});
