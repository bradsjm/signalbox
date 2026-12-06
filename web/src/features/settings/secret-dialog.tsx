import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import type { ZodType } from "zod";
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { PasswordInput } from "@/components/password-input";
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
  /** Field errors that the API returned for the last submit, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state with the name and value fields. */
  const form = useForm({
    defaultValues: { name: initialName, value: "" },
    onSubmit: async ({ value }) => {
      setServerErrors({});
      try {
        await onSubmit(value);
        onClose();
      } catch (error) {
        reportSubmitError(error, "Save", setServerErrors);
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
          {nameSchema ? (
            <form.Field
              name="name"
              validators={{ onChange: zodCheck(nameSchema), onSubmit: zodCheck(nameSchema) }}
            >
              {(field) => (
                <FieldShell
                  id="secret-name"
                  label="Name"
                  error={
                    (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                    serverErrors.name
                  }
                >
                  {(props) => (
                    <Input
                      {...props}
                      name="name"
                      autoCapitalize="none"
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
          ) : null}
          {valueSchema ? (
            <form.Field
              name="value"
              validators={{ onChange: zodCheck(valueSchema), onSubmit: zodCheck(valueSchema) }}
            >
              {(field) => (
                <FieldShell
                  id="secret-value"
                  label={valueLabel}
                  error={
                    (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                    serverErrors.value
                  }
                >
                  {(props) => (
                    <PasswordInput
                      {...props}
                      name="value"
                      autoComplete="off"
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
          ) : null}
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
