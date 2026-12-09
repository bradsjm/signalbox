import { useForm } from "@tanstack/react-form";
import { useState } from "react";
import { type SettingsPatchToolSeparator, useGetSettings } from "@/api/gen/signalbox";
import {
  UpdateSettingsBody,
  updateSettingsBodyDefaultCallTimeoutMsMax,
  updateSettingsBodyDefaultCallTimeoutMsMin,
} from "@/api/gen/signalbox.zod";
import { errorText, FieldShell } from "@/components/field-shell";
import { FormActionBar } from "@/components/form-action-bar";
import { LoadError } from "@/components/load-error";
import { submitForm } from "@/components/submit-form";
import { Input } from "@/components/ui/input";
import { NumberStepper } from "@/components/ui/number-field";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { zodCheck } from "@/lib/zod-check";
import { InsetBlock, InsetField } from "./inset-rows";
import { type SettingsFormProps, useSaveSettings } from "./use-save-settings";

/** Segmented options for the exposed tool-name separator. */
const SEPARATOR_OPTIONS: SegmentedOption<"__" | "-">[] = [
  { value: "__", label: "server__tool" },
  { value: "-", label: "server-tool" },
];

/** Number format of the call timeout stepper: whole seconds. */
const SECONDS_FORMAT: Intl.NumberFormatOptions = { maximumFractionDigits: 0 };

/** Message that a public URL with the wrong format shows. */
const URL_MESSAGE = "Enter a full URL that starts with http:// or https://.";

/** Smallest default call timeout in seconds. */
const MIN_SECONDS = updateSettingsBodyDefaultCallTimeoutMsMin / 1000;

/** Largest default call timeout in seconds. */
const MAX_SECONDS = updateSettingsBodyDefaultCallTimeoutMsMax / 1000;

/** Checks the call timeout field: a whole number of seconds inside the API limits. */
function checkSeconds({ value }: { value: string }): string | undefined {
  /** Parsed number of seconds; NaN for an empty or non-numeric text. */
  const seconds = Number(value);
  return value.trim() !== "" &&
    Number.isInteger(seconds) &&
    seconds >= MIN_SECONDS &&
    seconds <= MAX_SECONDS
    ? undefined
    : `Enter a whole number from ${MIN_SECONDS} to ${MAX_SECONDS}.`;
}

/** Splits the hosts text into trimmed, non-empty lines. */
function parseHosts(text: string): string[] {
  return text
    .split("\n")
    .map((line) => line.trim())
    .filter((line) => line !== "");
}

/**
 * Returns the one-based textarea line of the host at `index` in the list that `parseHosts`
 * returns; the API reports the index of that list, which skips blank lines.
 */
export function hostLineNumber(text: string, index: number): number {
  /** One-based textarea line numbers of the non-blank lines, in order. */
  const lineNumbers = text.split("\n").flatMap((line, at) => (line.trim() === "" ? [] : [at + 1]));
  return lineNumbers[index] ?? index + 1;
}

/**
 * Picks the error text of the hosts field: the whole-field error, or the first per-line error
 * (`extraAllowedHosts[2]`) prefixed with its line number. The API index counts the non-blank
 * lines that `parseHosts` keeps, so it is mapped back to the line number in the raw text.
 */
function hostsError(errors: Record<string, string>, text: string): string | undefined {
  if (errors.extraAllowedHosts) {
    return errors.extraAllowedHosts;
  }
  /** First per-line error key. */
  const key = Object.keys(errors).find((name) => name.startsWith("extraAllowedHosts["));
  if (key === undefined) {
    return undefined;
  }
  /** Zero-based line index inside the key. */
  const index = Number(key.slice("extraAllowedHosts[".length, -1));
  return `Line ${hostLineNumber(text, index)}: ${errors[key]}`;
}

