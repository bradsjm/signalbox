import { ChevronRight, Plus, X } from "lucide-react";
import { useEffect, useState } from "react";
import { FieldShell } from "@/components/field-shell";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { SecretSelect } from "./secret-select";
import type { MountRow } from "./server-form";
import { fieldId, StepperField, TextField } from "./text-field";
import { TokenListEditor } from "./token-list-editor";
import type { FieldGroupProps } from "./use-server-form";
import { VarEditor } from "./var-editor";

/** Option of a `SelectField`. */
type SelectOption = {
  /** Value that the select reports when the option is chosen. */
  value: string;
  /** Visible option text. */
  label: string;
  /** True when the user cannot choose the option. */
  disabled?: boolean;
  /** Short text under the label in the list, for example why the option is disabled. */
  hint?: string;
};

/** Props of `SelectField`. */
type SelectFieldProps = {
  /** Form field name; the control id derives from it. */
  name: string;
  /** Visible label. */
  label: string;
  /** Persistent help text under the control. */
  hint?: string;
  /** Error message of the field. */
  error?: string;
  /** Selected option value. */
  value: string;
  /** Options in display order. */
  options: SelectOption[];
  /** Receives the value of the chosen option. */
  onChange: (value: string) => void;
};

/**
 * Labeled select with a hint and an error message. An option hint shows under the option label in
 * the list only; the trigger shows the label alone.
 */
