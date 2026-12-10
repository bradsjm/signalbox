import type { ComponentProps } from "react";
import { FieldShell } from "@/components/field-shell";
import { Input } from "@/components/ui/input";
import { NumberStepper } from "@/components/ui/number-field";
import { Textarea } from "@/components/ui/textarea";
import type { FieldGroupProps } from "./use-server-form";

/** Names of the string fields that `TextField` edits. */
export type TextFieldName =
  | "slug"
  | "displayName"
  | "description"
  | "spec.container.image"
  | "spec.container.port"
  | "spec.container.path"
  | "spec.package.name"
  | "spec.package.version"
  | "spec.remote.url"
  | "spec.remote.auth.clientId"
  | "spec.runtime.user";

/** Names of the number fields that `StepperField` edits; the form keeps them as text. */
export type StepperFieldName = "callTimeoutSec" | "spec.runtime.cpus" | "spec.runtime.memoryMiB";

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

/** Props of `StepperField`. */
type StepperFieldProps = FieldGroupProps & {
  /** Name of the number field in the form values. */
  name: StepperFieldName;
  /** Visible label. */
  label: string;
  /** Persistent help text under the control. */
  hint?: string;
  /** Unit shown inside the field, for example `s` or `MiB`. */
  unit: string;
  /** Smallest value that the buttons and the arrow keys reach. */
  min: number;
  /** Largest value that the buttons and the arrow keys reach. */
  max: number;
  /** Amount of one button press or arrow key. */
  step: number;
};

/**
 * Labeled number stepper of the server form. The form keeps the value as text, so an empty field
 * stays empty (for example a call timeout that uses the default) and validation reads the text.
 */
export function StepperField({
  form,
  errors,
  clear,
  name,
  label,
  hint,
  unit,
  min,
  max,
  step,
}: StepperFieldProps) {
  return (
    <form.Field name={name}>
      {(field) => {
        /** Stored text of the field. */
        const text = field.state.value as string;
        /** Number of the text, or null for an empty or non-numeric text. */
        const number = text.trim() === "" || Number.isNaN(Number(text)) ? null : Number(text);
        return (
          <FieldShell id={fieldId(name)} label={label} hint={hint} error={errors[name]}>
            {(props) => (
              <NumberStepper
                {...props}
                name={name}
                unit={unit}
                min={min}
                max={max}
                step={step}
                format={{ useGrouping: false, maximumFractionDigits: 2 }}
                value={number}
                onValueChange={(next) => {
                  clear(name);
                  field.handleChange(next === null ? "" : String(next));
                }}
                className="justify-self-start"
              />
            )}
          </FieldShell>
        );
      }}
    </form.Field>
  );
}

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
