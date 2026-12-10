import { useForm } from "@tanstack/react-form";
import { useGetSettings } from "@/api/gen/signalbox";
import { CopyButton } from "@/components/copy-button";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { InsetField } from "./inset-rows";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/**
 * Data form: the payload capture and Prometheus metrics switches, the metrics endpoint while
 * metrics are on, and the backup row in one inset group, then the save bar.
 */
function DataForm({ settings }: SettingsFormProps) {
  /** Save function and pending state of the settings update. */
  const { save, saving } = useSaveSettings();
  /** Form state; the values start from the saved flags. */
  const form = useForm({
    defaultValues: {
      payloadCapture: settings.payloadCapture,
      metricsEnabled: settings.metricsEnabled,
    },
    onSubmit: async ({ value }) => {
      await save(
        { payloadCapture: value.payloadCapture, metricsEnabled: value.metricsEnabled },
        () => undefined,
      );
    },
  });
  /** Metrics endpoint URL; the gateway serves it while the saved setting is on. */
  const metricsURL = `${settings.publicURL.replace(/\/+$/, "")}/metrics`;
  return (
    <form noValidate className="grid max-w-2xl gap-4" onSubmit={(event) => submitForm(event, form)}>
      <div className="sb-inset-group">
        <form.Field name="payloadCapture">
          {(field) => (
            <InsetField
              id="data-payload-capture"
              label="Payload capture"
              hint="Stores tool arguments and results in the database. Profiles with Signalbox tools can read them."
            >
              {(props) => (
                <Switch
                  {...props}
                  data-testid="payload-capture"
                  name="payloadCapture"
                  checked={field.state.value}
                  onCheckedChange={field.handleChange}
                />
              )}
            </InsetField>
          )}
        </form.Field>
        <form.Field name="metricsEnabled">
          {(field) => (
            <InsetField
              id="data-metrics-enabled"
              label="Prometheus metrics"
              hint="Serves metrics at /metrics without authentication."
            >
              {(props) => (
                <Switch
                  {...props}
                  name="metricsEnabled"
                  checked={field.state.value}
                  onCheckedChange={field.handleChange}
                />
              )}
            </InsetField>
          )}
        </form.Field>
        {settings.metricsEnabled && (
          <div className="sb-inset-row flex min-h-11 flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-2.5">
            <span className="text-sm text-muted-foreground">Endpoint</span>
            <span className="flex min-w-0 items-center gap-2">
              <code className="min-w-0 truncate font-mono text-sm">{metricsURL}</code>
              <CopyButton text={metricsURL} label="Copy metrics endpoint URL" size="xs" />
            </span>
          </div>
        )}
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

/** Data tab: loads the settings and renders the data form. */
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
