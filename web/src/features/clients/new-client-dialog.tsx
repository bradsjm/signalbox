import { useQueryClient } from "@tanstack/react-query";
import { getListClientsQueryKey, useCreateClient } from "@/api/gen/signalbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { ClientForm, DEFAULT_PROFILE_ID } from "./client-form";

/** Props of `NewClientDialog`. */
type NewClientDialogProps = {
  /** Called with the ID and one-time token after the client is created; the dialog closes itself first. */
  onCreated: (created: { id: string; token: string }) => void;
  /** Closes the dialog. */
  onClose: () => void;
};

/** Dialog with the New client form; it hands the one-time token to the caller and keeps no copy. */
export function NewClientDialog({ onCreated, onClose }: NewClientDialogProps) {
  /** Query client that refreshes the client list after the create. */
  const queryClient = useQueryClient();
  /** Mutation that creates the client; the cache drops its result, which holds the token, at once. */
  const create = useCreateClient({ mutation: { gcTime: 0 } });
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>New client</DialogTitle>
          <DialogDescription className="sr-only">
            Name the client and choose its profile and tool exposure.
          </DialogDescription>
        </DialogHeader>
        <ClientForm
          initial={{
            name: "",
            description: "",
            profileId: DEFAULT_PROFILE_ID,
            exposure: "auto",
            pinnedTools: [],
          }}
          submitLabel="Create client"
          onCancel={onClose}
          onSubmit={async (values) => {
            /** Created client with its token. */
            const created = await create.mutateAsync({ data: values });
            create.reset();
            void queryClient.invalidateQueries({ queryKey: getListClientsQueryKey() });
            onClose();
            onCreated({ id: created.id, token: created.token });
          }}
        />
      </DialogContent>
    </Dialog>
  );
}
