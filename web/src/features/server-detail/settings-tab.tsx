import { useStore } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import {
  getGetServerQueryKey,
  getListServersQueryKey,
  useGetDockerStatus,
  useGetSettings,
  useRestartServer,
  useUpdateServer,
} from "@/api/gen/signalbox";
import { reportFailure, reportSubmitError } from "@/api/submit-error";
import { FormActionBar } from "@/components/form-action-bar";
import { FormRoot } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import { ConfigurationFields } from "@/features/wizard/configuration-fields";
import { IdentityFields } from "@/features/wizard/identity-fields";
import {
  buildTestBody,
  buildUpdateBody,
  formFromServer,
  type ServerFormValues,
  validateStep,
} from "@/features/wizard/server-form";
import { TestPanel } from "@/features/wizard/test-panel";
import { useServerForm, useStepErrors } from "@/features/wizard/use-server-form";
import { useServerTest } from "@/features/wizard/use-server-test";
import type { ServerTabProps } from "./server-tab-props";
import { SignInSection, usesOAuth } from "./sign-in";

/**
 * Settings tab: the wizard configuration and identity fields in cards, as one form with the shared save bar
 * and "Save and restart" (TDS 6), then the "Connection test" section. The test runs the current
 * field values, saved or not, and shows its steps and result under its button. A stored OAuth
 * server also gets the Sign-in section.
 */
export function SettingsTab({ server }: ServerTabProps) {
  /** Query client that refreshes the server after a save. */
  const queryClient = useQueryClient();
  /** Docker status for the mount hint. */
  const docker = useGetDockerStatus();
  /** Mutation that saves the server. */
  const update = useUpdateServer();
  /** Mutation that restarts the server after a save. */
  const restart = useRestartServer();
  /** Form state, started from the stored server; a submit saves, and restarts on request. */
  const form = useServerForm(formFromServer(server), (values, restart) => save(values, restart));
  /** Form element, which holds the controls that can be invalid. */
  const formElement = useRef<HTMLFormElement>(null);
  /** Messages of both field groups after Save or Test, and of the last rejected request. */
  const { errors, reveal, showApiErrors } = useStepErrors(
    form,
    (values) => ({ ...validateStep(values, 2, []), ...validateStep(values, 3, []) }),
    formElement,
  );
  /** Settings with the tool name separator for the long-name check of the test. */
  const settings = useGetSettings();
  /** Connection test run of the current field values. */
  const test = useServerTest();
  /** Section with the test result, which a new run scrolls into view. */
  const testSection = useRef<HTMLElement>(null);
  /** JSON of the last test request; the result hides when the fields no longer match it. */
  const [testedBody, setTestedBody] = useState("");
  /**
   * True while "Save and restart" runs, so that button shows the busy state and Save does not.
   */
  const [restarting, setRestarting] = useState(false);
  /** True while the form has no unsaved changes. */
  const pristine = useStore(form.store, (state) => state.isDefaultValue);
  /** True while a save runs. */
  const saving = useStore(form.store, (state) => state.isSubmitting);

  // Leaving the tab closes a running test stream, which stops the test on the server.
  useEffect(() => test.abort, [test.abort]);

  /** Validates the fields, starts a test of their current values, and shows its result. */
  const runTest = () => {
    if (!reveal()) {
      return;
    }
    /** Request of this run, kept to detect field changes after it. */
    const body = buildTestBody(form.state.values);
    setTestedBody(JSON.stringify(body));
    test.start(body, showApiErrors);
    requestAnimationFrame(() => testSection.current?.scrollIntoView({ block: "nearest" }));
  };

  /**
   * Validates, saves, and optionally restarts the server. The form resets to the saved values only
   * after the restart ends, so the save bar stays busy while it runs. A failed restart after a good
   * save reports the restart failure and keeps the saved values as the new form state.
   */
  const save = async (values: ServerFormValues, restartAfter: boolean) => {
    if (!reveal()) {
      return;
    }
    /** Server that the API returns after the change. */
    let saved: Awaited<ReturnType<typeof update.mutateAsync>>;
    try {
      saved = await update.mutateAsync({
        id: server.id,
        data: buildUpdateBody(values, server.enabled),
      });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: getGetServerQueryKey(server.id) }),
        queryClient.invalidateQueries({ queryKey: getListServersQueryKey() }),
      ]);
    } catch (error) {
      reportSubmitError(error, "Save", undefined, { onUnmatched: showApiErrors });
      return;
    }
    try {
      if (restartAfter) {
        await restart.mutateAsync({ id: server.id });
      }
      toast.success(restartAfter ? "Server saved and restarted." : "Server saved.");
    } catch (error) {
      reportFailure(error, "Server saved. Restart");
    } finally {
      form.reset(formFromServer(saved));
    }
  };

  return (
    <FormRoot ref={formElement} form={form} className="grid max-w-2xl gap-6">
      <section className="grid gap-2.5" aria-labelledby="settings-config-heading" inert={saving}>
        <h2 id="settings-config-heading" className="sb-heading">
          Configuration
        </h2>
        <div className="sb-surface p-4">
          <ConfigurationFields form={form} errors={errors} dockerMode={docker.data?.mode ?? ""} />
        </div>
      </section>
      {usesOAuth(server) ? <SignInSection server={server} /> : null}
      <section className="grid gap-2.5" aria-labelledby="settings-identity-heading" inert={saving}>
        <h2 id="settings-identity-heading" className="sb-heading">
          Identity
        </h2>
        <div className="sb-surface p-4">
          <IdentityFields
            form={form}
            errors={errors}
            existing
            iconSrc={server.capabilities.iconSrc}
          />
        </div>
      </section>
      <section
        ref={testSection}
        className="grid scroll-mb-20 gap-2.5"
        aria-labelledby="settings-test-heading"
      >
        <h2 id="settings-test-heading" className="sb-heading">
          Connection test
        </h2>
        <div className="sb-surface flex flex-wrap items-center justify-between gap-3 px-4 py-3">
          <p className="text-ink-2">Tests the values in the fields, saved or not.</p>
          <Button
            type="button"
            variant="outline"
            busy={test.state.phase === "running"}
            onClick={runTest}
          >
            Test connection
          </Button>
        </div>
        <form.Subscribe selector={(state) => JSON.stringify(buildTestBody(state.values))}>
          {(body) =>
            test.state.phase !== "idle" && body === testedBody ? (
              <TestPanel
                state={test.state}
                slug={server.slug}
                separator={settings.data?.toolSeparator ?? "__"}
                remote={server.spec.kind === "remote"}
              />
            ) : null
          }
        </form.Subscribe>
      </section>
      <FormActionBar
        form={form}
        submitBusy={restarting ? false : undefined}
        extraActions={
          // A disabled server does not run, so it has nothing to restart.
          server.enabled ? (
            <Button
              type="button"
              variant="outline"
              busy={restarting}
              aria-disabled={pristine || saving}
              onClick={async () => {
                setRestarting(true);
                await form.handleSubmit({ restart: true });
                setRestarting(false);
              }}
            >
              Save and restart
            </Button>
          ) : null
        }
      />
    </FormRoot>
  );
}
