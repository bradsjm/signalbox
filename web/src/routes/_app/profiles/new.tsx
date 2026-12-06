import { createFileRoute } from "@tanstack/react-router";
import { ProfileEditor } from "@/features/profiles/profile-editor";

/** Profile editor route for a new profile. */
export const Route = createFileRoute("/_app/profiles/new")({
  /** Renders the editor with an empty profile. */
  component: ProfileEditor,
});
