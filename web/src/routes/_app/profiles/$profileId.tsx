import { createFileRoute } from "@tanstack/react-router";
import {
  getGetProfileQueryOptions,
  getGetSettingsQueryOptions,
  getListClientsQueryOptions,
  getListServersQueryOptions,
} from "@/api/gen/signalbox";
import { ProfileEditor } from "@/features/profiles/profile-editor";

/** Profile editor route for an existing profile. */
export const Route = createFileRoute("/_app/profiles/$profileId")({
  /**
   * Starts the profile and the lists that the editor needs.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context, params }) => {
    void Promise.all([
      context.queryClient.prefetchQuery(getGetProfileQueryOptions(params.profileId)),
      context.queryClient.prefetchQuery(getListServersQueryOptions()),
      context.queryClient.prefetchQuery(getListClientsQueryOptions()),
      context.queryClient.prefetchQuery(getGetSettingsQueryOptions()),
    ]);
  },
  /** Renders the editor for the profile in the path. */
  component: EditProfile,
});

/** Editor page of the profile named by the path. */
function EditProfile() {
  /** Profile ID from the path. */
  const { profileId } = Route.useParams();
  return <ProfileEditor key={profileId} profileId={profileId} />;
}
