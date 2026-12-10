import { useForm } from "@tanstack/react-form";
import { type ChangeEvent, useState } from "react";
import type { ZodType } from "zod";
import { useListSecrets } from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import type { FieldControlProps } from "@/components/field-shell";
import { ControlField, TextField } from "@/components/form-fields";
import { PasswordInput } from "@/components/password-input";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Textarea } from "@/components/ui/textarea";
import { zodCheck } from "@/lib/zod-check";

/**
 * Masked, required input of a secret value that password managers neither save nor fill. A paste
 * with a line break, such as a PEM key, turns it into a visible monospace text area with the
 * pasted value, because a password input removes line breaks.
 */
export function SecretValueInput({
  onValueChange,
  ...props
}: FieldControlProps & {
  /** Secret value. */
  value: string;
  /** Receives the changed value. */
  onValueChange: (value: string) => void;
  /** Runs when the control loses the focus. */
  onBlur?: () => void;
}) {
  /** True after a multi-line paste. */
  const [multiline, setMultiline] = useState(false);
  /** Attributes of both controls; the data attributes keep common password managers away. */
  const control = {
    ...props,
    autoComplete: "off",
    "data-1p-ignore": true,
    "data-lpignore": "true",
    "data-bwignore": true,
    "aria-required": true,
    onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      onValueChange(event.target.value),
  };
  return multiline ? (
    <Textarea {...control} ref={focusOnMount} spellCheck={false} className="font-mono" />
  ) : (
    <PasswordInput
      {...control}
      onPaste={(event) => {
        /** Pasted text. */
        const text = event.clipboardData.getData("text");
        if (text.includes("\n")) {
          event.preventDefault();
          setMultiline(true);
          onValueChange(text);
        }
      }}
    />
  );
}

/** Moves the focus to the text area that replaces the input after a multi-line paste. */
function focusOnMount(element: HTMLTextAreaElement | null) {
  element?.focus();
}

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
  /** Initial name, for the rename dialog; the name field selects it when it takes the focus. */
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
 * updating a secret. The value input is masked, so a stored value is never shown, and a name that
 * another secret has fails before the request.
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
  /** Stored secrets, for the duplicate name check. */
  const secrets = useListSecrets();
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
            <form.Field
              name="name"
              validators={{
                onChange: ({ value }) =>
                  zodCheck(nameSchema)({ value }) ??
                  (value !== initialName && secrets.data?.some((secret) => secret.name === value)
                    ? "A secret with this name exists."
                    : undefined),
              }}
            >
              {(field) => (
                <TextField
                  field={field}
                  id="secret-name"
                  label="Name"
                  hint="For example GITHUB_TOKEN."
                  className="font-mono"
                  autoCapitalize="none"
                  spellCheck={false}
                  onFocus={initialName ? (event) => event.currentTarget.select() : undefined}
                />
              )}
            </form.Field>
          ) : null}
          {valueSchema ? (
            <form.Field name="value" validators={{ onChange: zodCheck(valueSchema) }}>
              {(field) => (
                <ControlField field={field} id="secret-value" label={valueLabel}>
                  {(control) => (
                    <SecretValueInput
                      {...control}
                      value={field.state.value}
                      onValueChange={field.handleChange}
                      onBlur={field.handleBlur}
                    />
                  )}
                </ControlField>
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
