import { useForm } from "@tanstack/react-form";
import { Link } from "@tanstack/react-router";
import { Fragment } from "react";
import { useListProfiles } from "@/api/gen/signalbox";
import { CreateClientBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { FormActionBar } from "@/components/form-action-bar";
import { ControlField, TextareaField, TextField } from "@/components/form-fields";
import { LoadError } from "@/components/load-error";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { InsetBlock } from "@/features/settings/inset-rows";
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
   * Closes the dialog that holds the form. Omit it on a page: the fields then sit in an inset
   * group with an "Edit profile" link, and the form ends with the sticky save bar.
   */
  onCancel?: () => void;
};

/**
 * Form with the Name, Description, and Profile fields of a client, for creating and editing. Each
 * profile option shows the profile description on a second line.
 */
export function ClientForm({ initial, submitLabel, onSubmit, onCancel }: ClientFormProps) {
  /** Profiles for the Profile select. */
  const profiles = useListProfiles();
  /** Form state with the three fields. */
  const form = useForm({
    defaultValues: initial,
    onSubmit: async ({ value }) => {
      try {
        await onSubmit(value);
        // The saved values become the new baseline, so the form is clean and the leave guard of
        // the save bar stops asking; the form stays mounted and keeps the focus.
        form.reset(value);
      } catch (error) {
        reportSubmitError(error, "Saving the client", form);
      }
    },
  });
  /** Wrapper of each field: an inset row on a page, none in a dialog. */
  const Row = onCancel ? Fragment : InsetBlock;
  return (
    <FormRoot form={form} className="grid gap-4">
      <div className={onCancel ? "contents" : "sb-inset-group"}>
        <Row>
          <form.Field
            name="name"
            validators={{
              onChange: zodCheck(CreateClientBody.shape.name),
            }}
          >
            {(field) => (
              <TextField field={field} id="client-name" label="Name" autoComplete="off" />
            )}
          </form.Field>
        </Row>
        <Row>
          <form.Field name="description">
            {(field) => (
              <TextareaField
                field={field}
                id="client-description"
                label="Description"
                optional
                rows={2}
              />
            )}
          </form.Field>
        </Row>
        <Row>
          <form.Field name="profileId">
            {(field) => (
              <ControlField field={field} id="client-profile" label="Profile">
                {(control) => (
                  <span className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                    <Select
                      name={field.name}
                      value={field.state.value}
                      onValueChange={field.handleChange}
                      items={Object.fromEntries(profiles.data?.map((p) => [p.id, p.name]) ?? [])}
                    >
                      <SelectTrigger
                        {...control}
                        aria-required
                        className="w-64"
                        onBlur={field.handleBlur}
                      >
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {profiles.data?.map((profile) => (
                          <SelectItem key={profile.id} value={profile.id}>
                            <span className="grid">
                              {profile.name}
                              <span className="text-xs text-muted-foreground empty:hidden">
                                {profile.description}
                              </span>
                            </span>
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    {onCancel ? null : (
                      <Link
                        to="/profiles/$profileId"
                        params={{ profileId: field.state.value }}
                        className="text-sm text-link hover:underline"
                      >
                        Edit profile
                      </Link>
                    )}
                  </span>
                )}
              </ControlField>
            )}
          </form.Field>
        </Row>
      </div>
      {profiles.isError ? <LoadError queries={[profiles]} /> : null}
      {onCancel ? (
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" onClick={onCancel}>
            Cancel
          </Button>
          <SubmitButton form={form}>{submitLabel}</SubmitButton>
        </div>
      ) : (
        <FormActionBar form={form} submitLabel={submitLabel} />
      )}
    </FormRoot>
  );
}
