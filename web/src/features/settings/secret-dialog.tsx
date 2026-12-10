import { useForm } from "@tanstack/react-form";
import type { ZodType } from "zod";
import { reportSubmitError } from "@/api/submit-error";
import { PasswordField, TextField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { zodCheck } from "@/lib/zod-check";

/** Values of the secret dialog form; a dialog uses only the fields it shows. */
export type SecretValues = {
  /** Secret name. */
  name: string;
  /** Secret value; it never leaves the form except in the submit request. */
  value: string;
};

/** Props of `SecretDialog`. */
type SecretDialogProps = {
  /** Dialog title. */
  title: string;
  /** Label of the submit button. */
  submitLabel: string;
  /** Initial name, for the rename dialog. */
  initialName?: string;
  /** Schema of the name field; omit it when the dialog has no name field. */
  nameSchema?: ZodType;
  /** Schema of the value field; omit it when the dialog has no value field. */
  valueSchema?: ZodType;
  /** Label of the value field. */
  valueLabel?: string;
  /** Sends the values; it rejects with the API error when the request fails. */
  onSubmit: (values: SecretValues) => Promise<void>;
  /** Closes the dialog. */
  onClose: () => void;
};

/**
 * Dialog with an optional name field and an optional value field for creating, renaming, and
 * updating a secret. The value input is a password input, so a stored value is never shown.
 */
export function SecretDialog({
  title,
  submitLabel,
  initialName = "",
  nameSchema,
  valueSchema,
  valueLabel = "Value",
  onSubmit,
  onClose,
}: SecretDialogProps) {
  /** Form state with the name and value fields. */
  const form = useForm({
    defaultValues: { name: initialName, value: "" },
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
          {nameSchema ? (
            <form.Field name="name" validators={{ onChange: zodCheck(nameSchema) }}>
              {(field) => (
                <TextField
                  field={field}
                  id="secret-name"
                  label="Name"
                  autoCapitalize="none"
                  spellCheck={false}
                />
              )}
            </form.Field>
          ) : null}
          {valueSchema ? (
            <form.Field name="value" validators={{ onChange: zodCheck(valueSchema) }}>
              {(field) => (
                <PasswordField
                  field={field}
                  id="secret-value"
                  label={valueLabel}
                  autoComplete="off"
                />
              )}
            </form.Field>
          ) : null}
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
