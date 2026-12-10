import { useForm, useStore } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useId, useMemo, useState } from "react";
import { toast } from "sonner";
import {
  getListToolPresetsQueryKey,
  type Server,
  type ToolInfo,
  type ToolPreset,
  useCreateToolPreset,
  useUpdateToolPreset,
} from "@/api/gen/signalbox";
import { CreateToolPresetBody } from "@/api/gen/signalbox.zod";
import { applyFieldErrors, reportFailure, reportSubmitError } from "@/api/submit-error";
import { useDiscardGuard } from "@/components/confirm-dialog";
import { TextareaField, TextField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";
import { buildArguments, type FormValues } from "@/features/try/schema-form";
import { SchemaFormFields } from "@/features/try/schema-form-fields";
import { zodCheck } from "@/lib/zod-check";
import { ExposedNameHint, isNameConflict, NAME_TAKEN, nameError } from "./exposed-name";
import { presetFields, presetValues, useTakenNames } from "./preset-form";

/** Prefix of the API field names of the fixed arguments, after `fieldErrors` removed `body.`. */
const ARGUMENTS_PREFIX = "arguments.";

/** Props of `PresetSheet`. */
type PresetSheetProps = {
  /** Server that owns the base tool. */
  server: Server;
  /** Base tool of the preset. */
  tool: ToolInfo;
  /** Stored preset to edit, or undefined to add one. */
  preset: ToolPreset | undefined;
  /** Tool separator from the settings, for the full exposed name. */
  separator: string;
  /** Closes the sheet. */
  onClose: () => void;
};

/**
 * Add and edit sheet of a parameter preset: name, description, and the base tool parameters as
 * optional fields. Each filled field becomes a fixed argument with its JSON type; empty fields
 * stay parameters of the preset tool.
 */
export function PresetSheet({ server, tool, preset, separator, onClose }: PresetSheetProps) {
  /** Query client that refreshes the presets after a save. */
  const queryClient = useQueryClient();
  /** Mutation that creates a preset. */
  const create = useCreateToolPreset();
  /** Mutation that saves a changed preset. */
  const update = useUpdateToolPreset();
  /** Base ID for the element IDs of the sheet. */
  const baseId = useId();
  /** Optional fields of the base input schema, or undefined when it declares no properties. */
  const fields = useMemo(() => presetFields(tool.inputSchema), [tool.inputSchema]);
  /** Fixed values that the sheet starts with; a new preset starts empty, without schema defaults. */
  const [initial] = useState(() => presetValues(fields ?? [], preset?.arguments ?? {}));
  /** Values of the fixed-value fields. */
  const [values, setValues] = useState<FormValues>(initial);
  /** API errors without a field, by API name: fixed arguments, such as a removed parameter. */
  const [argumentErrors, setArgumentErrors] = useState<Record<string, string>>({});
  /** Names of the tools, aliases, and other presets of the server, which the name must not take. */
  const taken = useTakenNames(server.id, "", preset?.id);
  /** Fixed arguments and the errors of invalid values. */
  const built = fields ? buildArguments(fields, values) : { args: {}, errors: {} };
  /** Form state with the name and the description. */
  const form = useForm({
    defaultValues: { name: preset?.name ?? "", description: preset?.description ?? "" },
    onSubmit: async ({ value }) => {
      if (Object.keys(built.errors).length > 0) {
        return;
      }
      setArgumentErrors({});
      /** Body of the save request. */
      const data = {
        toolName: tool.name,
        name: value.name,
        description: value.description,
        arguments: built.args,
      };
      try {
        if (preset) {
          await update.mutateAsync({ id: server.id, presetId: preset.id, data });
        } else {
          await create.mutateAsync({ id: server.id, data });
        }
      } catch (error) {
        if (isNameConflict(error)) {
          applyFieldErrors(form, { name: NAME_TAKEN });
        } else {
          reportSubmitError(error, "Saving the preset", form, {
            onUnmatched: (unmatched) => {
              /** Unmatched errors of the fixed arguments; the fixed values section lists them. */
              const argumentsOnly = Object.fromEntries(
                Object.entries(unmatched).filter(([name]) => name.startsWith(ARGUMENTS_PREFIX)),
              );
              setArgumentErrors(argumentsOnly);
              if (Object.keys(argumentsOnly).length < Object.keys(unmatched).length) {
                reportFailure(error, "Saving the preset");
              }
            },
          });
        }
        return;
      }
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: getListToolPresetsQueryKey(server.id) }),
        // A preset is one more tool in every profile that includes it.
        queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
      ]);
      toast.success(preset ? "Preset saved." : "Preset created.");
      onClose();
    },
  });
  /** True after the first save attempt; from then on the fixed value errors show. */
  const submitted = useStore(form.store, (state) => state.submissionAttempts > 0);
  /** True while the name and the description have their start values. */
  const pristine = useStore(form.store, (state) => state.isDefaultValue);
  /** Asks before a close drops a changed name, description, or fixed value. */
  const guard = useDiscardGuard({
    dirty: !pristine || JSON.stringify(values) !== JSON.stringify(initial),
    onDiscard: onClose,
  });
  return (
    <Sheet open {...guard.rootProps}>
      {guard.confirm}
      <SheetContent className="data-[side=right]:sm:max-w-xl">
        <SheetHeader className="pr-14">
          <SheetTitle>{preset ? "Edit preset" : "Add preset"}</SheetTitle>
          <SheetDescription>
            Base tool <span className="font-mono wrap-anywhere text-foreground">{tool.name}</span>
          </SheetDescription>
        </SheetHeader>
        <FormRoot
          form={form}
          aria-label={preset ? `Preset ${preset.name}` : `New preset of ${tool.name}`}
          className="flex flex-1 flex-col"
        >
          <div className="grid gap-5 px-5 pb-5">
            <form.Field
              name="name"
              validators={{
                onChange: ({ value }) =>
                  nameError(value, false) ?? (taken.has(value) ? NAME_TAKEN : undefined),
              }}
            >
              {(field) => (
                <TextField
                  field={field}
                  id={`${baseId}-name`}
                  label="Name"
                  hint={
                    field.state.value ? (
                      <ExposedNameHint
                        slug={server.slug}
                        separator={separator}
                        name={field.state.value}
                      />
                    ) : undefined
                  }
                  data-testid="preset-name"
                  className="font-mono"
                  autoComplete="off"
                  autoCapitalize="none"
                  spellCheck={false}
                />
              )}
            </form.Field>
            <form.Field
              name="description"
              validators={{
                onChange: zodCheck(CreateToolPresetBody.shape.description),
              }}
            >
              {(field) => (
                <TextareaField
                  field={field}
                  id={`${baseId}-description`}
                  label="Description"
                  hint="When empty, clients see the base tool description."
                  optional
                  rows={2}
                  className="max-h-60"
                />
              )}
            </form.Field>
            {/* The rule separates the preset fields from the parameters of the base tool. */}
            <fieldset
              className="grid gap-3 border-t border-border pt-5"
              aria-describedby={`${baseId}-fixed-hint`}
            >
              {/* A floated legend is a normal grid item, so it sits under the rule, not on it. */}
              <legend className="float-left sb-heading">Fixed values</legend>
              <p id={`${baseId}-fixed-hint`} className="text-xs text-muted-foreground">
                Clients cannot see or change filled values. Empty fields stay parameters of the
                preset tool.
              </p>
              {Object.keys(argumentErrors).length > 0 ? (
                <ul role="alert" className="m-0 grid list-none gap-1 p-0 text-xs text-destructive">
                  {Object.entries(argumentErrors).map(([name, message]) => (
                    <li key={name}>
                      <span className="font-mono">{name.replace(ARGUMENTS_PREFIX, "")}</span>:{" "}
                      {message}
                    </li>
                  ))}
                </ul>
              ) : null}
              {fields ? (
                <SchemaFormFields
                  fields={fields}
                  values={values}
                  errors={submitted ? built.errors : {}}
                  onChange={(next) => {
                    setValues(next);
                    setArgumentErrors({});
                  }}
                  idPrefix={`${baseId}-arg`}
                />
              ) : (
                <p className="text-muted-foreground">The base tool has no parameters.</p>
              )}
            </fieldset>
          </div>
          <SheetFooter className="sticky bottom-0 flex-row justify-end bg-popover">
            <Button type="button" variant="outline" onClick={guard.requestClose}>
              Cancel
            </Button>
            <SubmitButton form={form} data-testid="preset-save">
              {preset ? "Save preset" : "Create preset"}
            </SubmitButton>
          </SheetFooter>
        </FormRoot>
      </SheetContent>
    </Sheet>
  );
}
