import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import {
  type Client,
  getListProfilesQueryKey,
  type Profile,
  useDeleteProfile,
} from "@/api/gen/signalbox";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";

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
 * for such a profile the dialog names the number of clients and disables Delete.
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
    <AlertDialog open={open && profile !== undefined} onOpenChange={(next) => !next && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete profile {profile?.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            {used > 0
              ? `${used} ${used === 1 ? "client uses" : "clients use"} this profile. Move ${used === 1 ? "it" : "them"} to another profile first.`
              : "This cannot be undone."}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <AlertDialogAction
            disabled={used > 0}
            onClick={async () => {
              if (!profile) {
                return;
              }
              try {
                await remove.mutateAsync({ id: profile.id });
                await queryClient.invalidateQueries({ queryKey: getListProfilesQueryKey() });
                onDeleted?.();
              } catch (error) {
                if (error instanceof ApiError && error.status === 409) {
                  // A client moved to the profile after the dialog opened.
                  toast.error("A client uses this profile. Move it to another profile first.");
                } else {
                  toast.error(
                    `Deleting ${profile.name} failed. ${error instanceof Error ? error.message : String(error)}`,
                  );
                }
              }
            }}
          >
            Delete profile
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
