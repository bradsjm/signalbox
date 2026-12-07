import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import {
  getGetServerQueryKey,
  getListServersQueryKey,
  useGetDockerStatus,
  useRestartServer,
  useUpdateServer,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import { Button } from "@/components/ui/button";
import { ConfigurationFields } from "@/features/wizard/configuration-fields";
import { IdentityFields } from "@/features/wizard/identity-fields";
import {
  buildUpdateBody,
  formFieldName,
  formFromServer,
  validateStep,
} from "@/features/wizard/server-form";
import {
  focusFirstInvalid,
  useFieldErrors,
  useServerForm,
} from "@/features/wizard/use-server-form";
import type { ServerTabProps } from "./server-tab-props";

/** Settings tab: the wizard configuration and identity fields as one form with a save footer. */
export function SettingsTab({ server }: ServerTabProps) {
  /** Query client that refreshes the server after a save. */
  const queryClient = useQueryClient();
  /** Docker status for the mount hint. */
  const docker = useGetDockerStatus();
  /** Mutation that saves the server. */
  const update = useUpdateServer();
  /** Mutation that restarts the server after a save. */
  const restart = useRestartServer();
  /** Form state, started from the stored server. */
  const form = useServerForm(formFromServer(server));
  /** Error messages by form field. */
  const { errors, setErrors, clear } = useFieldErrors();
  /** True while a save runs. */
  const [saving, setSaving] = useState(false);

  /**
   * Validates, saves, and optionally restarts the server. A failed restart after a good save
   * reports the restart failure and keeps the saved values as the new form state.
   */
  const save = async (restartAfter: boolean) => {
    /** Values of every field. */
    const values = form.state.values;
    /** Messages of both field groups; the slug cannot clash because it stays. */
    const found = { ...validateStep(values, 2, []), ...validateStep(values, 3, []) };
    delete found.slug;
    setErrors(found);
    if (Object.keys(found).length > 0) {
      focusFirstInvalid("main");
      return;
    }
    setSaving(true);
    try {
      try {
        /** Server that the API returns after the change. */
        const saved = await update.mutateAsync({
          id: server.id,
          data: buildUpdateBody(values, server.enabled),
        });
        form.reset(formFromServer(saved));
        await Promise.all([
          queryClient.invalidateQueries({ queryKey: getGetServerQueryKey(server.id) }),
          queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
        ]);
      } catch (error) {
        reportSubmitError(error, "Save", (mapped) => {
          setErrors(
            Object.fromEntries(
              Object.entries(mapped).map(([key, message]) => [formFieldName(key), message]),
            ),
          );
          focusFirstInvalid("main");
        });
        return;
      }
      if (restartAfter && server.enabled) {
        try {
          await restart.mutateAsync({ id: server.id });
        } catch (error) {
          toast.error(
            `Server saved. Restart failed. ${error instanceof Error ? error.message : String(error)}`,
          );
          return;
        }
      }
      toast.success(restartAfter ? "Server saved and restarted." : "Server saved.");
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      noValidate
      className="grid max-w-3xl gap-8"
      onSubmit={(event) => {
        event.preventDefault();
        void save(false);
      }}
    >
      <section className="grid gap-4" aria-labelledby="settings-config-heading">
        <h2 id="settings-config-heading" className="text-lg font-medium">
          Configuration
        </h2>
        <ConfigurationFields
          form={form}
          errors={errors}
          clear={clear}
          dockerMode={docker.data?.mode ?? ""}
        />
      </section>
      <section className="grid gap-4" aria-labelledby="settings-identity-heading">
        <h2 id="settings-identity-heading" className="text-lg font-medium">
          Identity
        </h2>
        <IdentityFields form={form} errors={errors} clear={clear} existing />
      </section>
      <form.Subscribe selector={(state) => state.isDefaultValue}>
        {(pristine) => (
          <div className="sticky bottom-0 flex items-center justify-end gap-2 border-t bg-background py-3">
            {pristine ? null : (
              <span className="mr-auto text-sm text-muted-foreground">Unsaved changes</span>
            )}
            <Button
              type="button"
              variant="outline"
              disabled={pristine || saving}
              onClick={() => {
                form.reset();
                setErrors({});
              }}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={pristine || saving}>
              Save
            </Button>
            <Button
              type="button"
              disabled={pristine || saving || !server.enabled}
              onClick={() => void save(true)}
            >
              Save and restart
            </Button>
          </div>
        )}
      </form.Subscribe>
    </form>
  );
}
