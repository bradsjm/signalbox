import { useForm } from "@tanstack/react-form";
import { createFileRoute, redirect, useNavigate } from "@tanstack/react-router";
import { ApiError } from "@/api/errors";
import { getSetupStatus, useLogin, useSetup } from "@/api/gen/signalbox";
import { SetupBody, setupBodyPasswordMin } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { AuthCard } from "@/components/auth-card";
import { PasswordField, TextField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { AdminUsername, passwordHint } from "@/features/settings/security-tab";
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
  /** Form state with the three setup fields. */
  const form = useForm({
    defaultValues: { password: "", confirm: "", publicURL: window.location.origin },
    onSubmit: async ({ value }) => {
      try {
        await setup.mutateAsync({ data: { password: value.password, publicURL: value.publicURL } });
        await login.mutateAsync({ data: { password: value.password } });
        await navigate({ to: "/" });
      } catch (error) {
        if (error instanceof ApiError && error.status === 409) {
          await navigate({ to: "/login" });
          return;
        }
        reportSubmitError(error, "Setup", form);
      }
    },
  });

  return (
    <AuthCard title="Set up">
      <FormRoot form={form} className="grid gap-4">
        <AdminUsername />
        <form.Field
          name="password"
          validators={{
            onChange: zodCheck(SetupBody.shape.password),
          }}
        >
          {(field) => (
            <PasswordField
              field={field}
              id="setup-password"
              label="Admin password"
              hint={passwordHint(field.state.value, setupBodyPasswordMin)}
              autoComplete="new-password"
              required
            />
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
          }}
        >
          {(field) => (
            <PasswordField
              field={field}
              id="setup-confirm"
              label="Confirm password"
              autoComplete="new-password"
              required
            />
          )}
        </form.Field>
        <form.Field
          name="publicURL"
          validators={{
            onChange: zodCheck(SetupBody.shape.publicURL, URL_MESSAGE),
          }}
        >
          {(field) => (
            <TextField
              field={field}
              id="setup-public-url"
              label="Public URL"
              hint="Clients connect to this address. Changing it later updates the setup snippets."
              type="url"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
          )}
        </form.Field>
        <SubmitButton form={form}>Complete setup</SubmitButton>
      </FormRoot>
    </AuthCard>
  );
}
