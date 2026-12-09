import { useForm } from "@tanstack/react-form";
import { useGetSettings } from "@/api/gen/signalbox";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { InsetField } from "./inset-rows";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/** Payload capture form: the switch row and the backup row in one inset group, then the save bar. */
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
    <form noValidate className="grid max-w-2xl gap-4" onSubmit={(event) => submitForm(event, form)}>
      <div className="sb-inset-group">
        <form.Field name="payloadCapture">
          {(field) => (
            <InsetField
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
            </InsetField>
          )}
        </form.Field>
        <div className="sb-inset-row grid gap-0.5 px-4 py-3">
          <p className="text-sm font-medium">Backup</p>
          <p className="text-xs text-muted-foreground">
            Copy the /data volume. Keep SIGNALBOX_MASTER_KEY in a separate place.
          </p>
        </div>
      </div>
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
      <LoadError queries={[settings]} className="max-w-2xl" />
    ) : (
      <Skeleton className="h-32 max-w-2xl" />
    );
  }
  return <DataForm key={JSON.stringify(settings.data)} settings={settings.data} />;
}
