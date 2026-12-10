import { useForm, useStore } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useId } from "react";
import { toast } from "sonner";
import {
  getGetServerCapabilitiesQueryKey,
  getListServersQueryKey,
  type Server,
  type ToolInfo,
  type ToolInfoDescriptionMode,
  useUpdateToolSettings,
} from "@/api/gen/signalbox";
import { UpdateToolSettingsBody } from "@/api/gen/signalbox.zod";
import { applyFieldErrors, reportSubmitError } from "@/api/submit-error";
import { useDiscardGuard } from "@/components/confirm-dialog";
import { FieldShell } from "@/components/field-shell";
import { SegmentedField, SwitchField, TextareaField, TextField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import type { SegmentedOption } from "@/components/ui/segmented-control";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Textarea } from "@/components/ui/textarea";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { zodCheck } from "@/lib/zod-check";
import { ExposedNameHint, isNameConflict, NAME_TAKEN, nameError } from "./exposed-name";
import { useTakenNames } from "./preset-form";

/** Options of the description source control, in the order of the API modes. */
const DESCRIPTION_MODES: SegmentedOption<ToolInfoDescriptionMode>[] = [
  { value: "none", label: "Upstream" },
  { value: "append", label: "Append" },
  { value: "replace", label: "Replace" },
];

/** Props of `ToolSettingsSheet`. */
type ToolSettingsSheetProps = {
  /** Server that owns the tool. */
  server: Server;
  /** Tool whose settings the sheet edits. */
  tool: ToolInfo;
  /** Tool separator from the settings, for the full exposed name. */
  separator: string;
  /** Closes the sheet. */
  onClose: () => void;
};

/**
 * Tool settings sheet: the exposed name (alias), the description source with its text, and the
 * enabled flag of one tool. Save sends all four values, because the API replaces them together.
 */
export function ToolSettingsSheet({ server, tool, separator, onClose }: ToolSettingsSheetProps) {
  /** Query client that refreshes the tool data after a save. */
  const queryClient = useQueryClient();
  /** Mutation that saves the settings. */
  const update = useUpdateToolSettings();
  /** Base ID for the element IDs of the sheet. */
  const baseId = useId();
  /** Names of the other tools, aliases, and presets of the server, which the alias must not take. */
  const taken = useTakenNames(server.id, tool.name);
  /** Form state that starts from the stored settings. */
  const form = useForm({
    defaultValues: {
      alias: tool.alias,
      descriptionMode: tool.descriptionMode,
      description: tool.descriptionOverride,
      enabled: tool.enabled,
    },
    onSubmit: async ({ value }) => {
      try {
        // The generated client puts the name into the path unescaped, so the name is encoded here.
        await update.mutateAsync({
          id: server.id,
          name: encodeURIComponent(tool.name),
          data: {
            enabled: value.enabled,
            alias: value.alias,
            description: value.description,
            descriptionMode: value.descriptionMode,
          },
        });
      } catch (error) {
        if (isNameConflict(error)) {
          applyFieldErrors(form, { alias: NAME_TAKEN });
        } else {
          // The description field is hidden in Upstream mode, so its error goes to the toast then.
          reportSubmitError(error, `Saving ${tool.name}`, form);
        }
        return;
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: getGetServerCapabilitiesQueryKey(server.id) }),
        // The Servers grid shows the enabled tool count of each server.
        queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
        // The exposed names and descriptions are part of every profile preview.
        queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
      ]);
      toast.success("Tool settings saved.");
      onClose();
    },
  });
  /** True while every setting has its stored value. */
  const pristine = useStore(form.store, (state) => state.isDefaultValue);
  /** Asks before a close drops changed settings. */
  const guard = useDiscardGuard({ dirty: !pristine, onDiscard: onClose });
  return (
    <Sheet open {...guard.rootProps}>
      {guard.confirm}
      <SheetContent>
        <SheetHeader className="pr-14">
          <SheetTitle>Tool settings</SheetTitle>
          <SheetDescription className="font-mono text-sm wrap-anywhere text-foreground">
            {tool.name}
          </SheetDescription>
        </SheetHeader>
        <FormRoot
          form={form}
          aria-label={`Settings of ${tool.name}`}
          className="flex flex-1 flex-col"
        >
          <div className="grid gap-6 px-5 pb-5">
            <form.Field
              name="alias"
              validators={{
                onChange: ({ value }) =>
                  nameError(value, true) ?? (taken.has(value) ? NAME_TAKEN : undefined),
              }}
            >
              {(field) => (
                <TextField
                  field={field}
                  id={`${baseId}-alias`}
                  label="Exposed name"
                  hint={
                    <ExposedNameHint
                      slug={server.slug}
                      separator={separator}
                      name={field.state.value || tool.name}
                    />
                  }
                  optional
                  className="font-mono"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder={tool.name}
                />
              )}
            </form.Field>
            <div className="grid gap-3">
              <form.Field
                name="descriptionMode"
                listeners={{
                  // Replace starts from the upstream text, so a small change needs no retyping.
                  onChange: ({ value }) => {
                    if (value === "replace" && form.getFieldValue("description") === "") {
                      form.setFieldValue("description", tool.description ?? "");
                    }
                  },
                }}
              >
                {(field) => (
                  <SegmentedField field={field} label="Description" options={DESCRIPTION_MODES} />
                )}
              </form.Field>
              <form.Subscribe selector={(state) => state.values.descriptionMode}>
                {(mode) => (
                  <>
                    {mode === "replace" ? null : (
                      // A read-only text area keeps a long description in its own scroll box.
                      <FieldShell id={`${baseId}-upstream`} label="Upstream description">
                        {(control) => (
                          <Textarea
                            {...control}
                            readOnly
                            value={tool.description ?? ""}
                            placeholder="None"
                            className="max-h-40"
                          />
                        )}
                      </FieldShell>
                    )}
                    {mode === "none" ? null : (
                      <form.Field
                        name="description"
                        validators={{
                          onChange: zodCheck(UpdateToolSettingsBody.shape.description),
                        }}
                      >
                        {(field) => (
                          <TextareaField
                            field={field}
                            id={`${baseId}-description`}
                            label={mode === "append" ? "Text to append" : "New description"}
                            hint={
                              mode === "append"
                                ? "Clients see the upstream description, a blank line, and this text."
                                : undefined
                            }
                            optional
                            rows={4}
                            className="max-h-72"
                          />
                        )}
                      </form.Field>
                    )}
                  </>
                )}
              </form.Subscribe>
            </div>
            <form.Field name="enabled">
              {(field) => (
                <SwitchField
                  field={field}
                  label="Enabled"
                  hint="Turning it off also hides the presets of this tool."
                  className="p-0"
                />
              )}
            </form.Field>
          </div>
          <SheetFooter className="sticky bottom-0 flex-row justify-end bg-popover">
            <Button type="button" variant="outline" onClick={guard.requestClose}>
              Cancel
            </Button>
            <SubmitButton form={form} aria-disabled={pristine}>
              Save
            </SubmitButton>
          </SheetFooter>
        </FormRoot>
      </SheetContent>
    </Sheet>
  );
}
