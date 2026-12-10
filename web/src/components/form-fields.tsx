import { type AnyFormApi, useStore } from "@tanstack/react-form";
import { type ChangeEvent, type ComponentProps, type ReactNode, useId } from "react";
import { FieldShell, visibleError } from "@/components/field-shell";
import { PasswordInput } from "@/components/password-input";
import { Input } from "@/components/ui/input";
import { NumberStepper } from "@/components/ui/number-field";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";

/** The parts of a TanStack field that a field component reads. */
export type BoundField<T> = {
  /** Field name; it is also the `name` attribute of the control. */
  name: string;
  /** Current value and validation meta of the field. */
  state: { value: T; meta: { errors: unknown[]; isBlurred: boolean } };
  /** Stores a new value and runs the change validators. */
  handleChange: (value: T) => void;
  /** Marks the field as blurred and runs the blur validators. */
  handleBlur: () => void;
  /** Form that owns the field; its submit attempts decide when the field error shows. */
  form: AnyFormApi;
};

/** Props that every field component has. */
export type FieldProps<T> = {
  /** TanStack field that holds the value; pass the `field` of a `<form.Field>` render function. */
  field: BoundField<T>;
  /** Visible label; it can hold inline elements such as a monospace name. */
  label: ReactNode;
  /** Persistent help text under the control. */
  hint?: ReactNode;
  /** True for a field that may stay empty: "(optional)" follows the label, and no `aria-required`. */
  optional?: boolean;
  /** Element id of the control; a generated id when omitted. */
  id?: string;
  /** Error that replaces the field's own error, for example a wizard step error. */
  error?: string;
  /** True for a compact control at the right of its label, in an inset group row. */
  inset?: boolean;
};

/** Native attributes that a text field passes to its control; the field sets the rest. */
type ControlAttributes<E extends "input" | "textarea"> = Omit<
  ComponentProps<E>,
  "id" | "name" | "value" | "onChange" | "onBlur" | "children"
>;

/**
 * Returns the error that a field shows: `explicit` when set, else the field's own error after it
 * lost focus once or after a submit attempt. It subscribes to the submit attempts, so a submit
 * shows the error of a field whose own state did not change.
 */
export function useFieldError<T>(field: BoundField<T>, explicit?: string): string | undefined {
  /** True after the first submit attempt of the form. */
  const submitted = useStore(field.form.store, (state) => state.submissionAttempts > 0);
  return explicit ?? visibleError(field.state.meta, submitted);
}

/**
 * Field shell around a control bound to a TanStack field: the id, the shown error, and the label.
 * The field components use it; a form uses it directly for a custom control.
 */
export function ControlField<T>({
  field,
  id,
  error,
  ...shell
}: FieldProps<T> & Pick<ComponentProps<typeof FieldShell>, "group" | "className" | "children">) {
  /** Id for a field without an explicit one. */
  const generatedId = useId();
  return <FieldShell {...shell} id={id ?? generatedId} error={useFieldError(field, error)} />;
}

/** Splits the props of a field component into the field props and the control attributes. */
function splitField<T, R extends object>(props: FieldProps<T> & R) {
  const { field, label, hint, optional, id, error, inset, ...rest } = props;
  return [{ field, label, hint, optional, id, error, inset }, rest] as const;
}

/** Value, change, and blur bindings of a text control, with `aria-required` unless it is optional. */
function bindText({ field, optional }: FieldProps<string>) {
  return {
    name: field.name,
    value: field.state.value,
    onBlur: field.handleBlur,
    onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      field.handleChange(event.target.value),
    "aria-required": !optional,
  };
}

/** Single-line text field bound to a TanStack field. */
export function TextField(props: FieldProps<string> & ControlAttributes<"input">) {
  const [shell, input] = splitField(props);
  return (
    <ControlField {...shell}>
      {(control) => <Input {...input} {...control} {...bindText(shell)} />}
    </ControlField>
  );
}

/** Multi-line text field bound to a TanStack field. */
export function TextareaField(props: FieldProps<string> & ControlAttributes<"textarea">) {
  const [shell, textarea] = splitField(props);
  return (
    <ControlField {...shell}>
      {(control) => <Textarea {...textarea} {...control} {...bindText(shell)} />}
    </ControlField>
  );
}

/** Password field with the show toggle, bound to a TanStack field. */
export function PasswordField(props: FieldProps<string> & ControlAttributes<"input">) {
  const [shell, input] = splitField(props);
  return (
    <ControlField {...shell}>
      {(control) => <PasswordInput {...input} {...control} {...bindText(shell)} />}
    </ControlField>
  );
}

/** Select field bound to a TanStack field; use `Combobox` for a list of more than 8 options. */
export function SelectField<T extends string>(
  props: FieldProps<T> & {
    /** Options in display order. */
    options: SegmentedOption<T>[];
    /** Extra classes on the trigger, for example its width. */
    className?: string;
  },
) {
  const [shell, { options, className }] = splitField(props);
  /** Field of the select. */
  const { field } = shell;
  return (
    <ControlField {...shell}>
      {(control) => (
        <Select
          name={field.name}
          value={field.state.value}
          onValueChange={(value) => field.handleChange(value as T)}
        >
          <SelectTrigger
            {...control}
            aria-required={!shell.optional}
            className={className}
            onBlur={field.handleBlur}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {options.map((option) => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </ControlField>
  );
}

/** Segmented control field bound to a TanStack field; the visible label names the radio group. */
export function SegmentedField<T extends string>(
  props: FieldProps<T> & {
    /** Options in display order. */
    options: SegmentedOption<T>[];
  },
) {
  const [shell, { options }] = splitField(props);
  return (
    <ControlField {...shell} group>
      {(control) => (
        <SegmentedControl
          {...control}
          options={options}
          value={shell.field.state.value}
          onValueChange={shell.field.handleChange}
        />
      )}
    </ControlField>
  );
}

/**
 * Number stepper field bound to a TanStack field that stores the number as text: empty text is an
 * empty stepper, and clearing the stepper stores empty text.
 */
export function StepperField(
  props: FieldProps<string> &
    Pick<
      ComponentProps<typeof NumberStepper>,
      "unit" | "min" | "max" | "step" | "largeStep" | "format" | "placeholder"
    >,
) {
  const [shell, stepper] = splitField(props);
  /** Text value of the field. */
  const text = shell.field.state.value;
  return (
    <ControlField {...shell}>
      {(control) => (
        <NumberStepper
          {...stepper}
          {...control}
          value={text.trim() === "" || !Number.isFinite(Number(text)) ? null : Number(text)}
          onBlur={shell.field.handleBlur}
          onValueChange={(next) => shell.field.handleChange(next === null ? "" : String(next))}
        />
      )}
    </ControlField>
  );
}

/** Switch row bound to a TanStack field: the label and hint at the left, the switch at the right. */
export function SwitchField(
  props: FieldProps<boolean> & {
    /** Test id of the switch. */
    "data-testid"?: string;
    /** Extra classes on the row, for example no padding outside an inset group. */
    className?: string;
  },
) {
  const [shell, { className, ...rest }] = splitField(props);
  return (
    <ControlField {...shell} inset className={className}>
      {(control) => (
        <Switch
          {...rest}
          {...control}
          name={shell.field.name}
          checked={shell.field.state.value}
          onCheckedChange={shell.field.handleChange}
        />
      )}
    </ControlField>
  );
}
