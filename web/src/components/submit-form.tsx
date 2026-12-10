import { type AnyFormApi, useStore } from "@tanstack/react-form";
import type { ComponentProps } from "react";
import { Button } from "@/components/ui/button";

/**
 * Moves focus to the first control with `aria-invalid` inside `scope` after the errors render. Two
 * animation frames pass first, so a step change and an opened section are in the DOM.
 */
export function focusFirstInvalid(scope: ParentNode): void {
  requestAnimationFrame(() =>
    requestAnimationFrame(() => scope.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()),
  );
}

/**
 * Submits a TanStack form. It first clears the server errors and validates every field, so a field
 * that the admin never edited shows its error on the first attempt, and a resubmit without edits
 * asks the server again. Then the form runs its submit.
 */
export async function submitFormApi(form: AnyFormApi): Promise<void> {
  for (const info of Object.values(form.fieldInfo)) {
    info?.instance?.setMeta((meta) => ({
      ...meta,
      errorMap: { ...meta.errorMap, onSubmit: undefined },
    }));
  }
  await form.validateAllFields("submit");
  await form.handleSubmit();
}

/** Props of `FormRoot`. */
type FormRootProps = Omit<ComponentProps<"form">, "onSubmit" | "noValidate"> & {
  /** TanStack form that the submit runs. */
  form: AnyFormApi;
};

/**
 * Form element of a TanStack form: browser validation is off, and a submit runs `submitFormApi`,
 * then moves focus to the first invalid control.
 */
export function FormRoot({ form, ...props }: FormRootProps) {
  return (
    <form
      {...props}
      noValidate
      onSubmit={(event) => {
        event.preventDefault();
        event.stopPropagation();
        /** Form element that holds the controls to search for an invalid one. */
        const element = event.currentTarget;
        void submitFormApi(form).then(() => focusFirstInvalid(element));
      }}
    />
  );
}

/** Submit button of a TanStack form: it is busy while the form submits and keeps the focus. */
export function SubmitButton({
  form,
  ...props
}: Omit<ComponentProps<typeof Button>, "form" | "type" | "busy"> & {
  /** Form whose submit state the button shows. */
  form: AnyFormApi;
}) {
  /** True while the submit runs. */
  const busy = useStore(form.store, (state) => state.isSubmitting);
  return <Button {...props} type="submit" busy={busy} />;
}
