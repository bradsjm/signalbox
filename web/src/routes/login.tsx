import { useForm } from "@tanstack/react-form";
import { createFileRoute, redirect, useRouter } from "@tanstack/react-router";
import { ApiError } from "@/api/errors";
import { getSetupStatus, useLogin } from "@/api/gen/signalbox";
import { LoginBody } from "@/api/gen/signalbox.zod";
import { applyFieldErrors, reportSubmitError } from "@/api/submit-error";
import { AuthCard } from "@/components/auth-card";
import { PasswordField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { AdminUsername } from "@/features/settings/security-tab";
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
  /** Form state with the password field. */
  const form = useForm({
    defaultValues: { password: "" },
    onSubmit: async ({ value }) => {
      try {
        await login.mutateAsync({ data: { password: value.password } });
        router.history.push(safeRedirect(search.redirect) ?? "/");
      } catch (error) {
        if (error instanceof ApiError && error.status === 401) {
          applyFieldErrors(form, { password: "Wrong password." });
          return;
        }
        reportSubmitError(error, "Login", form);
      }
    },
  });

  return (
    <AuthCard title="Log in">
      <FormRoot form={form} className="grid gap-4">
        <AdminUsername />
        <form.Field
          name="password"
          validators={{
            onSubmit: zodCheck(LoginBody.shape.password),
          }}
        >
          {(field) => (
            <PasswordField
              field={field}
              id="login-password"
              label="Password"
              autoComplete="current-password"
              required
            />
          )}
        </form.Field>
        <SubmitButton form={form}>Log in</SubmitButton>
      </FormRoot>
    </AuthCard>
  );
}
