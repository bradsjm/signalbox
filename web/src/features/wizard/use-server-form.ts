import { useForm } from "@tanstack/react-form";
import { useCallback, useState } from "react";
import type { ServerFormValues } from "./server-form";

/** Creates the TanStack Form instance that holds the wizard and Settings values. */
export function useServerForm(defaultValues: ServerFormValues) {
  return useForm({ defaultValues });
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

/** Props that every field group of the server form receives. */
export type FieldGroupProps = {
  /** Form instance with the values. */
  form: ServerForm;
  /** Current messages by field name. */
  errors: FieldErrors;
  /** Clears the messages of a field when the user edits it. */
  clear: (name: string) => void;
};
