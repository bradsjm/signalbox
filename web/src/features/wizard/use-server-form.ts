import { getBy, useForm, useStore } from "@tanstack/react-form";
import { type RefObject, useState } from "react";
import { focusFirstInvalid } from "@/components/submit-form";
import { formFieldName, type ServerFormValues } from "./server-form";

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

/** Field messages of a failed request, with the form values that the request sent. */
export type ApiErrors = {
  /** Messages by form field name. */
  errors: FieldErrors;
  /** Form values at the time of the request. */
  values: ServerFormValues;
};

/**
 * Returns the messages that the server form shows. A validation message from `found` shows when
 * its key is at or below a shown key, for example `spec.env[0].name` below `spec.env`. An API
 * message shows while the value at its key is still the value that the request sent.
 */
export function shownErrors(
  found: FieldErrors,
  shown: readonly string[],
  values: ServerFormValues,
  api?: ApiErrors,
): FieldErrors {
  /** Messages under construction; a validation message wins over an API message. */
  const errors: FieldErrors = {};
  for (const [key, message] of Object.entries(found)) {
    if (
      shown.some((name) => key === name || key.startsWith(`${name}.`) || key.startsWith(`${name}[`))
    ) {
      errors[key] = message;
    }
  }
  for (const [key, message] of Object.entries(api?.errors ?? {})) {
    if (getBy(values, key) === getBy(api?.values, key)) {
      errors[key] ??= message;
    }
  }
  return errors;
}

/**
 * Error state of the server form. It derives the messages on each render: the `validate` messages
 * of the fields that lost focus once and of the keys that Next or Save revealed, and the API
 * messages whose value did not change. So a fixed field clears at once, and an invalid one keeps
 * its message while the user edits it. List rows never blur, so their messages show after Next.
 * Next, Save, and an API problem focus the first invalid control inside `scope`.
 */
export function useStepErrors(
  form: ServerForm,
  validate: (values: ServerFormValues) => FieldErrors,
  scope: RefObject<HTMLElement | null>,
) {
  /** Values and field meta; every change derives the messages again. */
  const { values, fieldMeta } = useStore(form.store, (state) => state);
  /** Keys that Next or Save revealed. */
  const [revealed, setRevealed] = useState<string[]>([]);
  /** Field messages of the last failed request. */
  const [api, setApi] = useState<ApiErrors>();
  /** Names of the fields that lost focus once. */
  const blurred = Object.entries(fieldMeta).flatMap(([name, meta]) =>
    meta?.isBlurred ? [name] : [],
  );
  return {
    /** Current form values; the hook re-renders its component on every change. */
    values,
    /** Messages to show by field name. */
    errors: shownErrors(validate(values), [...revealed, ...blurred], values, api),
    /** Shows every current message of `validate`, for Next and Save; returns true without one. */
    reveal: () => {
      /** Keys of the messages of the current values. */
      const found = Object.keys(validate(form.state.values));
      setRevealed((keys) => [...keys, ...found]);
      if (found.length > 0) {
        focusFirstInvalid(scope.current ?? document);
      }
      return found.length === 0;
    },
    /** Shows the field errors of an API problem, keyed by API location. */
    showApiErrors: (errors: FieldErrors) => {
      setApi({
        errors: Object.fromEntries(
          Object.entries(errors).map(([key, message]) => [formFieldName(key), message]),
        ),
        values: form.state.values,
      });
      focusFirstInvalid(scope.current ?? document);
    },
  };
}

/** Props that every field group of the server form receives. */
export type FieldGroupProps = {
  /** Form instance with the values. */
  form: ServerForm;
  /** Messages to show by field name. */
  errors: FieldErrors;
};
