import { useForm } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { getExportConfigQueryOptions } from "@/api/gen/signalbox";
import { reportFailure } from "@/api/submit-error";
import { CopyButton } from "@/components/copy-button";
import { InsetField } from "@/components/field-shell";
import { FormActionBar } from "@/components/form-action-bar";
import { SwitchField } from "@/components/form-fields";
import { FormRoot } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { ImportDialog } from "./import-dialog";
import { type SettingsFormProps, SettingsGate, useSaveSettings } from "./use-save-settings";

/**
 * Configuration group, outside the save form because its buttons act at once: Export downloads
 * the configuration document as a JSON file, Import opens the import dialog, and the backup note.
 * Each row label names its button.
 */
function ConfigSection() {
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
      reportFailure(error, "Export");
    } finally {
      setExporting(false);
    }
  };
  return (
    <section aria-labelledby="data-config-heading" className="grid max-w-2xl gap-2">
      <h2 id="data-config-heading" className="sb-heading px-1">
        Configuration
      </h2>
      <div className="sb-inset-group">
        <InsetField
          id="data-export"
          label="Export configuration"
          hint="Secret values and client tokens are not included."
          group
        >
          {(link) => (
            <Button
              {...link}
              type="button"
              variant="outline"
              data-testid="export-config"
              busy={exporting}
              onClick={() => void download()}
            >
              Export
            </Button>
          )}
        </InsetField>
        <InsetField id="data-import" label="Import configuration" group>
          {(link) => (
            <Button
              {...link}
              type="button"
              variant="outline"
              data-testid="import-config"
              onClick={() => setImporting(true)}
            >
              Import
            </Button>
          )}
        </InsetField>
        <div className="sb-inset-row grid gap-0.5 px-4 py-3">
          <p className="text-sm font-medium">Backup</p>
          <p className="text-xs text-muted-foreground">
            Copy the /data volume. Keep SIGNALBOX_MASTER_KEY in a separate place.
          </p>
        </div>
      </div>
      {importing ? <ImportDialog onClose={() => setImporting(false)} /> : null}
    </section>
  );
}

/**
 * Data form: the payload capture and Prometheus metrics switches and the metrics endpoint while
 * metrics are on, then the save bar.
 */
function DataForm({ settings }: SettingsFormProps) {
  /** Save function of the settings update. */
  const { save } = useSaveSettings();
  /** Form state; the values start from the saved flags. */
  const form = useForm({
    defaultValues: {
      payloadCapture: settings.payloadCapture,
      metricsEnabled: settings.metricsEnabled,
    },
    onSubmit: async ({ value }) => {
      /** Settings after the save, or undefined when it failed. */
      const saved = await save(value, form);
      if (saved) {
        form.reset({ payloadCapture: saved.payloadCapture, metricsEnabled: saved.metricsEnabled });
      }
    },
  });
  /** Metrics endpoint URL; the gateway serves it while the saved setting is on. */
  const metricsURL = `${settings.publicURL.replace(/\/+$/, "")}/metrics`;
  return (
    <FormRoot form={form} className="grid max-w-2xl gap-4">
      <div className="sb-inset-group">
        <form.Field name="payloadCapture">
          {(field) => (
            <SwitchField
              field={field}
              id="data-payload-capture"
              label="Payload capture"
              hint="Stores tool arguments and results in the database. Profiles with Signalbox tools can read them."
              data-testid="payload-capture"
            />
          )}
        </form.Field>
        <form.Field name="metricsEnabled">
          {(field) => (
            <SwitchField
              field={field}
              id="data-metrics-enabled"
              label="Prometheus metrics"
              hint="Serves metrics at /metrics without authentication."
            />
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
      </div>
      <FormActionBar form={form} />
    </FormRoot>
  );
}

/** Data tab: the data form once the settings load, then the configuration group. */
export function DataTab() {
  return (
    <div className="grid gap-8">
      <SettingsGate skeletonClassName="h-32">
        {(settings) => <DataForm settings={settings} />}
      </SettingsGate>
      <ConfigSection />
    </div>
  );
}