function SelectField({ name, label, hint, error, value, options, onChange }: SelectFieldProps) {
  /** Label of each option by value, so the trigger does not show the option hints. */
  const labels = Object.fromEntries(options.map((option) => [option.value, option.label]));
  return (
    <FieldShell id={fieldId(name)} label={label} hint={hint} error={error}>
      {(props) => (
        <Select items={labels} value={value} onValueChange={onChange}>
          <SelectTrigger {...props} className="w-full max-w-sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {options.map((option) => (
              <SelectItem
                key={option.value}
                value={option.value}
                disabled={option.disabled}
                // The hint explains the disabled state, so it keeps full opacity to stay readable.
                className={option.hint ? "data-disabled:opacity-100" : undefined}
              >
                {option.hint ? (
                  <span className="grid">
                    <span className={option.disabled ? "text-muted-foreground" : undefined}>
                      {option.label}
                    </span>
                    <span className="text-xs text-muted-foreground">{option.hint}</span>
                  </span>
                ) : (
                  option.label
                )}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </FieldShell>
  );
}

/** Props of `SegmentedField`. */
type SegmentedFieldProps<T extends string> = {
  /** Form field name; the control id derives from it. */
  name: string;
  /** Visible label; it is also the accessible name of the radio group. */
  label: string;
  /** Persistent help text under the control. */
  hint?: string;
  /** Error message of the field. */
  error?: string;
  /** Selected option value. */
  value: T;
  /** Two to four short options in display order. */
  options: SegmentedOption<T>[];
  /** Receives the value of the chosen option. */
  onChange: (value: T) => void;
};

/** Labeled segmented control for a one-of-N choice with two to four short options. */
function SegmentedField<T extends string>({
  name,
  label,
  hint,
  error,
  value,
  options,
  onChange,
}: SegmentedFieldProps<T>) {
  return (
    <FieldShell id={fieldId(name)} label={label} hint={hint} error={error}>
      {(props) => (
        <SegmentedControl
          id={props.id}
          aria-label={label}
          aria-describedby={props["aria-describedby"]}
          aria-invalid={props["aria-invalid"]}
          options={options}
          value={value}
          onValueChange={onChange}
        />
      )}
    </FieldShell>
  );
}

/** Pattern of a valid environment variable name. */
const ENV_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Pattern of a valid header name. */
const HEADER_NAME = /^[A-Za-z0-9-]+$/;

/** Mount path rule for each Docker mode (TDS 5.4.9). */
function mountHint(mode: string): string {
  return mode === "dind"
    ? "A bind source is a path in the dind container. Mounts are read-only by default."
    : "A bind source is a path on the Docker host, not in the gateway container. Mounts are read-only by default.";
}

/** Options of the mount type control. */
const MOUNT_TYPES: SegmentedOption<MountRow["type"]>[] = [
  { value: "bind", label: "Bind" },
  { value: "volume", label: "Volume" },
];

/** Props of `MountsEditor`. */
type MountsEditorProps = {
  /** Current mount rows. */
  value: MountRow[];
  /** Receives the new rows after any change. */
  onChange: (value: MountRow[]) => void;
  /** Docker mode of the gateway; it decides the path hint. */
  mode: string;
  /** Current error messages by field name. */
  errors: Record<string, string>;
};

/** Editor for the mount rows of the Advanced section. */
function MountsEditor({ value, onChange, mode, errors }: MountsEditorProps) {
  /** Returns a copy of the rows with one row changed. */
  const patch = (index: number, change: Partial<MountRow>): MountRow[] =>
    value.map((row, i) => (i === index ? { ...row, ...change } : row));
  return (
    <fieldset className="grid gap-2">
      <legend className="text-sm font-medium">Mounts</legend>
      {value.map((row, index) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: rows have no IDs and the API reports errors by index
        <div key={index} className="flex flex-wrap items-center gap-1.5">
          <SegmentedControl
            aria-label={`Mount ${index + 1} type`}
            options={MOUNT_TYPES}
            value={row.type}
            onValueChange={(type) => onChange(patch(index, { type }))}
          />
          <Input
            aria-label={`Mount ${index + 1} source`}
            aria-invalid={Boolean(errors["spec.runtime.mounts"])}
            className="w-48 font-mono"
            autoCapitalize="none"
            spellCheck={false}
            value={row.source}
            onChange={(event) => onChange(patch(index, { source: event.target.value }))}
          />
          <Input
            aria-label={`Mount ${index + 1} target`}
            className="w-48 font-mono"
            autoCapitalize="none"
            spellCheck={false}
            value={row.target}
            onChange={(event) => onChange(patch(index, { target: event.target.value }))}
          />
          {/* biome-ignore lint/a11y/noLabelWithoutControl: the label wraps a Radix switch button */}
          <label className="flex items-center gap-1.5 text-sm">
            <Switch
              size="sm"
              checked={row.readOnly}
              onCheckedChange={(readOnly) => onChange(patch(index, { readOnly }))}
              aria-label={`Mount ${index + 1} read-only`}
            />
            Read-only
          </label>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`Remove mount ${index + 1}`}
            onClick={() => onChange(value.filter((_, i) => i !== index))}
          >
            <X />
          </Button>
        </div>
      ))}
      <div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            onChange([...value, { type: "bind", source: "", target: "", readOnly: true }])
          }
        >
          <Plus />
          Add mount
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{mountHint(mode)}</p>
      <p aria-live="polite" className="text-xs text-destructive empty:hidden">
        {errors["spec.runtime.mounts"] ?? errors["spec.runtime"]}
      </p>
    </fieldset>
  );
}

/** Props of `ConfigurationFields`. */
type ConfigurationFieldsProps = FieldGroupProps & {
  /** Docker mode of the gateway; it decides the mount path hint. */
  dockerMode: string;
};

/**
 * Step 2 fields: only the fields of the selected kind, then the environment editor for container
 * kinds or the header editor for remote servers, and the Advanced section for container kinds.
 * The server Settings tab shows the same fields.
 */
