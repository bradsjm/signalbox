import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useId, useMemo, useState } from "react";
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
import { reportSubmitError } from "@/api/submit-error";
import { errorText, FieldShell } from "@/components/field-shell";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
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
import { buildArguments, type FieldError, type FormValues } from "@/features/try/schema-form";
import { SchemaFormFields } from "@/features/try/schema-form-fields";
import { zodCheck } from "@/lib/zod-check";
import { ExposedNameHint, isNameConflict, NAME_TAKEN, nameError } from "./exposed-name";
import { presetFields, presetValues } from "./preset-form";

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
  /** Values of the fixed-value fields; a new preset starts empty, without schema defaults. */
  const [values, setValues] = useState<FormValues>(() =>
    presetValues(fields ?? [], preset?.arguments ?? {}),
  );
  /** Errors of the fixed values from the last submit, by field path. */
  const [valueErrors, setValueErrors] = useState<Record<string, FieldError>>({});
  /** Field errors that the API returned for the last save, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** API errors of fixed arguments, for example a parameter that the server removed. */
  const argumentErrors = Object.entries(serverErrors).filter(([name]) =>
    name.startsWith(ARGUMENTS_PREFIX),
  );
  /** Builds the fixed arguments from the field values and the errors of invalid values. */
  const build = () => (fields ? buildArguments(fields, values) : { args: {}, errors: {} });
  /** Form state with the name and the description. */
  const form = useForm({
    defaultValues: { name: preset?.name ?? "", description: preset?.description ?? "" },
    onSubmit: async ({ value }) => {
      /** Fixed arguments and the errors of invalid values. */
      const built = build();
      if (Object.keys(built.errors).length > 0) {
        return;
      }
      setServerErrors({});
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
          setServerErrors({ name: NAME_TAKEN });
        } else {
          reportSubmitError(error, "Saving the preset", setServerErrors, [
            "name",
            "description",
            ARGUMENTS_PREFIX,
          ]);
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
  /** Checks the fixed values first, so their errors show together with the name errors. */
  const submit = (event: FormEvent<HTMLFormElement>) => {
    setValueErrors(build().errors);
    submitForm(event, form);
  };
  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="data-[side=right]:sm:max-w-xl">
        <SheetHeader className="pr-14">
          <SheetTitle>{preset ? "Edit preset" : "Add preset"}</SheetTitle>
          <SheetDescription>
            Base tool <span className="font-mono wrap-anywhere text-foreground">{tool.name}</span>
          </SheetDescription>
        </SheetHeader>
        <form
          noValidate
          aria-label={preset ? `Preset ${preset.name}` : `New preset of ${tool.name}`}
          className="flex flex-1 flex-col"
          onSubmit={submit}
        >
          <div className="grid gap-5 px-5 pb-5">
            <form.Field
              name="name"
              validators={{
                onChange: ({ value }) => nameError(value, false),
                onSubmit: ({ value }) => nameError(value, false),
              }}
            >
              {(field) => (
                <FieldShell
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
                  error={
                    (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                    serverErrors.name
                  }
                >
                  {(props) => (
                    <Input
                      {...props}
                      name="name"
                      data-testid="preset-name"
                      className="font-mono"
                      autoComplete="off"
                      autoCapitalize="none"
                      spellCheck={false}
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
            <form.Field
              name="description"
              validators={{
                onChange: zodCheck(CreateToolPresetBody.shape.description),
                onSubmit: zodCheck(CreateToolPresetBody.shape.description),
              }}
            >
              {(field) => (
                <FieldShell
                  id={`${baseId}-description`}
                  label="Description"
                  hint="When empty, clients see the base tool description."
                  error={errorText(field.state.meta.errors) ?? serverErrors.description}
                >
                  {(props) => (
                    <Textarea
                      {...props}
                      name="description"
                      rows={2}
                      className="max-h-60"
                      value={field.state.value}
                      onBlur={field.handleBlur}
                      onChange={(event) => field.handleChange(event.target.value)}
                    />
                  )}
                </FieldShell>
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
              {argumentErrors.length > 0 ? (
                <ul role="alert" className="m-0 grid list-none gap-1 p-0 text-xs text-destructive">
                  {argumentErrors.map(([name, message]) => (
                    <li key={name}>
                      <span className="font-mono">{name.slice(ARGUMENTS_PREFIX.length)}</span>:{" "}
                      {message}
                    </li>
                  ))}
                </ul>
              ) : null}
              {fields ? (
                <SchemaFormFields
                  fields={fields}
                  values={values}
                  errors={valueErrors}
                  onChange={(next) => {
                    setValues(next);
                    setServerErrors({});
                  }}
                  idPrefix={`${baseId}-arg`}
                />
              ) : (
                <p className="text-muted-foreground">The base tool has no parameters.</p>
              )}
            </fieldset>
          </div>
          <SheetFooter className="sticky bottom-0 flex-row justify-end bg-popover">
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <form.Subscribe selector={(state) => state.isSubmitting}>
              {(saving) => (
                <Button type="submit" data-testid="preset-save" disabled={saving}>
                  {preset ? "Save preset" : "Create preset"}
                </Button>
              )}
            </form.Subscribe>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  );
}
