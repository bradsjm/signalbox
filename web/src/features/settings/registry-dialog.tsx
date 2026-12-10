import { useForm } from "@tanstack/react-form";
import type { RegistryCredentialBody } from "@/api/gen/signalbox";
import { CreateRegistryCredentialBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { ControlField, TextField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { SecretSelect } from "@/features/wizard/secret-select";
import { zodCheck } from "@/lib/zod-check";

/** Message for a registry host that does not match the API pattern. */
const REGISTRY_FORMAT = "Use lowercase letters, digits, dots, and hyphens, then an optional port.";

/** Validator of the API pattern of the registry host, with the format message. */
const checkRegistryFormat = zodCheck(CreateRegistryCredentialBody.shape.registry, REGISTRY_FORMAT);

/** Field validator of the registry host: a value first, then the API pattern. */
const checkRegistry = ({ value }: { value: string }) =>
  value === "" ? "Enter a value." : checkRegistryFormat({ value });

/** Field validator of the user name: the API length bounds. */
const checkUsername = zodCheck(CreateRegistryCredentialBody.shape.username);

/** Field validator of the password secret: a secret must be selected. */
const checkSecret = ({ value }: { value: string }) => (value ? undefined : "Select a secret.");

/** Props of `RegistryDialog`. */
type RegistryDialogProps = {
  /** Dialog title. */
  title: string;
  /** Label of the submit button. */
  submitLabel: string;
  /** Values of the credential to edit; omit it to add a credential. */
  initial?: RegistryCredentialBody;
  /** Sends the values; it rejects with the API error when the request fails. */
  onSubmit: (values: RegistryCredentialBody) => Promise<void>;
  /** Closes the dialog. */
  onClose: () => void;
};

/**
 * Dialog with the registry host, the user name, and the secret that holds the password, for adding
 * and editing a registry credential. The password is picked from the stored secrets, so the dialog
 * never shows or sends a password; "Create secret" adds one without leaving the dialog.
 */
export function RegistryDialog({
  title,
  submitLabel,
  initial = { registry: "", username: "", secretId: "" },
  onSubmit,
  onClose,
}: RegistryDialogProps) {
  /** Form state with the three credential fields. */
  const form = useForm({
    defaultValues: initial,
    onSubmit: async ({ value }) => {
      try {
        await onSubmit(value);
        onClose();
      } catch (error) {
        reportSubmitError(error, "Save", form);
      }
    },
  });
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <FormRoot form={form} className="grid gap-4">
          <form.Field name="registry" validators={{ onChange: checkRegistry }}>
            {(field) => (
              <TextField
                field={field}
                id="registry-host"
                label="Registry"
                hint="Host name with an optional port, for example ghcr.io. Docker Hub images use docker.io."
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </form.Field>
          <form.Field name="username" validators={{ onChange: checkUsername }}>
            {(field) => (
              <TextField
                field={field}
                id="registry-username"
                label="Username"
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </form.Field>
          <form.Field name="secretId" validators={{ onChange: checkSecret }}>
            {(field) => (
              <ControlField field={field} id="registry-secret" label="Password">
                {(control) => (
                  <SecretSelect
                    label="registry password"
                    id={control.id}
                    invalid={control["aria-invalid"]}
                    describedBy={control["aria-describedby"]}
                    required
                    value={field.state.value}
                    onChange={field.handleChange}
                  />
                )}
              </ControlField>
            )}
          </form.Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <SubmitButton form={form}>{submitLabel}</SubmitButton>
          </DialogFooter>
        </FormRoot>
      </DialogContent>
    </Dialog>
  );
}
