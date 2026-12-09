import { useForm } from "@tanstack/react-form";
import { createFileRoute, redirect, useRouter } from "@tanstack/react-router";
import { useState } from "react";
import { ApiError } from "@/api/errors";
import { getSetupStatus, useLogin } from "@/api/gen/signalbox";
import { LoginBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { AuthCard } from "@/components/auth-card";
import { errorText, FieldShell } from "@/components/field-shell";
import { PasswordInput } from "@/components/password-input";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { safeRedirect } from "@/lib/redirect";
import { zodCheck } from "@/lib/zod-check";
import { optional, text } from "@/routes/-search";

/** Login route; it redirects to the setup page while no admin exists. */
export const Route = createFileRoute("/login")({
  /** Search parameter `redirect` holds the path to open after login. */
  validateSearch: (search: Record<string, unknown>) =>
    optional({ redirect: text(search.redirect) }),
  /** Sends the visitor to `/setup` while first-run setup is open. */
  beforeLoad: async () => {
    /** Current setup state from the API. */
    const status = await getSetupStatus();
    if (status.required) {
      throw redirect({ to: "/setup" });
    }
  },
  /** Renders the login form. */
  component: LoginPage,
});

/** Login page: one password field; a wrong password shows an error under the field. */
function LoginPage() {
  /** Router that opens the target path after login. */
  const router = useRouter();
  /** Search parameters of the page. */
  const search = Route.useSearch();
  /** Mutation that starts the session. */
  const login = useLogin();
  /** Error text that the last submit returned for the password field. */
  const [wrongPassword, setWrongPassword] = useState("");
  /** Form state with the password field. */
  const form = useForm({
    defaultValues: { password: "" },
    onSubmit: async ({ value }) => {
      setWrongPassword("");
      try {
        await login.mutateAsync({ data: { password: value.password } });
        router.history.push(safeRedirect(search.redirect) ?? "/");
      } catch (error) {
        if (error instanceof ApiError && error.status === 401) {
          setWrongPassword("Wrong password.");
          return;
        }
        reportSubmitError(error, "Login", () => undefined, []);
      }
    },
  });

  return (
    <AuthCard title="Log in">
      <form noValidate className="grid gap-4" onSubmit={(event) => submitForm(event, form)}>
        <form.Field
          name="password"
          validators={{
            onSubmit: zodCheck(LoginBody.shape.password),
          }}
        >
          {(field) => (
            <FieldShell
              id="login-password"
              label="Password"
              error={
                (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                (wrongPassword || undefined)
              }
            >
              {(props) => (
                <PasswordInput
                  {...props}
                  name="password"
                  autoComplete="current-password"
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  onChange={(event) => {
                    setWrongPassword("");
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
              Log in
            </Button>
          )}
        </form.Subscribe>
      </form>
    </AuthCard>
  );
}
