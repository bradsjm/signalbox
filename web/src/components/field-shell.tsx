import type { ReactNode } from "react";
import { Label } from "@/components/ui/label";
import { cn } from "@/lib/utils";

/** Attributes that a control needs to link to its label, hint, and error text. */
export type FieldControlProps = {
  /** Element id that the label points to. */
  id: string;
  /** Ids of the hint and error elements. */
  "aria-describedby": string;
  /** True while the field shows an error. */
  "aria-invalid": boolean;
  /** Id of the label in group mode, where the control is a group that a label cannot target. */
  "aria-labelledby"?: string;
};

/** Props of `FieldShell` and `InsetField`. */
type FieldShellProps = {
  /** Element id of the control; the label, hint, and error ids derive from it. */
  id: string;
  /** Visible label; it can hold inline elements such as a monospace name. */
  label: ReactNode;
  /** Persistent help text; inline elements such as monospace names are allowed. */
  hint?: ReactNode;
  /** Error text, empty or undefined when the field is valid. */
  error?: string | undefined;
  /** True for a field that may stay empty; the label then ends with "(optional)" in Ink 3. */
  optional?: boolean;
  /** True for a group control, such as a segmented control: the label has an id and no `for`. */
  group?: boolean;
  /** True for a compact control at the right of its label and hint, in an inset group row. */
  inset?: boolean;
  /** Extra classes on the outer element. */
  className?: string;
  /** Renders the control with the linking attributes. */
  children: (props: FieldControlProps) => ReactNode;
};

/** Turns the error values of a TanStack Form field into one message, or undefined without errors. */
export function errorText(errors: unknown[]): string | undefined {
  /** First error value of the field; every validator in the app returns a string. */
  const first = errors[0];
  return typeof first === "string" ? first : undefined;
}

/**
 * Returns the error that a field shows: none while the admin types into a field for the first
 * time, then its current error after the field lost focus once or after a submit attempt.
 */
export function visibleError(meta: { errors: unknown[]; isBlurred: boolean }, submitted: boolean) {
  return meta.isBlurred || submitted ? errorText(meta.errors) : undefined;
}

/** Hint line and error line of a field; the error line stays mounted as a polite live region. */
function FieldMessages({ id, hint, error }: Pick<FieldShellProps, "id" | "hint" | "error">) {
  return (
    <>
      <p id={`${id}-hint`} className="text-xs text-muted-foreground empty:hidden">
        {hint}
      </p>
      <p id={`${id}-error`} aria-live="polite" className="text-xs text-destructive empty:hidden">
        {error}
      </p>
    </>
  );
}

/**
 * Labeled form field: the Label strong label above the control, then the hint and the error. With
 * `inset`, it is a settings row for a compact control: the label and hint on the left and the
 * control on the right, which wraps under the label on a narrow screen. Use the default layout in
 * an `InsetBlock` for a wide input, such as a URL or a list. Side by side in a grid, the inputs
 * of fields with and without a hint line up.
 */
export function FieldShell(props: FieldShellProps) {
  const { id, label, hint, error, optional, group, inset, className, children } = props;
  /** Label of the field, with the optional cue. */
  const labelElement = (
    <Label
      htmlFor={group ? undefined : id}
      id={group ? `${id}-label` : undefined}
      className={inset ? undefined : "text-xs"}
    >
      {label}{" "}
      {optional ? <span className="font-normal text-muted-foreground">(optional)</span> : null}
    </Label>
  );
  /** Control with the attributes that link it to the label, hint, and error. */
  const control = children({
    id,
    "aria-describedby": `${id}-hint ${id}-error`,
    "aria-invalid": Boolean(error),
    "aria-labelledby": group ? `${id}-label` : undefined,
  });
  return inset ? (
    <div
      className={cn(
        "sb-inset-row flex min-h-11 flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3",
        className,
      )}
    >
      <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
        {labelElement}
        <FieldMessages id={id} hint={hint} error={error} />
      </div>
      <div className="shrink-0">{control}</div>
    </div>
  ) : (
    // content-start keeps the rows at their own height when a grid row stretches the field to a
    // taller neighbor, so side-by-side inputs line up.
    <div className={cn("grid content-start gap-1.5", className)}>
      {labelElement}
      {control}
      <FieldMessages id={id} hint={hint} error={error} />
    </div>
  );
}

/** Settings row for a compact control, for example a switch or a stepper: `FieldShell` inset. */
export function InsetField(props: Omit<FieldShellProps, "inset">) {
  return <FieldShell {...props} inset />;
}

/** Group of related controls: a fieldset with its legend, the controls, then the hint and error. */
export function FieldGroup({
  id,
  label,
  hint,
  error,
  className,
  children,
}: Pick<FieldShellProps, "id" | "label" | "hint" | "error" | "className"> & {
  /** Controls of the group, for example the rows of a list editor. */
  children: ReactNode;
}) {
  return (
    <fieldset aria-describedby={`${id}-hint ${id}-error`} className={cn("grid gap-2", className)}>
      <legend className="text-sm font-medium">{label}</legend>
      {children}
      <FieldMessages id={id} hint={hint} error={error} />
    </fieldset>
  );
}
