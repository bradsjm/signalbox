import { useForm } from "@tanstack/react-form";
import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { ApiError } from "@/api/errors";
import { getSetupStatus, useLogin, useSetup } from "@/api/gen/signalbox";
import { SetupBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { AuthCard } from "@/components/auth-card";
import { errorText, FieldShell } from "@/components/field-shell";
import { PasswordInput } from "@/components/password-input";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { zodCheck } from "@/lib/zod-check";

/** Message that a public URL with the wrong format shows. */
const URL_MESSAGE = "Enter a full URL that starts with http:// or https://.";

/** First-run setup route; it redirects to the login page once an admin exists. */
export const Route = createFileRoute("/setup")({
  /** Sends the visitor to `/login` when setup already completed. */
  beforeLoad: async () => {
    /** Current setup state from the API. */
    const status = await getSetupStatus();
    if (!status.required) {
      throw redirect({ to: "/login" });
    }
  },
  /** Renders the setup form. */
  component: SetupPage,
});

/** Setup page: creates the admin user, logs in with the same password, and opens the dashboard. */
function SetupPage() {
  /** Navigation function of the router. */
  const navigate = useNavigate();
  /** Mutation that creates the admin user. */
  const setup = useSetup();
  /** Mutation that starts the session after setup. */
  const login = useLogin();
  /** Field errors that the API returned for the last submit, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state with the three setup fields. */
  const form = useForm({
    defaultValues: { password: "", confirm: "", publicURL: window.location.origin },
    onSubmit: async ({ value }) => {
      setServerErrors({});
      try {
        await setup.mutateAsync({ data: { password: value.password, publicURL: value.publicURL } });
        await login.mutateAsync({ data: { password: value.password } });
        await navigate({ to: "/" });
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) {
          await navigate({ to: "/login" });
          return;
        }
        reportSubmitError(error, "Setup", setServerErrors);
      }
    },
  });

  return (
    <AuthCard title="Set up">
      <form noValidate className="grid gap-4" onSubmit={(event) => submitForm(event, form)}>
        <form.Field
          name="password"
          validators={{
            onChange: zodCheck(SetupBody.shape.password),
            onSubmit: zodCheck(SetupBody.shape.password),
          }}
        >
          {(field) => (
            <FieldShell
              id="setup-password"
              label="Admin password"
              hint="Minimum 12 characters."
              error={
                (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                serverErrors.password
              }
            >
              {(props) => (
                <PasswordInput
                  {...props}
                  name="password"
                  autoComplete="new-password"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(event) => {
                    setServerErrors({});
                    field.handleChange(event.target.value);
                  }}
                />
              )}
            </FieldShell>
          )}
        </form.Field>
        <form.Field
          name="confirm"
          validators={{
            onChangeListenTo: ["password"],
            onChange: ({ value, fieldApi }) =>
              value === fieldApi.form.getFieldValue("password")
                ? undefined
                : "Passwords do not match.",
            onSubmit: ({ value, fieldApi }) =>
              value === fieldApi.form.getFieldValue("password")
                ? undefined
                : "Passwords do not match.",
          }}
        >
          {(field) => (
            <FieldShell
              id="setup-confirm"
              label="Confirm password"
              error={field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined}
            >
              {(props) => (
                <PasswordInput
                  {...props}
                  name="confirm"
                  autoComplete="new-password"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(event) => field.handleChange(event.target.value)}
                />
              )}
            </FieldShell>
          )}
        </form.Field>
        <form.Field
          name="publicURL"
          validators={{
            onChange: zodCheck(SetupBody.shape.publicURL, URL_MESSAGE),
            onSubmit: zodCheck(SetupBody.shape.publicURL, URL_MESSAGE),
          }}
        >
          {(field) => (
            <FieldShell
              id="setup-public-url"
              label="Public URL"
              hint="Clients connect to this address. Changing it later updates the setup snippets."
              error={
                (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                serverErrors.publicURL
              }
            >
              {(props) => (
                <Input
                  {...props}
                  name="publicURL"
                  type="url"
                  autoComplete="url"
                  autoCapitalize="none"
                  spellCheck={false}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(event) => {
                    setServerErrors({});
                    field.handleChange(event.target.value);
                  }}
                />
              )}
            </FieldShell>
          )}
        </form.Field>
        <form.Subscribe selector={(state) => state.isSubmitting}>
          {(isSubmitting) => (
            <Button type="submit" disabled={isSubmitting}>
              Complete setup
            </Button>
          )}
        </form.Subscribe>
      </form>
    </AuthCard>
  );
}
