import { useForm, useStore } from "@tanstack/react-form";
import { Link } from "@tanstack/react-router";
import { Fragment, useEffect, useLayoutEffect, useState } from "react";
import { toast } from "sonner";
import { type ClientBody, useListProfiles } from "@/api/gen/signalbox";
import { CreateClientBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { Disclosure } from "@/components/disclosure";
import { FormActionBar } from "@/components/form-action-bar";
import { ControlField, SegmentedField, TextareaField, TextField } from "@/components/form-fields";
import { LoadError } from "@/components/load-error";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Combobox } from "@/components/ui/combobox";
import type { SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { InsetBlock } from "@/features/settings/inset-rows";
import { zodCheck } from "@/lib/zod-check";
import { clientEstimate, EXPOSURE_LABELS, type ExposureMode } from "./exposure";
import { EXPOSURE_HINTS, ExposurePreview, ExposureSummary } from "./exposure-preview";
import { PinnedToolsPicker } from "./pinned-tools-picker";

/** ID of the built-in Default profile that a new client starts with. */
export const DEFAULT_PROFILE_ID = "default";

/** Options of the Tool exposure control in display order. */
const EXPOSURE_OPTIONS: SegmentedOption<ExposureMode>[] = [
  { value: "auto", label: EXPOSURE_LABELS.auto },
  { value: "direct", label: EXPOSURE_LABELS.direct },
  { value: "deferred", label: EXPOSURE_LABELS.deferred },
];

/** Props of `ClientForm`. */
type ClientFormProps = {
  /** Name, description, profile ID, exposure mode, and always-direct tools that the form starts with. */
  initial: Required<ClientBody>;
  /** Label of the submit button. */
  submitLabel: string;
  /** Sends the values; it rejects with the API error when the request fails. */
  onSubmit: (values: Required<ClientBody>) => Promise<void>;
  /**
   * Closes the dialog that holds the form. Omit it on a page: the fields then sit in an inset
   * group with an "Edit profile" link, and the form ends with the sticky save bar.
   */
  onCancel?: () => void;
};

/**
 * Form with the Name, Description, Profile, Tool exposure, and Pinned tools fields of a
 * client, for creating and editing. The Profile picker filters as the admin types and shows each
 * profile description on a second line. A preview shows the effect of the last three fields. In the
 * dialog, Name and Profile come first with a short result, and an Advanced section holds the rest.
 */
export function ClientForm({ initial, submitLabel, onSubmit, onCancel }: ClientFormProps) {
  /** Profiles for the Profile select and the exposure preview. */
  const profiles = useListProfiles();
  /** Saved fields on which the current draft is based. Token changes do not affect them. */
  const [baseline, setBaseline] = useState(initial);
  /** A refresh can change a client's profile while an edit is in progress. */
  const changed =
    initial.name !== baseline.name ||
    initial.description !== baseline.description ||
    initial.profileId !== baseline.profileId ||
    initial.exposure !== baseline.exposure ||
    JSON.stringify(initial.pinnedTools) !== JSON.stringify(baseline.pinnedTools);
  /** Form state with the five fields. */
  const form = useForm({
    defaultValues: baseline,
    onSubmit: async ({ value }) => {
      if (changed) {
        toast.error("Client details changed. Copy your edits, then reload the page.");
        return;
      }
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
  /** Prevent edits that the pending save would overwrite when it resets the form. */
  const saving = useStore(form.store, (state) => state.isSubmitting);
  /** A clean form follows refreshed data even if the user has tabbed through the fields. */
  const pristine = useStore(form.store, (state) => state.isDefaultValue);
  useLayoutEffect(() => {
    if (pristine && !saving && changed) {
      setBaseline(initial);
      form.reset(initial);
    }
  }, [changed, form, initial, pristine, saving]);
  /** Profile ID in the draft, for the exposure preview. */
  const profileId = useStore(form.store, (state) => state.values.profileId);
  /** Exposure mode in the draft, for the exposure preview. */
  const exposure = useStore(form.store, (state) => state.values.exposure);
  /** Always-direct tools in the draft, for the exposure preview. */
  const pinnedTools = useStore(form.store, (state) => state.values.pinnedTools);
  /** Estimate of the draft profile, for the always-direct tools and the exposure preview. */
  const estimate = profiles.data?.find((profile) => profile.id === profileId)?.exposure;
  /** Wrapper of each field: an inset row on a page, none in a dialog. */
  const Row = onCancel ? Fragment : InsetBlock;
  /** True while a field of the Advanced section has an error, so the section must be visible. */
  const advancedError = useStore(form.store, (state) =>
    (["description", "exposure", "pinnedTools"] as const).some(
      (name) => (state.fieldMeta[name]?.errors.length ?? 0) > 0,
    ),
  );
  /** True while the Advanced section of the dialog is open; an error opens it. */
  const [advancedOpen, setAdvancedOpen] = useState(false);
  useEffect(() => {
    if (advancedError) {
      setAdvancedOpen(true);
    }
  }, [advancedError]);
  /** Description field. */
  const description = (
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
  );
  /** Tool exposure and Pinned tools fields with their preview. */
  const exposureFields = (
    <>
      {/* On a page, the inset field is its own row, with the control at the right of its label. */}
      <form.Field name="exposure">
        {(field) => (
          <SegmentedField
            field={field}
            id="client-exposure"
            label="Tool exposure"
            hint={EXPOSURE_HINTS[field.state.value]}
            inset={!onCancel}
            options={EXPOSURE_OPTIONS}
          />
        )}
      </form.Field>
      {/* The field also shows in Direct mode, so a mode change never hides a saved selection. */}
      <Row>
        <form.Field name="pinnedTools">
          {(field) => (
            <ControlField
              field={field}
              id="client-pinned-tools"
              label="Pinned tools"
              hint="List these tools directly even in Deferred mode. The profile still controls access."
              optional
            >
              {(control) => (
                <PinnedToolsPicker
                  control={control}
                  value={field.state.value}
                  onChange={field.handleChange}
                  estimate={estimate}
                />
              )}
            </ControlField>
          )}
        </form.Field>
      </Row>
      {/* Without profile data after a failed load, the load error below replaces the preview. */}
      {profiles.data ? (
        <Row>
          <ExposurePreview
            mode={exposure}
            estimate={clientEstimate(estimate, pinnedTools)}
            caution={!onCancel}
          />
        </Row>
      ) : profiles.isPending ? (
        <Row>
          <Skeleton className="h-32" />
        </Row>
      ) : null}
    </>
  );
  return (
    <FormRoot form={form} className="grid gap-4">
      <div className={onCancel ? "contents" : "sb-inset-group"} inert={saving}>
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
        {onCancel ? null : description}
        <Row>
          <form.Field name="profileId">
            {(field) => (
              <ControlField field={field} id="client-profile" label="Profile">
                {(control) => (
                  <span className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
                    <Combobox
                      {...control}
                      className="w-64"
                      items={(profiles.data ?? []).map((profile) => ({
                        value: profile.id,
                        label: profile.name,
                        hint: profile.description,
                      }))}
                      value={field.state.value}
                      onValueChange={field.handleChange}
                      placeholder="Select a profile"
                      searchLabel="Search profiles"
                      emptyText="No profiles match."
                    />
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
        {onCancel ? (
          <>
            <ExposureSummary mode={exposure} estimate={clientEstimate(estimate, pinnedTools)} />
            <Disclosure title="Advanced" open={advancedOpen} onOpenChange={setAdvancedOpen}>
              {description}
              {exposureFields}
            </Disclosure>
          </>
        ) : (
          exposureFields
        )}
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
