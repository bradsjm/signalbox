import { useForm } from "@tanstack/react-form";
import { useGetSettings } from "@/api/gen/signalbox";
import { FieldShell } from "@/components/field-shell";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/** Payload capture form: one switch with the standard settings footer and the backup note. */
function DataForm({ settings }: SettingsFormProps) {
  /** Save function and pending state of the settings update. */
  const { save, saving } = useSaveSettings();
  /** Form state; the value starts from the saved flag. */
  const form = useForm({
    defaultValues: { payloadCapture: settings.payloadCapture },
    onSubmit: async ({ value }) => {
      await save({ payloadCapture: value.payloadCapture }, () => undefined);
    },
  });
  return (
    <form noValidate className="grid max-w-xl gap-4" onSubmit={(event) => submitForm(event, form)}>
      <form.Field name="payloadCapture">
        {(field) => (
          <FieldShell
            id="data-payload-capture"
            label="Payload capture"
            hint="Stores tool arguments and results in the database."
          >
            {(props) => (
              <Switch
                {...props}
                name="payloadCapture"
                checked={field.state.value}
                onCheckedChange={field.handleChange}
              />
            )}
          </FieldShell>
        )}
      </form.Field>
      <p className="text-muted-foreground">
        To back up Signalbox, copy the /data volume. Keep SIGNALBOX_MASTER_KEY in a separate place.
      </p>
      <form.Subscribe selector={(state) => !state.isDefaultValue}>
        {(dirty) => <FormActionBar dirty={dirty} saving={saving} onCancel={() => form.reset()} />}
      </form.Subscribe>
    </form>
  );
}

/** Data tab: loads the settings and renders the payload capture form. */
export function DataTab() {
  /** Current settings. */
  const settings = useGetSettings();
  if (!settings.data) {
    return settings.isError ? (
      <LoadError queries={[settings]} className="max-w-xl" />
    ) : (
      <Skeleton className="h-32 max-w-xl" />
    );
  }
  return <DataForm key={JSON.stringify(settings.data)} settings={settings.data} />;
}
