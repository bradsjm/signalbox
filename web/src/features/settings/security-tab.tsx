import { useForm } from "@tanstack/react-form";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import {
  type SettingsPatchClientAuthMode,
  useChangePassword,
  useGetSettings,
} from "@/api/gen/signalbox";
import { ChangePasswordBody } from "@/api/gen/signalbox.zod";
import { applyFieldErrors, reportSubmitError } from "@/api/submit-error";
import { FormActionBar } from "@/components/form-action-bar";
import { PasswordField, SegmentedField } from "@/components/form-fields";
import { LoadError } from "@/components/load-error";
import { FormRoot } from "@/components/submit-form";
import type { SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { zodCheck } from "@/lib/zod-check";
import { InsetBlock } from "./inset-rows";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/** Client authentication mode options for the segmented control. */
const AUTH_MODES: SegmentedOption<"token" | "none">[] = [
  { value: "token", label: "Bearer token" },
  { value: "none", label: "None" },
];

/** Client authentication form: one segmented control in an inset row, then the save bar. */
function AuthModeForm({ settings }: SettingsFormProps) {
  /** Save function of the settings update. */
  const { save } = useSaveSettings();
  /** Form state; the value starts from the saved mode. */
  const form = useForm({
    defaultValues: { clientAuthMode: settings.clientAuthMode as string },
    onSubmit: async ({ value }) => {
      /** Settings after the save, or undefined when it failed. */
      const saved = await save(
        { clientAuthMode: value.clientAuthMode as SettingsPatchClientAuthMode },
        form,
      );
      if (saved) {
        form.reset({ clientAuthMode: saved.clientAuthMode });
      }
    },
  });
  return (
    <FormRoot form={form} className="grid max-w-2xl gap-4">
      <div className="sb-inset-group">
        <form.Field name="clientAuthMode">
          {(field) => (
            <SegmentedField
              field={field}
              id="security-auth-mode"
              label="Client authentication"
              hint={
                field.state.value === "none"
                  ? "Any client that reaches /mcp gets the Default profile."
                  : "Every request to /mcp requires a valid client bearer token."
              }
              inset
              options={AUTH_MODES}
            />
          )}
        </form.Field>
      </div>
      <FormActionBar form={form} />
    </FormRoot>
  );
}

/** Change password form: current password, new password, and its confirmation. */
function PasswordForm() {
  /** Mutation that changes the admin password. */
  const change = useChangePassword();
  /** Form state with the three password fields. */
  const form = useForm({
    defaultValues: { currentPassword: "", newPassword: "", confirm: "" },
    onSubmit: async ({ value, formApi }) => {
      try {
        await change.mutateAsync({
          data: { currentPassword: value.currentPassword, newPassword: value.newPassword },
        });
        toast.success("Password changed. Other sessions are logged out.");
        formApi.reset();
      } catch (error) {
        if (error instanceof ApiError && error.status === 403) {
          applyFieldErrors(form, {
            currentPassword: "Wrong password. Enter your current password.",
          });
          return;
        }
        reportSubmitError(error, "Password change", form);
      }
    },
  });
  return (
    <FormRoot
      form={form}
      aria-labelledby="change-password-heading"
      className="grid max-w-2xl gap-2"
    >
      <h2 id="change-password-heading" className="sb-heading px-1">
        Change password
      </h2>
      <div className="sb-inset-group">
        <InsetBlock>
          <form.Field
            name="currentPassword"
            validators={{
              onChange: zodCheck(ChangePasswordBody.shape.currentPassword),
            }}
          >
            {(field) => (
              <PasswordField
                field={field}
                id="password-current"
                label="Current password"
                autoComplete="current-password"
              />
            )}
          </form.Field>
        </InsetBlock>
        <InsetBlock>
          <form.Field
            name="newPassword"
            validators={{
              onChange: zodCheck(ChangePasswordBody.shape.newPassword),
            }}
          >
            {(field) => (
              <PasswordField
                field={field}
                id="password-new"
                label="New password"
                hint="Minimum 12 characters."
                autoComplete="new-password"
              />
            )}
          </form.Field>
        </InsetBlock>
        <InsetBlock>
          <form.Field
            name="confirm"
            validators={{
              onChangeListenTo: ["newPassword"],
              onChange: ({ value, fieldApi }) =>
                value === fieldApi.form.getFieldValue("newPassword")
                  ? undefined
                  : "Passwords do not match.",
            }}
          >
            {(field) => (
              <PasswordField
                field={field}
                id="password-confirm"
                label="Confirm new password"
                autoComplete="new-password"
              />
            )}
          </form.Field>
        </InsetBlock>
      </div>
      <FormActionBar form={form} className="mt-2" submitLabel="Change password" />
    </FormRoot>
  );
}

/** Security tab: client authentication mode and the admin password form. */
export function SecurityTab() {
  /** Current settings. */
  const settings = useGetSettings();
  return (
    <div className="grid gap-8">
      {settings.data ? (
        <AuthModeForm settings={settings.data} />
      ) : settings.isError ? (
        <LoadError queries={[settings]} className="max-w-2xl" />
      ) : (
        <Skeleton className="h-32 max-w-2xl" />
      )}
      <PasswordForm />
    </div>
  );
}
