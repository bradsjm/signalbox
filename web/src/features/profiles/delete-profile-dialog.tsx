import { useQueryClient } from "@tanstack/react-query";
import { ApiError } from "@/api/errors";
import {
  type Client,
  getListProfilesQueryKey,
  type Profile,
  useDeleteProfile,
} from "@/api/gen/signalbox";
import { ConfirmDialog } from "@/components/confirm-dialog";

/** Props of `DeleteProfileDialog`. */
type DeleteProfileDialogProps = {
  /** Profile to delete; it stays set after close, so the title keeps its name while it fades. */
  profile: Profile | undefined;
  /** True while the dialog is open. */
  open: boolean;
  /** All clients, including the anonymous client, to count the clients that use the profile. */
  clients: Client[];
  /** Closes the dialog. */
  onClose: () => void;
  /** Called after the profile is deleted, for example to leave its editor. */
  onDeleted?: () => void;
};

/**
 * Delete confirmation of a profile. The API refuses to delete a profile that a client uses, so
 * for such a profile the dialog names the number of clients and blocks Delete. A client that
 * moves to the profile after the dialog opened makes the delete fail inside the dialog.
 */
export function DeleteProfileDialog({
  profile,
  open,
  clients,
  onClose,
  onDeleted,
}: DeleteProfileDialogProps) {
  /** Query client that refreshes the list after a delete. */
  const queryClient = useQueryClient();
  /** Mutation that deletes a profile. */
  const remove = useDeleteProfile();
  /** Number of clients that use the profile, including the anonymous client that the API counts too. */
  const used = profile ? clients.filter((client) => client.profileId === profile.id).length : 0;
  return (
    <ConfirmDialog
      open={open && profile !== undefined}
      onOpenChange={(next) => !next && onClose()}
      title={`Delete profile ${profile?.name}?`}
      description="This cannot be undone."
      confirmLabel="Delete profile"
      blockedReason={
        used > 0
          ? `${used} ${used === 1 ? "client uses" : "clients use"} this profile. Move ${used === 1 ? "it" : "them"} to another profile first.`
          : undefined
      }
      onConfirm={async () => {
        if (profile) {
          await remove.mutateAsync({ id: profile.id }).catch((error) => {
            // A client moved to the profile after the dialog opened.
            throw error instanceof ApiError && error.status === 409
              ? new Error("A client uses this profile. Move it to another profile first.")
              : error;
          });
          await queryClient.invalidateQueries({ queryKey: getListProfilesQueryKey() });
          onDeleted?.();
        }
      }}
    />
  );
}
