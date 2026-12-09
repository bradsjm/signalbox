import { createFileRoute } from "@tanstack/react-router";
import {
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListServersQueryOptions,
} from "@/api/gen/signalbox";
import { ProfileEditor } from "@/features/profiles/profile-editor";

/** Profile editor route for a new profile. */
export const Route = createFileRoute("/_app/profiles/new")({
  /**
   * Starts the lists that the editor needs.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getListServersQueryOptions()),
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the editor with an empty profile. */
  component: ProfileEditor,
});
