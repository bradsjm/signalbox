import type { FormEvent } from "react";

/**
 * Submits a TanStack Form from a form event: it stops the browser submit, runs the form, and
 * moves focus to the first invalid control when the submit fails validation.
 */
export function submitForm(
  event: FormEvent<HTMLFormElement>,
  form: { handleSubmit: () => Promise<void> },
): void {
  event.preventDefault();
  event.stopPropagation();
  /** Form element that holds the controls to search for an invalid one. */
  const element = event.currentTarget;
  void form.handleSubmit().then(() => {
    requestAnimationFrame(() => {
      element.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus();
    });
  });
}
