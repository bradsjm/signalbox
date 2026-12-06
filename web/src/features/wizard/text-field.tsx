import type { ComponentProps } from "react";
import { FieldShell } from "@/components/field-shell";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import type { FieldGroupProps } from "./use-server-form";

/** Names of the string fields that `TextField` edits. */
export type TextFieldName =
  | "slug"
  | "displayName"
  | "description"
  | "callTimeoutSec"
  | "spec.container.image"
  | "spec.container.port"
  | "spec.container.path"
  | "spec.package.name"
  | "spec.package.version"
  | "spec.remote.url"
  | "spec.runtime.cpus"
  | "spec.runtime.memoryMiB"
  | "spec.runtime.user";

/** Returns the element id of a field: the field name with every run of other characters as `-`. */
export function fieldId(name: string): string {
  return `f-${name.replace(/[^a-zA-Z0-9]+/g, "-")}`;
}

/** Props of `TextField`. */
type TextFieldProps = FieldGroupProps & {
  /** Name of the string field in the form values. */
  name: TextFieldName;
  /** Visible label. */
  label: string;
  /** Persistent help text under the control. */
  hint?: string;
  /** Renders a multi-line text area instead of a single-line input. */
  multiline?: boolean;
  /** Extra attributes for the input, for example `inputMode` or `min`. */
  inputProps?: Omit<ComponentProps<typeof Input>, "value" | "onChange" | "id" | "name">;
  /** Shows the value without a way to edit it. */
  readOnly?: boolean;
  /** Called after the user edits the value; the slug field uses it to stop generating. */
  onEdit?: () => void;
};

/** Labeled text field of the server form with its error message from `errors`. */
export function TextField({
  form,
  errors,
  clear,
  name,
  label,
  hint,
  multiline,
  inputProps,
  readOnly,
  onEdit,
}: TextFieldProps) {
  return (
    <form.Field name={name}>
      {(field) => (
        <FieldShell id={fieldId(name)} label={label} hint={hint} error={errors[name]}>
          {(props) =>
            multiline ? (
              <Textarea
                {...props}
                name={name}
                rows={3}
                value={field.state.value as string}
                readOnly={readOnly}
                onBlur={field.handleBlur}
                onChange={(event) => {
                  clear(name);
                  onEdit?.();
                  field.handleChange(event.target.value);
                }}
              />
            ) : (
              <Input
                {...props}
                {...inputProps}
                name={name}
                value={field.state.value as string}
                readOnly={readOnly}
                onBlur={field.handleBlur}
                onChange={(event) => {
                  clear(name);
                  onEdit?.();
                  field.handleChange(event.target.value);
                }}
              />
            )
          }
        </FieldShell>
      )}
    </form.Field>
  );
}