/** General settings form: public URL, tool name separator, extra allowed hosts, call timeout. */
function GeneralForm({ settings }: SettingsFormProps) {
  /** Save function and pending state of the settings update. */
  const { save, saving } = useSaveSettings();
  /** Field errors that the API returned for the last save, by field name. */
  const [serverErrors, setServerErrors] = useState<Record<string, string>>({});
  /** Form state; the values start from the saved settings. */
  const form = useForm({
    defaultValues: {
      publicURL: settings.publicURL,
      toolSeparator: settings.toolSeparator as string,
      extraAllowedHosts: (settings.extraAllowedHosts ?? []).join("\n"),
      timeoutSeconds: String(settings.defaultCallTimeoutMs / 1000),
    },
    onSubmit: async ({ value }) => {
      setServerErrors({});
      await save(
        {
          publicURL: value.publicURL,
          toolSeparator: value.toolSeparator as SettingsPatchToolSeparator,
          extraAllowedHosts: parseHosts(value.extraAllowedHosts),
          defaultCallTimeoutMs: Number(value.timeoutSeconds) * 1000,
        },
        setServerErrors,
      );
    },
  });

  return (
    <form noValidate className="grid max-w-2xl gap-4" onSubmit={(event) => submitForm(event, form)}>
      <div className="sb-inset-group">
        <InsetBlock>
          <form.Field
            name="publicURL"
            validators={{
              onChange: zodCheck(UpdateSettingsBody.shape.publicURL, URL_MESSAGE),
              onSubmit: zodCheck(UpdateSettingsBody.shape.publicURL, URL_MESSAGE),
            }}
          >
            {(field) => (
              <FieldShell
                id="general-public-url"
                label="Public URL"
                error={
                  (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                  serverErrors.publicURL
                }
              >
                {(props) => (
                  <Input
                    {...props}
                    name="publicURL"
                    type="url"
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
        </InsetBlock>
        <form.Field name="toolSeparator">
          {(field) => (
            <InsetField
              id="general-separator"
              label="Tool name separator"
              hint="Changes every exposed tool name. Connected clients get the new names after they reconnect."
              error={serverErrors.toolSeparator}
            >
              {(props) => (
                <SegmentedControl
                  id={props.id}
                  aria-label="Tool name separator"
                  aria-describedby={props["aria-describedby"]}
                  aria-invalid={props["aria-invalid"]}
                  options={SEPARATOR_OPTIONS}
                  value={field.state.value as "__" | "-"}
                  onValueChange={(next) => {
                    setServerErrors({});
                    field.handleChange(next);
                  }}
                />
              )}
            </InsetField>
          )}
        </form.Field>
        <InsetBlock>
          <form.Field name="extraAllowedHosts">
            {(field) => (
              <FieldShell
                id="general-hosts"
                label="Extra allowed hosts"
                hint="Host names or IP addresses that may serve the UI and the API, without scheme or port."
                error={hostsError(serverErrors, field.state.value)}
              >
                {(props) => (
                  <Textarea
                    {...props}
                    name="extraAllowedHosts"
                    rows={4}
                    autoCapitalize="none"
                    spellCheck={false}
                    className="font-mono"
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
        </InsetBlock>
        <form.Field
          name="timeoutSeconds"
          validators={{ onChange: checkSeconds, onSubmit: checkSeconds }}
        >
          {(field) => (
            <InsetField
              id="general-timeout"
              label="Default call timeout"
              hint="Applies to servers without their own call timeout."
              error={
                (field.state.meta.isTouched ? errorText(field.state.meta.errors) : undefined) ??
                serverErrors.defaultCallTimeoutMs
              }
            >
              {(props) => (
                <NumberStepper
                  id={props.id}
                  aria-invalid={props["aria-invalid"]}
                  aria-describedby={props["aria-describedby"]}
                  min={MIN_SECONDS}
                  max={MAX_SECONDS}
                  step={1}
                  largeStep={10}
                  format={SECONDS_FORMAT}
                  unit="s"
                  value={
                    field.state.value.trim() === ""
                      ? null
                      : Number.isFinite(Number(field.state.value))
                        ? Number(field.state.value)
                        : null
                  }
                  onValueChange={(next) => {
                    setServerErrors({});
                    field.handleChange(next === null ? "" : String(next));
                  }}
                />
              )}
            </InsetField>
          )}
        </form.Field>
      </div>
      <form.Subscribe selector={(state) => !state.isDefaultValue}>
        {(dirty) => (
          <FormActionBar
            dirty={dirty}
            saving={saving}
            onCancel={() => {
              setServerErrors({});
              form.reset();
            }}
          />
        )}
      </form.Subscribe>
    </form>
  );
}

/** General tab: loads the settings and renders the form; it remounts the form after a save. */
export function GeneralTab() {
  /** Current settings. */
  const settings = useGetSettings();
  if (!settings.data) {
    return settings.isError ? (
      <LoadError queries={[settings]} className="max-w-2xl" />
    ) : (
      <Skeleton className="h-96 max-w-2xl" />
    );
  }
  return <GeneralForm key={JSON.stringify(settings.data)} settings={settings.data} />;
}
