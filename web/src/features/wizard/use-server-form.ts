import { useForm } from "@tanstack/react-form";
import { useCallback, useState } from "react";
import type { ServerFormValues } from "./server-form";

/**
 * Creates the TanStack Form instance that holds the wizard and Settings values. `onSubmit` runs on
 * a submit; `restart` is true when the submit came from "Save and restart".
 */
export function useServerForm(
  defaultValues: ServerFormValues,
  onSubmit?: (values: ServerFormValues, restart: boolean) => Promise<void>,
) {
  return useForm({
    defaultValues,
    onSubmitMeta: { restart: false },
    onSubmit: ({ value, meta }) => onSubmit?.(value, meta.restart),
  });
}

/** Form instance of the server form; the field components receive it as a prop. */
export type ServerForm = ReturnType<typeof useServerForm>;

/** Messages of the invalid fields by field name; step validation and the API fill it. */
export type FieldErrors = Record<string, string>;

/** Error state of the server form with a function that clears the errors of one field or list. */
export function useFieldErrors(): {
  /** Current messages by field name. */
  errors: FieldErrors;
  /** Replaces all messages. */
  setErrors: (errors: FieldErrors) => void;
  /** Removes the message of a field and of every field below it, for example `spec.env` and `spec.env[0].name`. */
  clear: (name: string) => void;
} {
  /** Current messages by field name. */
  const [errors, setErrors] = useState<FieldErrors>({});
  /** Removes the message of a field and of every field below it. */
  const clear = useCallback((name: string) => {
    setErrors((current) =>
      Object.fromEntries(
        Object.entries(current).filter(
          ([key]) => key !== name && !key.startsWith(`${name}.`) && !key.startsWith(`${name}[`),
        ),
      ),
    );
  }, []);
  return { errors, setErrors, clear };
}

/**
 * Moves focus to the first control with `aria-invalid` inside `scope` after the errors render.
 * Two animation frames pass first, so a step change and an opened section are in the DOM.
 */
export function focusFirstInvalid(scope: string): void {
  requestAnimationFrame(() =>
    requestAnimationFrame(() =>
      document.querySelector<HTMLElement>(`${scope} [aria-invalid="true"]`)?.focus(),
    ),
  );
}

/** Props that every field group of the server form receives. */
export type FieldGroupProps = {
  /** Form instance with the values. */
  form: ServerForm;
  /** Current messages by field name. */
  errors: FieldErrors;
  /** Clears the messages of a field when the user edits it. */
  clear: (name: string) => void;
};
