import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import { toast } from "sonner";
import { ApiError } from "@/api/errors";
import {
  type SettingsPatchClientAuthMode,
  useChangePassword,
  useGetSettings,
} from "@/api/gen/signalbox";
import { ChangePasswordBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { PasswordInput } from "@/components/password-input";
import { submitForm } from "@/components/submit-form";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { zodCheck } from "@/lib/zod-check";
import { InsetBlock, InsetField } from "./inset-rows";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/** Client authentication mode options for the segmented control. */
const AUTH_MODES: SegmentedOption<"token" | "none">[] = [
  { value: "token", label: "Bearer token" },
  { value: "none", label: "None" },
];

/** Client authentication form: one segmented control in an inset row, then the save bar. */
function AuthModeForm({ settings }: SettingsFormProps) {
  /** Save function and pending state of the settings update. */
  const { save, saving } = useSaveSettings();
  /** Form state; the value starts from the saved mode. */
  const form = useForm({
    defaultValues: { clientAuthMode: settings.clientAuthMode as string },
    onSubmit: async ({ value }) => {
      await save(
        { clientAuthMode: value.clientAuthMode as SettingsPatchClientAuthMode },
        () => undefined,
      );
    },
  });
  return (
    <form noValidate className="grid max-w-2xl gap-4" onSubmit={(event) => submitForm(event, form)}>
      <div className="sb-inset-group">
        <form.Field name="clientAuthMode">
          {(field) => (
            <InsetField
              id="security-auth-mode"
              label="Client authentication"
              hint={
                field.state.value === "none"
                  ? "Any client that reaches /mcp gets the Default profile."
                  : "Every request to /mcp requires a valid client bearer token."
              }
            >
              {(props) => (
                <SegmentedControl
                  id={props.id}
                  aria-label="Client authentication"
                  aria-describedby={props["aria-describedby"]}
                  aria-invalid={props["aria-invalid"]}
                  options={AUTH_MODES}
                  value={field.state.value as "token" | "none"}
                  onValueChange={field.handleChange}
                />
              )}
            </InsetField>
          )}
        </form.Field>
      </div>
      <form.Subscribe selector={(state) => !state.isDefaultValue}>
        {(dirty) => <FormActionBar dirty={dirty} saving={saving} onCancel={() => form.reset()} />}
      </form.Subscribe>
    </form>
  );
}

/** Change password form: current password, new password, and its confirmation. */
function PasswordForm() {
  /** Mutation that changes the admin password. */
  const change = useChangePassword();
  /** Field errors that the API returned for the last submit, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state with the three password fields. */
  const form = useForm({
    defaultValues: { currentPassword: "", newPassword: "", confirm: "" },
    onSubmit: async ({ value, formApi }) => {
      setServerErrors({});
      try {
        await change.mutateAsync({
          data: { currentPassword: value.currentPassword, newPassword: value.newPassword },
        });
        toast.success("Password changed. Other sessions are logged out.");
        formApi.reset();
      } catch (error) {
        if (error instanceof ApiError && error.status === 403) {
          setServerErrors({ currentPassword: "Wrong password. Enter your current password." });
          return;
        }
        reportSubmitError(error, "Password change", setServerErrors);
      }
    },
  });
  return (
    <form
      noValidate
      aria-labelledby="change-password-heading"
      className="grid max-w-2xl gap-2"
      onSubmit={(event) => submitForm(event, form)}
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
              onSubmit: zodCheck(ChangePasswordBody.shape.currentPassword),
            }}
          >
            {(field) => (
              <FieldShell
                id="password-current"
                label="Current password"
                error={
                  (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                  serverErrors.currentPassword
                }
              >
                {(props) => (
                  <PasswordInput
                    {...props}
                    name="currentPassword"
                    autoComplete="current-password"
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
        </InsetBlock>
        <InsetBlock>
          <form.Field
            name="newPassword"
            validators={{
              onChange: zodCheck(ChangePasswordBody.shape.newPassword),
              onSubmit: zodCheck(ChangePasswordBody.shape.newPassword),
            }}
          >
            {(field) => (
              <FieldShell
                id="password-new"
                label="New password"
                hint="Minimum 12 characters."
                error={
                  (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                  serverErrors.newPassword
                }
              >
                {(props) => (
                  <PasswordInput
                    {...props}
                    name="newPassword"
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
              onSubmit: ({ value, fieldApi }) =>
                value === fieldApi.form.getFieldValue("newPassword")
                  ? undefined
                  : "Passwords do not match.",
            }}
          >
            {(field) => (
              <FieldShell
                id="password-confirm"
                label="Confirm new password"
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
        </InsetBlock>
      </div>
      <form.Subscribe selector={(state) => !state.isDefaultValue}>
        {(dirty) => (
          <FormActionBar
            className="mt-2"
            dirty={dirty}
            saving={change.isPending}
            submitLabel="Change password"
            onCancel={() => {
              setServerErrors({});
              form.reset();
            }}
          />
        )}
      </form.Subscribe>
    </form>
  );
}

/** Security tab: client authentication mode and the admin password form. */
export function SecurityTab() {
  /** Current settings. */
  const settings = useGetSettings();
  return (
    <div className="grid gap-8">
      {settings.data ? (
        <AuthModeForm key={JSON.stringify(settings.data)} settings={settings.data} />
      ) : settings.isError ? (
        <LoadError queries={[settings]} className="max-w-2xl" />
      ) : (
        <Skeleton className="h-32 max-w-2xl" />
      )}
      <PasswordForm />
    </div>
  );
}
