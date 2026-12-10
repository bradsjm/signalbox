import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useState } from "react";
import { toast } from "sonner";
import { getExportConfigQueryOptions, useGetSettings } from "@/api/gen/signalbox";
import { CopyButton } from "@/components/copy-button";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { ImportDialog } from "./import-dialog";
import { InsetField } from "./inset-rows";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/** Props of `ActionRow`. */
type ActionRowProps = {
  /** Row label. */
  label: string;
  /** Help text under the label. */
  hint?: string;
  /** Button or other control on the right. */
  children: ReactNode;
};

/** Settings row with a label, an optional hint, and an action button on the right. */
function ActionRow({ label, hint, children }: ActionRowProps) {
  return (
    <div className="sb-inset-row flex min-h-14 flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-3">
      <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
        <p className="text-sm font-medium">{label}</p>
        {hint ? <p className="text-xs text-muted-foreground">{hint}</p> : null}
      </div>
      <div className="shrink-0">{children}</div>
    </div>
  );
}

/**
 * Export and import rows: Export downloads the configuration document as a JSON file, and Import
 * opens the import dialog.
 */
function ConfigRows() {
  /** Query client that runs the export request, so a lost session leads to the login page. */
  const queryClient = useQueryClient();
  /** True while the export request runs. */
  const [exporting, setExporting] = useState(false);
  /** True while the import dialog is open. */
  const [importing, setImporting] = useState(false);
  /** Fetches the configuration document and saves it as a file with the gateway file name. */
  const download = async () => {
    setExporting(true);
    try {
      /** Configuration document without secret values and client tokens. */
      const document = await queryClient.fetchQuery({
        ...getExportConfigQueryOptions(),
        // Each click exports the current configuration and keeps no copy in the cache.
        staleTime: 0,
        gcTime: 0,
      });
      /** JSON file of the document. */
      const blob = new Blob([`${JSON.stringify(document, null, 2)}\n`], {
        type: "application/json",
      });
      /** Temporary link that starts the download. */
      const link = window.document.createElement("a");
      link.href = URL.createObjectURL(blob);
      link.download = `signalbox-config-${document.exportedAt.slice(0, 10)}.json`;
      link.click();
      URL.revokeObjectURL(link.href);
    } catch (error) {
      toast.error(`Export failed. ${error instanceof Error ? error.message : String(error)}`);
    } finally {
      setExporting(false);
    }
  };
  return (
    <>
      <ActionRow
        label="Export configuration"
        hint="Secret values and client tokens are not included."
      >
        <Button
          type="button"
          variant="outline"
          aria-label="Export configuration"
          data-testid="export-config"
          disabled={exporting}
          onClick={() => void download()}
        >
          Export
        </Button>
      </ActionRow>
      <ActionRow label="Import configuration">
        <Button
          type="button"
          variant="outline"
          aria-label="Import configuration"
          data-testid="import-config"
          onClick={() => setImporting(true)}
        >
          Import
        </Button>
      </ActionRow>
      {importing ? <ImportDialog onClose={() => setImporting(false)} /> : null}
    </>
  );
}

/**
 * Data form: the payload capture and Prometheus metrics switches, the metrics endpoint while
 * metrics are on, the configuration export and import rows, and the backup row in one inset
 * group, then the save bar. Export and Import act at once; the save bar saves only the switches.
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
        <ConfigRows />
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
