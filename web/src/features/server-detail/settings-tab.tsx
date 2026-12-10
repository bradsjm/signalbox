import { useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { fieldErrors } from "@/api/form-errors";
import {
  getGetServerQueryKey,
  getListServersQueryKey,
  useGetDockerStatus,
  useGetSettings,
  useRestartServer,
  useUpdateServer,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import { FormActionBar } from "@/components/form-action-bar";
import { Button } from "@/components/ui/button";
import { ConfigurationFields } from "@/features/wizard/configuration-fields";
import { IdentityFields } from "@/features/wizard/identity-fields";
import {
  buildTestBody,
  buildUpdateBody,
  formFieldName,
  formFromServer,
  type ServerFormValues,
  validateStep,
} from "@/features/wizard/server-form";
import { TestPanel } from "@/features/wizard/test-panel";
import {
  focusFirstInvalid,
  useFieldErrors,
  useServerForm,
} from "@/features/wizard/use-server-form";
import { useServerTest } from "@/features/wizard/use-server-test";
import type { ServerTabProps } from "./server-tab-props";
import { SignInSection, usesOAuth } from "./sign-in";

/**
 * Settings tab: the wizard configuration and identity fields as one form, with the shared save
 * bar that adds Test connection and Save and restart (TDS 6). The test runs the current field
 * values, saved or not, and shows its steps and result below the fields. A stored OAuth server
 * also gets the Sign-in section.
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
  /** Form state, started from the stored server. */
  const form = useServerForm(formFromServer(server));
  /** Error messages by form field. */
  const { errors, setErrors, clear } = useFieldErrors();
  /** True while a save runs. */
  const [saving, setSaving] = useState(false);
  /** Settings with the tool name separator for the long-name check of the test. */
  const settings = useGetSettings();
  /** Connection test run of the current field values. */
  const test = useServerTest();
  /** Section with the test result, which a new run scrolls into view. */
  const testSection = useRef<HTMLElement>(null);
  /** JSON of the last test request; the result hides when the fields no longer match it. */
  const [testedBody, setTestedBody] = useState("");
  /** Navigation function for the login redirect of an expired session. */
  const navigate = useNavigate();
  /** Current location, which the login redirect returns to. */
  const location = useLocation();

  // Leaving the tab closes a running test stream, which stops the test on the server.
  useEffect(() => test.abort, [test.abort]);

  // A 401 from the test request sends the user to the login page, as the query cache handler does.
  // Field errors mark their fields. Any other problem stays in the test panel, which shows it.
  const problem = test.state.problem;
  // biome-ignore lint/correctness/useExhaustiveDependencies: the problem object is the trigger
  useEffect(() => {
    if (!problem) {
      return;
    }
    if (problem.status === 401) {
      void navigate({ to: "/login", search: { redirect: location.href }, ignoreBlocker: true });
      return;
    }
    /** Field messages of the problem by form field name. */
    const mapped = Object.entries(fieldErrors(problem.problem)).map(
      ([key, message]) => [formFieldName(key), message] as const,
    );
    if (mapped.length > 0) {
      setErrors(Object.fromEntries(mapped));
      focusFirstInvalid("main");
    }
  }, [problem]);

  /**
   * Validates both field groups, marks the invalid fields, and focuses the first one. Returns
   * true when every field is valid.
   */
  const validate = (values: ServerFormValues) => {
    /** Messages of both field groups; the slug cannot clash because it stays. */
    const found = { ...validateStep(values, 2, []), ...validateStep(values, 3, []) };
    delete found.slug;
    setErrors(found);
    if (Object.keys(found).length > 0) {
      focusFirstInvalid("main");
      return false;
    }
    return true;
  };

  /** Validates the fields, starts a test of their current values, and shows its section. */
  const runTest = () => {
    /** Values of every field. */
    const values = form.state.values;
    if (!validate(values)) {
      return;
    }
    /** Request of this run, kept to detect field changes after it. */
    const body = buildTestBody(values);
    setTestedBody(JSON.stringify(body));
    test.start(body);
    requestAnimationFrame(() => testSection.current?.scrollIntoView({ block: "nearest" }));
  };

  /**
   * Validates, saves, and optionally restarts the server. A failed restart after a good save
   * reports the restart failure and keeps the saved values as the new form state.
   */
  const save = async (restartAfter: boolean) => {
    /** Values of every field. */
    const values = form.state.values;
    if (!validate(values)) {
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
        <h2 id="settings-config-heading" className="sb-heading">
          Configuration
        </h2>
        <ConfigurationFields
          form={form}
          errors={errors}
          clear={clear}
          dockerMode={docker.data?.mode ?? ""}
        />
      </section>
      {usesOAuth(server) ? <SignInSection server={server} /> : null}
      <section className="grid gap-4" aria-labelledby="settings-identity-heading">
        <h2 id="settings-identity-heading" className="sb-heading">
          Identity
        </h2>
        <IdentityFields form={form} errors={errors} clear={clear} existing />
      </section>
      {test.state.phase === "idle" ? null : (
        <form.Subscribe selector={(state) => state.values}>
          {(values) =>
            JSON.stringify(buildTestBody(values)) === testedBody ? (
              <section
                ref={testSection}
                className="grid scroll-mb-20 gap-4"
                aria-labelledby="settings-test-heading"
              >
                <h2 id="settings-test-heading" className="sb-heading">
                  Connection test
                </h2>
                <TestPanel
                  state={test.state}
                  slug={server.slug}
                  separator={settings.data?.toolSeparator ?? "__"}
                  remote={server.spec.kind === "remote"}
                />
              </section>
            ) : null
          }
        </form.Subscribe>
      )}
      <form.Subscribe selector={(state) => state.isDefaultValue}>
        {(pristine) => (
          <FormActionBar
            dirty={!pristine}
            saving={saving}
            onCancel={() => {
              form.reset();
              setErrors({});
            }}
            extraActions={
              <>
                <Button type="button" variant="outline" disabled={saving} onClick={runTest}>
                  Test connection
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={pristine || saving || !server.enabled}
                  onClick={() => void save(true)}
                >
                  Save and restart
                </Button>
              </>
            }
          />
        )}
      </form.Subscribe>
    </form>
  );
}
