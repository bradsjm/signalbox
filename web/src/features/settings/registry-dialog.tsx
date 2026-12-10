import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import type { RegistryCredentialBody } from "@/api/gen/signalbox";
import { CreateRegistryCredentialBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { SecretSelect } from "@/features/wizard/secret-select";
import { zodCheck } from "@/lib/zod-check";

/** Form fields that the dialog renders; an API error for another field shows as a toast. */
const SHOWN_FIELDS = ["registry", "username", "secretId"] as const;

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
  /** Field errors that the API returned for the last submit, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state with the three credential fields. */
  const form = useForm({
    defaultValues: initial,
    onSubmit: async ({ value }) => {
      setServerErrors({});
      try {
        await onSubmit(value);
        onClose();
      } catch (error) {
        reportSubmitError(error, "Save", setServerErrors, SHOWN_FIELDS);
      }
    },
  });
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <form noValidate className="grid gap-4" onSubmit={(event) => submitForm(event, form)}>
          <form.Field
            name="registry"
            validators={{ onChange: checkRegistry, onSubmit: checkRegistry }}
          >
            {(field) => (
              <FieldShell
                id="registry-host"
                label="Registry"
                hint="Host name with an optional port, for example ghcr.io. Docker Hub images use docker.io."
                error={
                  (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                  serverErrors.registry
                }
              >
                {(props) => (
                  <Input
                    {...props}
                    name="registry"
                    autoCapitalize="none"
                    autoComplete="off"
                    spellCheck={false}
                    value={field.state.value}
                    onBlur={field.handleBlur}
                    onChange={(event) => {
                      setServerErrors({});
                      field.handleChange(event.target.value);
                    }}
                  />
                )}
              </FieldShell>
            )}
          </form.Field>
          <form.Field
            name="username"
            validators={{ onChange: checkUsername, onSubmit: checkUsername }}
          >
            {(field) => (
              <FieldShell
                id="registry-username"
                label="Username"
                error={
                  (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                  serverErrors.username
                }
              >
                {(props) => (
                  <Input
                    {...props}
                    name="username"
                    autoCapitalize="none"
                    autoComplete="off"
                    spellCheck={false}
                    value={field.state.value}
                    onBlur={field.handleBlur}
                    onChange={(event) => {
                      setServerErrors({});
                      field.handleChange(event.target.value);
                    }}
                  />
                )}
              </FieldShell>
            )}
          </form.Field>
          <form.Field name="secretId" validators={{ onChange: checkSecret, onSubmit: checkSecret }}>
            {(field) => (
              <FieldShell
                id="registry-secret"
                label="Password"
                error={
                  (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                  serverErrors.secretId
                }
              >
                {(props) => (
                  <SecretSelect
                    label="registry password"
                    id={props.id}
                    invalid={props["aria-invalid"]}
                    describedBy={props["aria-describedby"]}
                    value={field.state.value}
                    onChange={(secretId) => {
                      setServerErrors({});
                      field.handleChange(secretId);
                    }}
                  />
                )}
              </FieldShell>
            )}
          </form.Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <form.Subscribe selector={(state) => state.isSubmitting}>
              {(isSubmitting) => (
                <Button type="submit" disabled={isSubmitting}>
                  {submitLabel}
                </Button>
              )}
            </form.Subscribe>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
