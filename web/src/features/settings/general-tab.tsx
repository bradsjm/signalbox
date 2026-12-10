import { useForm, useStore } from "@tanstack/react-form";
import type { Settings, SettingsPatchToolSeparator } from "@/api/gen/signalbox";
import {
  UpdateSettingsBody,
  updateSettingsBodyDefaultCallTimeoutMsMax,
  updateSettingsBodyDefaultCallTimeoutMsMin,
} from "@/api/gen/signalbox.zod";
import { FormActionBar } from "@/components/form-action-bar";
import { SegmentedField, StepperField, TextareaField, TextField } from "@/components/form-fields";
import { FormRoot } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import type { SegmentedOption } from "@/components/ui/segmented-control";
import { zodCheck } from "@/lib/zod-check";
import { CautionLine, InsetBlock } from "./inset-rows";
import { type SettingsFormProps, SettingsGate, useSaveSettings } from "./use-save-settings";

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
 * Returns the lower-case host name of a URL or host text without scheme, port, path, and IPv6
 * brackets, as the Host check compares it; text that gives no plain host name comes back unchanged.
 */
function hostOf(text: string): string {
  try {
    /** Host name of the text read as a URL; a browser can percent-encode a bad character. */
    const host = new URL(text.includes("://") ? text : `http://${text}`).hostname;
    return /^[\w.-]+$|^\[[\da-f:.]+\]$/i.test(host) ? host.replace(/^\[|\]$/g, "") : text;
  } catch {
    return text;
  }
}

/**
 * Normalizes the hosts text: each line becomes its host name (`hostOf`), and blank and repeated
 * lines go. A line that does not parse stays as typed, so the save reports its line.
 */
export function normalizeHosts(text: string): string {
  return [...new Set(parseHosts(text).map(hostOf))].join("\n");
}

/**
 * Maps an API error location to its form field: the call timeout to the seconds field, and a host
 * (`extraAllowedHosts[2]`) to the hosts field with its line number. The field normalizes on blur,
 * which removes blank lines before any save, so the API index is the line index.
 */
function errorField(key: string, message: string): [string, string] {
  if (key === "defaultCallTimeoutMs") {
    return ["timeoutSeconds", message];
  }
  if (key.startsWith("extraAllowedHosts[")) {
    return ["extraAllowedHosts", `Line ${Number(key.replace(/\D/g, "")) + 1}: ${message}`];
  }
  return [key, message];
}

/** Returns the form values of the saved settings. */
function generalValues(settings: Settings) {
  return {
    publicURL: settings.publicURL,
    toolSeparator: settings.toolSeparator as string,
    extraAllowedHosts: (settings.extraAllowedHosts ?? []).join("\n"),
    timeoutSeconds: String(settings.defaultCallTimeoutMs / 1000),
  };
}

/** General settings form: public URL, tool name separator, extra allowed hosts, call timeout. */
function GeneralForm({ settings }: SettingsFormProps) {
  /** Save function of the settings update. */
  const { save } = useSaveSettings();
  /** Host name of the address that the admin uses now, as the Host check compares it. */
  const currentHost = hostOf(window.location.host);
  /** Form state; the values start from the saved settings. */
  const form = useForm({
    defaultValues: generalValues(settings),
    onSubmit: async ({ value }) => {
      /** Settings after the save, or undefined when it failed. */
      const saved = await save(
        {
          publicURL: value.publicURL,
          toolSeparator: value.toolSeparator as SettingsPatchToolSeparator,
          extraAllowedHosts: parseHosts(value.extraAllowedHosts),
          defaultCallTimeoutMs: Number(value.timeoutSeconds) * 1000,
        },
        form,
        { rename: errorField },
      );
      if (saved) {
        form.reset(generalValues(saved));
      }
    },
  });
  /** True when the public URL or the extra hosts keep the address that the admin uses now. */
  const keepsHost = useStore(
    form.store,
    ({ values }) =>
      hostOf(values.publicURL) === currentHost ||
      normalizeHosts(values.extraAllowedHosts).split("\n").includes(currentHost),
  );

  return (
    <FormRoot form={form} className="grid max-w-2xl gap-4">
      <div className="sb-inset-group">
        <InsetBlock>
          <form.Field
            name="publicURL"
            validators={{
              onChange: zodCheck(UpdateSettingsBody.shape.publicURL, URL_MESSAGE),
            }}
          >
            {(field) => (
              <TextField
                field={field}
                id="general-public-url"
                label="Public URL"
                hint="Clients connect to this address. The setup snippets use it."
                type="url"
                autoCapitalize="none"
                spellCheck={false}
              />
            )}
          </form.Field>
        </InsetBlock>
        <form.Field name="toolSeparator">
          {(field) => (
            <SegmentedField
              field={field}
              id="general-separator"
              label="Tool name separator"
              hint="Changes every exposed tool name. Connected clients get the new names after they reconnect."
              inset
              options={SEPARATOR_OPTIONS}
            />
          )}
        </form.Field>
        <InsetBlock>
          <form.Field
            name="extraAllowedHosts"
            listeners={{
              onBlur: ({ value, fieldApi }) =>
                fieldApi.setValue(normalizeHosts(value), { dontRunListeners: true }),
            }}
          >
            {(field) => (
              <TextareaField
                field={field}
                id="general-hosts"
                label="Extra allowed hosts"
                hint="One host name or IP address per line, in addition to the public URL host."
                optional
                rows={4}
                autoCapitalize="none"
                spellCheck={false}
                className="font-mono"
                onPaste={(event) => {
                  /** Text and selection of the textarea that receives the paste. */
                  const { value, selectionStart, selectionEnd } = event.currentTarget;
                  event.preventDefault();
                  field.handleChange(
                    normalizeHosts(
                      value.slice(0, selectionStart) +
                        event.clipboardData.getData("text") +
                        value.slice(selectionEnd),
                    ),
                  );
                }}
              />
            )}
          </form.Field>
          {keepsHost ? null : (
            <p className="mt-2">
              <CautionLine>
                You use <span className="font-mono">{currentHost}</span> now. Add it to Extra
                allowed hosts to keep access.{" "}
                <Button
                  type="button"
                  variant="outline"
                  size="xs"
                  onClick={() => {
                    form.setFieldValue("extraAllowedHosts", (hosts) => `${hosts}\n${currentHost}`);
                    // The caution and its button go, so the focus moves to the changed list.
                    document.getElementById("general-hosts")?.focus();
                  }}
                >
                  Add
                </Button>
              </CautionLine>
            </p>
          )}
        </InsetBlock>
        <form.Field name="timeoutSeconds" validators={{ onChange: checkSeconds }}>
          {(field) => (
            <StepperField
              field={field}
              id="general-timeout"
              label="Default call timeout"
              hint="Applies to servers without their own call timeout."
              inset
              min={MIN_SECONDS}
              max={MAX_SECONDS}
              step={1}
              largeStep={10}
              format={SECONDS_FORMAT}
              unit="s"
            />
          )}
        </form.Field>
      </div>
      <FormActionBar form={form} />
    </FormRoot>
  );
}

/** General tab: the general settings form once the settings load. */
export function GeneralTab() {
  return (
    <SettingsGate skeletonClassName="h-96">
      {(settings) => <GeneralForm settings={settings} />}
    </SettingsGate>
  );
}