export function ConfigurationFields({ form, errors, clear, dockerMode }: ConfigurationFieldsProps) {
  /** Shared props of the text fields. */
  const group = { form, errors, clear };
  /** True while any Advanced field has an error, so the section must be visible. */
  const runtimeError = Object.keys(errors).some((key) => key.startsWith("spec.runtime"));
  /** True while the Advanced section is open; it opens for an error and stays open until closed. */
  const [advancedOpen, setAdvancedOpen] = useState(runtimeError);
  // Opens the Advanced section when an error appears in it.
  useEffect(() => {
    if (runtimeError) {
      setAdvancedOpen(true);
    }
  }, [runtimeError]);
  return (
    <form.Subscribe selector={(state) => state.values.spec}>
      {(spec) => (
        <div className="grid gap-4">
          {spec.kind === "container-stdio" || spec.kind === "container-http" ? (
            <>
              <TextField
                {...group}
                name="spec.container.image"
                label="Image"
                hint="Image reference, for example ghcr.io/acme/server:1.2."
                inputProps={{ autoCapitalize: "none", spellCheck: false, className: "font-mono" }}
              />
              <form.Field name="spec.container.command">
                {(field) => (
                  <TokenListEditor
                    label="Command override"
                    itemLabel="Command token"
                    hint="Leave empty to use the entrypoint of the image."
                    error={errors["spec.container.command"]}
                    value={field.state.value}
                    onChange={(next) => {
                      clear("spec.container.command");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
              <form.Field name="spec.container.args">
                {(field) => (
                  <TokenListEditor
                    label="Arguments"
                    itemLabel="Argument"
                    error={errors["spec.container.args"]}
                    value={field.state.value}
                    onChange={(next) => {
                      clear("spec.container.args");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
              {spec.kind === "container-http" ? (
                <div className="grid gap-4 sm:grid-cols-2">
                  <TextField
                    {...group}
                    name="spec.container.port"
                    label="Container port"
                    inputProps={{ inputMode: "numeric" }}
                  />
                  <TextField
                    {...group}
                    name="spec.container.path"
                    label="MCP path"
                    hint="Default /mcp."
                    inputProps={{
                      autoCapitalize: "none",
                      spellCheck: false,
                      className: "font-mono",
                    }}
                  />
                </div>
              ) : null}
            </>
          ) : null}
          {spec.kind === "package" ? (
            <>
              <form.Field name="spec.package.ecosystem">
                {(field) => (
                  <SegmentedField
                    name="spec.package.ecosystem"
                    label="Ecosystem"
                    hint="npm packages run with npx. PyPI packages run with uvx."
                    error={errors["spec.package.ecosystem"]}
                    value={field.state.value}
                    options={[
                      { value: "npm", label: "npm" },
                      { value: "pypi", label: "PyPI" },
                    ]}
                    onChange={(next) => {
                      clear("spec.package.ecosystem");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
              <TextField
                {...group}
                name="spec.package.name"
                label="Package name"
                inputProps={{ autoCapitalize: "none", spellCheck: false, className: "font-mono" }}
              />
              <TextField
                {...group}
                name="spec.package.version"
                label="Version"
                hint="Default latest."
                inputProps={{ autoCapitalize: "none", spellCheck: false, className: "font-mono" }}
              />
              <form.Field name="spec.package.args">
                {(field) => (
                  <TokenListEditor
                    label="Arguments"
                    itemLabel="Argument"
                    error={errors["spec.package.args"]}
                    value={field.state.value}
                    onChange={(next) => {
                      clear("spec.package.args");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
            </>
          ) : null}
          {spec.kind === "remote" ? (
            <>
              <TextField
                {...group}
                name="spec.remote.url"
                label="URL"
                hint="Address of the MCP endpoint, for example https://mcp.example.com/mcp."
                inputProps={{ type: "url", autoCapitalize: "none", spellCheck: false }}
              />
              <form.Field name="spec.remote.transport">
                {(field) => (
                  <SegmentedField
                    name="spec.remote.transport"
                    label="Transport"
                    error={errors["spec.remote.transport"]}
                    value={field.state.value}
                    options={[
                      { value: "auto", label: "Auto" },
                      { value: "streamable-http", label: "Streamable HTTP" },
                      { value: "sse", label: "Legacy SSE" },
                    ]}
                    onChange={(next) => {
                      clear("spec.remote.transport");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
              <form.Field name="spec.remote.auth.type">
                {(field) => (
                  <SelectField
                    name="spec.remote.auth.type"
                    label="Authentication"
                    error={errors["spec.remote.auth.type"]}
                    value={field.state.value}
                    options={[
                      { value: "none", label: "None" },
                      { value: "bearer", label: "Bearer token from a secret" },
                      // The legacy SSE client cannot send an OAuth token (TDS 5.3.6).
                      spec.remote.transport === "sse"
                        ? {
                            value: "oauth",
                            label: "OAuth",
                            disabled: true,
                            hint: "Requires Streamable HTTP.",
                          }
                        : { value: "oauth", label: "OAuth" },
                    ]}
                    onChange={(next) => {
                      clear("spec.remote.auth");
                      // The transport error reports OAuth on Legacy SSE, so another type ends it.
                      clear("spec.remote.transport");
                      field.handleChange(next as "none" | "bearer" | "oauth");
                    }}
                  />
                )}
              </form.Field>
              {spec.remote.auth.type === "oauth" ? (
                <fieldset
                  className="grid gap-4"
                  aria-describedby={fieldId("spec.remote.auth.client-hint")}
                >
                  <legend className="mb-1 text-sm font-medium">Pre-registered client</legend>
                  <p
                    id={fieldId("spec.remote.auth.client-hint")}
                    className="text-xs text-muted-foreground"
                  >
                    Leave empty to register Signalbox with the authorization server.
                  </p>
                  <TextField
                    {...group}
                    name="spec.remote.auth.clientId"
                    label="Client ID"
                    inputProps={{
                      autoCapitalize: "none",
                      autoComplete: "off",
                      spellCheck: false,
                      className: "font-mono",
                    }}
                  />
                  <form.Field name="spec.remote.auth.clientSecretId">
                    {(field) => (
                      <FieldShell
                        id={fieldId("spec.remote.auth.clientSecretId")}
                        label="Client secret"
                        error={errors["spec.remote.auth.clientSecretId"]}
                      >
                        {(props) => (
                          <SecretSelect
                            label="client secret"
                            id={props.id}
                            invalid={props["aria-invalid"]}
                            describedBy={props["aria-describedby"]}
                            value={field.state.value}
                            onChange={(secretId) => {
                              // The client ID error reports a secret without a client ID.
                              clear("spec.remote.auth");
                              field.handleChange(secretId);
                            }}
                            onClear={() => {
                              clear("spec.remote.auth");
                              field.handleChange("");
                            }}
                          />
                        )}
                      </FieldShell>
                    )}
                  </form.Field>
                </fieldset>
              ) : null}
              {spec.remote.auth.type === "bearer" ? (
                <form.Field name="spec.remote.auth.secretId">
                  {(field) => (
                    <FieldShell
                      id={fieldId("spec.remote.auth.secretId")}
                      label="Bearer token secret"
                      error={errors["spec.remote.auth.secretId"] ?? errors["spec.remote.auth"]}
                    >
                      {(props) => (
                        <SecretSelect
                          label="bearer token"
                          id={props.id}
                          invalid={props["aria-invalid"]}
                          describedBy={props["aria-describedby"]}
                          value={field.state.value}
                          onChange={(secretId) => {
                            clear("spec.remote.auth");
                            field.handleChange(secretId);
                          }}
                        />
                      )}
                    </FieldShell>
                  )}
                </form.Field>
              ) : null}
              <form.Field name="spec.remote.headers">
                {(field) => (
                  <VarEditor
                    label="Headers"
                    noun="Header"
                    path="spec.remote.headers"
                    namePattern={HEADER_NAME}
                    hint="Sent with every request. Use Authentication for a bearer token."
                    errors={errors}
                    value={field.state.value}
                    onChange={(next) => {
                      clear("spec.remote.headers");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
            </>
          ) : null}
          {spec.kind !== "remote" ? (
            <>
              <form.Field name="spec.env">
                {(field) => (
                  <VarEditor
                    label="Environment variables"
                    noun="Variable"
                    path="spec.env"
                    namePattern={ENV_NAME}
                    allowDotEnv
                    errors={errors}
                    value={field.state.value}
                    onChange={(next) => {
                      clear("spec.env");
                      field.handleChange(next);
                    }}
                  />
                )}
              </form.Field>
              <details
                open={advancedOpen}
                onToggle={(event) => setAdvancedOpen(event.currentTarget.open)}
                className="group/advanced border-t pt-3"
              >
                <summary className="flex w-fit cursor-pointer list-none items-center gap-1.5 rounded-xs text-sm font-medium outline-none select-none focus-visible:ring-3 focus-visible:ring-ring/45 [&::-webkit-details-marker]:hidden">
                  <ChevronRight
                    className="size-4 text-muted-foreground group-open/advanced:rotate-90 motion-safe:transition-transform motion-safe:duration-150"
                    aria-hidden="true"
                  />
                  Advanced
                </summary>
                <div className="mt-4 grid gap-4">
                  <div className="grid gap-4 sm:grid-cols-2">
                    <StepperField
                      {...group}
                      name="spec.runtime.cpus"
                      label="CPU limit"
                      hint="0.25 to 8 CPUs."
                      unit="CPUs"
                      min={0.25}
                      max={8}
                      step={0.25}
                    />
                    <StepperField
                      {...group}
                      name="spec.runtime.memoryMiB"
                      label="Memory limit"
                      hint="128 to 16384 MiB."
                      unit="MiB"
                      min={128}
                      max={16384}
                      step={128}
                    />
                  </div>
                  {spec.kind === "container-http" ? (
                    // HTTP containers always need the network, so the choice is fixed.
                    <div className="grid gap-1.5">
                      <span className="text-sm font-medium">Network</span>
                      <span>Network access</span>
                      <span className="text-xs text-muted-foreground">
                        HTTP containers require network access.
                      </span>
                    </div>
                  ) : (
                    <form.Field name="spec.runtime.network">
                      {(field) => (
                        <SegmentedField
                          name="spec.runtime.network"
                          label="Network"
                          hint={
                            spec.kind === "package" && field.state.value === "none"
                              ? "The runner cannot download the package without a network."
                              : undefined
                          }
                          error={errors["spec.runtime.network"]}
                          value={field.state.value}
                          options={[
                            { value: "network", label: "Network access" },
                            { value: "none", label: "No network" },
                          ]}
                          onChange={(next) => {
                            clear("spec.runtime.network");
                            field.handleChange(next);
                          }}
                        />
                      )}
                    </form.Field>
                  )}
                  <form.Field name="spec.runtime.mounts">
                    {(field) => (
                      <MountsEditor
                        mode={dockerMode}
                        errors={errors}
                        value={field.state.value}
                        onChange={(next) => {
                          clear("spec.runtime.mounts");
                          field.handleChange(next);
                        }}
                      />
                    )}
                  </form.Field>
                  <TextField
                    {...group}
                    name="spec.runtime.user"
                    label="User"
                    hint="User or UID:GID inside the container. Empty uses the image default."
                    inputProps={{
                      autoCapitalize: "none",
                      spellCheck: false,
                      className: "font-mono",
                    }}
                  />
                  <form.Field name="spec.runtime.readOnlyRootFs">
                    {(field) => (
                      // biome-ignore lint/a11y/noLabelWithoutControl: the label wraps a Radix switch button
                      <label className="flex items-center gap-2 text-sm">
                        <Switch checked={field.state.value} onCheckedChange={field.handleChange} />
                        Read-only root filesystem
                        <span className="text-xs text-muted-foreground">Adds a tmpfs on /tmp.</span>
                      </label>
                    )}
                  </form.Field>
                  <form.Field name="spec.runtime.keepDefaultCapabilities">
                    {(field) => (
                      // biome-ignore lint/a11y/noLabelWithoutControl: the label wraps a Radix switch button
                      <label className="flex items-center gap-2 text-sm">
                        <Switch checked={field.state.value} onCheckedChange={field.handleChange} />
                        Keep default capabilities
                        <span className="text-xs text-muted-foreground">
                          Keeps the Docker default Linux capabilities instead of dropping all.
                        </span>
                      </label>
                    )}
                  </form.Field>
                </div>
              </details>
            </>
          ) : null}
        </div>
      )}
    </form.Subscribe>
  );
}
