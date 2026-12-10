import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import { useListProfiles } from "@/api/gen/signalbox";
import { CreateClientBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { zodCheck } from "@/lib/zod-check";

/** ID of the built-in Default profile that a new client starts with. */
export const DEFAULT_PROFILE_ID = "default";

/** Values of the client form. */
export type ClientFormValues = {
  /** Client name. */
  name: string;
  /** Free-text description. */
  description: string;
  /** ID of the profile that filters the client's tools. */
  profileId: string;
};

/** Props of `ClientForm`. */
type ClientFormProps = {
  /** Values that the form starts with. */
  initial: ClientFormValues;
  /** Label of the submit button. */
  submitLabel: string;
  /** Sends the values; it rejects with the API error when the request fails. */
  onSubmit: (values: ClientFormValues) => Promise<void>;
  /**
   * Closes the dialog that holds the form. Omit it on a page: the form then ends with the sticky
   * save bar, whose Cancel resets the fields.
   */
  onCancel?: () => void;
};

/** Form with the Name, Description, and Profile fields of a client, for creating and editing. */
export function ClientForm({ initial, submitLabel, onSubmit, onCancel }: ClientFormProps) {
  /** Profiles for the Profile select. */
  const profiles = useListProfiles();
  /** Field errors that the API returned for the last submit, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state with the three fields. */
  const form = useForm({
    defaultValues: initial,
    onSubmit: async ({ value }) => {
      setServerErrors({});
      try {
        await onSubmit(value);
        // The saved values become the new baseline, so the form is clean and the leave guard of
        // the save bar stops asking; the form stays mounted and keeps the focus.
        form.reset(value);
      } catch (error) {
        reportSubmitError(error, "Saving the client", setServerErrors);
      }
    },
  });
  return (
    <form noValidate className="grid gap-4" onSubmit={(event) => submitForm(event, form)}>
      <form.Field
        name="name"
        validators={{
          onChange: zodCheck(CreateClientBody.shape.name),
          onSubmit: zodCheck(CreateClientBody.shape.name),
        }}
      >
        {(field) => (
          <FieldShell
            id="client-name"
            label="Name"
            error={
              (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
              serverErrors.name
            }
          >
            {(props) => (
              <Input
                {...props}
                name="name"
                autoComplete="off"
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
      <form.Field name="description">
        {(field) => (
          <FieldShell id="client-description" label="Description" error={serverErrors.description}>
            {(props) => (
              <Textarea
                {...props}
                name="description"
                rows={2}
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
      <form.Field name="profileId">
        {(field) => (
          <FieldShell id="client-profile" label="Profile" error={serverErrors.profileId}>
            {(props) => (
              <Select
                name="profileId"
                value={field.state.value}
                onValueChange={(profileId) => {
                  setServerErrors({});
                  field.handleChange(profileId);
                }}
              >
                <SelectTrigger {...props} className="w-64">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {(profiles.data ?? []).map((profile) => (
                    <SelectItem key={profile.id} value={profile.id}>
                      {profile.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </FieldShell>
        )}
      </form.Field>
      {profiles.isError ? <LoadError queries={[profiles]} /> : null}
      {onCancel ? (
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={onCancel}>
            Cancel
          </Button>
          <form.Subscribe selector={(state) => state.isSubmitting}>
            {(isSubmitting) => (
              <Button type="submit" disabled={isSubmitting}>
                {submitLabel}
              </Button>
            )}
          </form.Subscribe>
        </div>
      ) : (
        <form.Subscribe selector={(state) => [!state.isDefaultValue, state.isSubmitting] as const}>
          {([dirty, saving]) => (
            <FormActionBar
              dirty={dirty}
              saving={saving}
              submitLabel={submitLabel}
              onCancel={() => {
                setServerErrors({});
                form.reset();
              }}
            />
          )}
        </form.Subscribe>
      )}
    </form>
  );
}
