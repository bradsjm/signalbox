import { createFileRoute } from "@tanstack/react-router";
import { ProfileEditor } from "@/features/profiles/profile-editor";

/** Profile editor route for an existing profile. */
export const Route = createFileRoute("/_app/profiles/$profileId")({
  /** Renders the editor for the profile in the path. */
  component: EditProfile,
});

/** Editor page of the profile named by the path. */
function EditProfile() {
  /** Profile ID from the path. */
  const { profileId } = Route.useParams();
  return <ProfileEditor key={profileId} profileId={profileId} />;
}
