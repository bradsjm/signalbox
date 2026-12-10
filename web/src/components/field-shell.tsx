import type { ReactNode } from "react";
import { Label } from "@/components/ui/label";

/** Attributes that a control needs to link to its label, hint, and error text. */
export type FieldControlProps = {
  /** Element id that the label points to. */
  id: string;
  /** Ids of the hint and error elements. */
  "aria-describedby": string;
  /** True while the field shows an error. */
  "aria-invalid": boolean;
};

/** Props of `FieldShell`. */
type FieldShellProps = {
  /** Element id of the control; the hint and error ids derive from it. */
  id: string;
  /** Visible label text. */
  label: string;
  /** Persistent help text under the control; inline elements such as monospace names are allowed. */
  hint?: ReactNode;
  /** Error text, empty or undefined when the field is valid. */
  error?: string | undefined;
  /** Renders the control with the linking attributes. */
  children: (props: FieldControlProps) => ReactNode;
};

/** Turns the error values of a TanStack Form field into one message, or undefined without errors. */
export function errorText(errors: unknown[]): string | undefined {
  /** First error value of the field. */
  const first = errors[0];
  if (typeof first === "string") {
    return first;
  }
  if (typeof first === "object" && first !== null && "message" in first) {
    return String((first as { message: unknown }).message);
  }
  return undefined;
}

/** Labeled form field: the Label strong label above the control, then the hint, then the error text. */
export function FieldShell({ id, label, hint, error, children }: FieldShellProps) {
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id} className="text-xs">
        {label}
      </Label>
      {children({
        id,
        "aria-describedby": `${id}-hint ${id}-error`,
        "aria-invalid": Boolean(error),
      })}
      <p id={`${id}-hint`} className="text-xs text-muted-foreground empty:hidden">
        {hint}
      </p>
      <p id={`${id}-error`} aria-live="polite" className="text-xs text-destructive empty:hidden">
        {error}
      </p>
    </div>
  );
}
