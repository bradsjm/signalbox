import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";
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
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { zodCheck } from "@/lib/zod-check";
import { ExposedNameHint, isNameConflict, NAME_TAKEN, nameError } from "./exposed-name";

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
  /** Field errors that the API returned for the last save, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state that starts from the stored settings. */
  const form = useForm({
    defaultValues: {
      alias: tool.alias,
      descriptionMode: tool.descriptionMode,
      description: tool.descriptionOverride,
      enabled: tool.enabled,
    },
    onSubmit: async ({ value }) => {
      setServerErrors({});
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
          setServerErrors({ alias: NAME_TAKEN });
        } else {
          // The description field is hidden in Upstream mode, so its error goes to the toast then.
          reportSubmitError(
            error,
            `Saving ${tool.name}`,
            setServerErrors,
            value.descriptionMode === "none" ? ["alias"] : ["alias", "description"],
          );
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
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent>
        <SheetHeader className="pr-14">
          <SheetTitle>Tool settings</SheetTitle>
          <SheetDescription className="font-mono text-sm wrap-anywhere text-foreground">
            {tool.name}
          </SheetDescription>
        </SheetHeader>
        <form
          noValidate
          aria-label={`Settings of ${tool.name}`}
          className="flex flex-1 flex-col"
          onSubmit={(event) => submitForm(event, form)}
        >
          <div className="grid gap-6 px-5 pb-5">
            <form.Field
              name="alias"
              validators={{
                onChange: ({ value }) => nameError(value, true),
                onSubmit: ({ value }) => nameError(value, true),
              }}
            >
              {(field) => (
                <FieldShell
                  id={`${baseId}-alias`}
                  label="Exposed name"
                  hint={
                    <ExposedNameHint
                      slug={server.slug}
                      separator={separator}
                      name={field.state.value || tool.name}
                    />
                  }
                  error={errorText(field.state.meta.errors) ?? serverErrors.alias}
                >
                  {(props) => (
                    <Input
                      {...props}
                      name="alias"
                      className="font-mono"
                      autoComplete="off"
                      autoCapitalize="none"
                      spellCheck={false}
                      placeholder={tool.name}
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
            <fieldset className="grid gap-3">
              <legend className="mb-1.5 text-sm font-medium">Description</legend>
              <form.Field name="descriptionMode">
                {(field) => (
                  <SegmentedControl
                    aria-label="Description source"
                    options={DESCRIPTION_MODES}
                    value={field.state.value}
                    onValueChange={field.handleChange}
                  />
                )}
              </form.Field>
              <form.Subscribe selector={(state) => state.values.descriptionMode}>
                {(mode) => (
                  <>
                    {mode === "replace" ? null : (
                      <UpstreamDescription id={`${baseId}-upstream`} text={tool.description} />
                    )}
                    {mode === "none" ? null : (
                      <form.Field
                        name="description"
                        validators={{
                          onChange: zodCheck(UpdateToolSettingsBody.shape.description),
                          onSubmit: zodCheck(UpdateToolSettingsBody.shape.description),
                        }}
                      >
                        {(field) => (
                          <FieldShell
                            id={`${baseId}-description`}
                            label={mode === "append" ? "Text to append" : "New description"}
                            hint={
                              mode === "append"
                                ? "Clients see the upstream description, a blank line, and this text."
                                : undefined
                            }
                            error={errorText(field.state.meta.errors) ?? serverErrors.description}
                          >
                            {(props) => (
                              <Textarea
                                {...props}
                                name="description"
                                rows={4}
                                className="max-h-72"
                                value={field.state.value}
                                onBlur={field.handleBlur}
                                onChange={(event) => field.handleChange(event.target.value)}
                              />
                            )}
                          </FieldShell>
                        )}
                      </form.Field>
                    )}
                  </>
                )}
              </form.Subscribe>
            </fieldset>
            <form.Field name="enabled">
              {(field) => (
                <div className="flex items-start justify-between gap-4">
                  <div className="grid gap-0.5">
                    <Label htmlFor={`${baseId}-enabled`}>Enabled</Label>
                    <p id={`${baseId}-enabled-hint`} className="text-xs text-muted-foreground">
                      Turning it off also hides the presets of this tool.
                    </p>
                  </div>
                  <Switch
                    id={`${baseId}-enabled`}
                    aria-describedby={`${baseId}-enabled-hint`}
                    checked={field.state.value}
                    onCheckedChange={field.handleChange}
                  />
                </div>
              )}
            </form.Field>
          </div>
          <SheetFooter className="sticky bottom-0 flex-row justify-end bg-popover">
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <form.Subscribe
              selector={(state) => [state.isDefaultValue, state.isSubmitting] as const}
            >
              {([pristine, saving]) => (
                <Button type="submit" disabled={pristine || saving}>
                  Save
                </Button>
              )}
            </form.Subscribe>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  );
}

/** Props of `UpstreamDescription`. */
type UpstreamDescriptionProps = {
  /** Element ID of the region; its label derives from it. */
  id: string;
  /** Description that the server sends, if any. */
  text: string | undefined;
};

/**
 * Read-only upstream description in a scroll box, so a long description does not push the text
 * field out of view. The box is a focusable region, so keyboard users can scroll it.
 */
function UpstreamDescription({ id, text }: UpstreamDescriptionProps) {
  return (
    <div className="grid gap-1.5">
      <p id={`${id}-label`} className="text-xs font-medium text-muted-foreground">
        Upstream description
      </p>
      <section
        id={id}
        aria-labelledby={`${id}-label`}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region needs focus for keyboard scrolling
        tabIndex={0}
        className="sb-scroll max-h-40 overflow-auto rounded-sm border border-border bg-muted/40 px-2.5 py-2 text-sm whitespace-pre-wrap break-words outline-none focus-visible:ring-3 focus-visible:ring-ring/45"
      >
        {text ? text : <span className="text-muted-foreground">None</span>}
      </section>
    </div>
  );
}
