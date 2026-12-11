import type { DeepKeysOfType } from "@tanstack/react-form";
import { ChevronRight } from "lucide-react";
import { type ComponentProps, useEffect, useState } from "react";
import { ControlField, SegmentedField, StepperField, TextField } from "@/components/form-fields";
import { SuggestInput, type Suggestion } from "@/components/suggest-input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { MACHINE_TEXT, MountsEditor, TokenListEditor, VarEditor } from "./list-editors";
import { SecretSelect } from "./secret-select";
import {
  ENV_NAME,
  HEADER_NAME,
  runtimeVersionNumber,
  runtimeVersionsOf,
  type ServerFormValues,
} from "./server-form";
import {
  useImageSuggestions,
  usePackageNameSuggestions,
  useVersionSuggestions,
} from "./use-lookups";
import type { FieldGroupProps } from "./use-server-form";

/** Text field of the server form, as a `form.Field` render function passes it. */
type StringField = ComponentProps<typeof TextField>["field"];

/** Props of `SuggestField`. */
type SuggestFieldProps = Pick<
  ComponentProps<typeof TextField>,
  "field" | "label" | "hint" | "optional" | "error"
> & {
  /** Suggestions for the current text. */
  items: Suggestion[];
  /** Receives true while the input has the focus. */
  onActiveChange: (active: boolean) => void;
  /** True to open the list when the input is clicked, also with empty text. */
  openOnInputClick?: boolean;
};

/** Machine-text field with registry suggestions; it accepts any typed text. */
function SuggestField({ items, onActiveChange, openOnInputClick, ...shell }: SuggestFieldProps) {
  const { field, optional } = shell;
  return (
    <ControlField {...shell}>
      {(control) => (
        <SuggestInput
          {...MACHINE_TEXT}
          {...control}
          name={field.name}
          value={field.state.value}
          onValueChange={field.handleChange}
          onBlur={field.handleBlur}
          aria-required={!optional}
          items={items}
          onActiveChange={onActiveChange}
          openOnInputClick={openOnInputClick}
        />
      )}
    </ControlField>
  );
}

/** Image field with Docker Hub name suggestions and tag suggestions after a ":". */
function ImageField({ field, error }: { field: StringField; error?: string }) {
  /** True while the input has the focus; lookups run only then. */
  const [active, setActive] = useState(false);
  return (
    <SuggestField
      field={field}
      error={error}
      label="Image"
      hint="Image reference, for example ghcr.io/acme/server:1.2. Type : after the name for tag suggestions."
      items={useImageSuggestions(field.state.value, active)}
      onActiveChange={setActive}
    />
  );
}

/** Package name field with npm search suggestions; PyPI has no search API. */
function PackageNameField({
  field,
  error,
  ecosystem,
}: {
  field: StringField;
  error?: string;
  ecosystem: "npm" | "pypi";
}) {
  /** True while the input has the focus; lookups run only then. */
  const [active, setActive] = useState(false);
  return (
    <SuggestField
      field={field}
      error={error}
      label="Package name"
      items={usePackageNameSuggestions(ecosystem, field.state.value, active)}
      onActiveChange={setActive}
    />
  );
}

/** Version field with the versions of the typed package; a click opens the list. */
function VersionField({
  field,
  error,
  ecosystem,
  name,
}: {
  field: StringField;
  error?: string;
  ecosystem: "npm" | "pypi";
  name: string;
}) {
  /** True while the input has the focus; lookups run only then. */
  const [active, setActive] = useState(false);
  return (
    <SuggestField
      field={field}
      error={error}
      label="Version"
      hint="Default latest."
      optional
      items={useVersionSuggestions(ecosystem, name, field.state.value, active)}
      onActiveChange={setActive}
      openOnInputClick
    />
  );
}

/** Labels of the authentication types. */
const AUTH_LABELS = { none: "None", bearer: "Bearer token from a secret", oauth: "OAuth" };

/** Select value of the default runtime version; Base UI Select needs a non-empty item value. */
const DEFAULT_RUNTIME = "default";

/** Element id of the bearer secret picker, which takes the focus after "Use bearer authentication". */
const BEARER_SECRET_ID = "server-bearer-secret";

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
export function ConfigurationFields({ form, errors, dockerMode }: ConfigurationFieldsProps) {
  /** True while any Advanced field has an error, so the section must be visible. */
  const runtimeError = Object.keys(errors).some(
    (key) =>
      key.startsWith("spec.runtime") ||
      key === "spec.package.runtimeVersion" ||
      key === "spec.package.imageVariant",
  );
  /** True while the Advanced section is open; it opens for an error and stays open until closed. */
  const [advancedOpen, setAdvancedOpen] = useState(runtimeError);
  // Opens the Advanced section when an error appears in it.
  useEffect(() => {
    if (runtimeError) {
      setAdvancedOpen(true);
    }
  }, [runtimeError]);
  /** Machine-text field of the server form at `name`, with its message from `errors`. */
  const textField = (
    name: DeepKeysOfType<ServerFormValues, string>,
    props: Omit<ComponentProps<typeof TextField>, "field" | "error">,
  ) => (
    <form.Field name={name}>
      {(field) => <TextField {...MACHINE_TEXT} {...props} field={field} error={errors[name]} />}
    </form.Field>
  );
  /** Token list editor of the command override or the arguments. */
  const tokenField = (
    name: "spec.container.command" | "spec.container.args" | "spec.package.args",
    label = "Arguments",
    noun = "Argument",
    hint?: string,
  ) => (
    <form.Field name={name}>
      {(field) => (
        <TokenListEditor
          label={label}
          noun={noun}
          hint={hint}
          error={errors[name]}
          value={field.state.value}
          onChange={field.handleChange}
        />
      )}
    </form.Field>
  );
  /**
   * Secret picker of the bearer token or of the OAuth client secret; an optional secret has a
   * Clear button. A `spec.remote.auth` error of the API shows under it.
   */
  const secretField = (
    name: "spec.remote.auth.secretId" | "spec.remote.auth.clientSecretId",
    label: string,
    optional: boolean,
  ) => (
    <form.Field name={name}>
      {(field) => (
        <ControlField
          field={field}
          id={name === "spec.remote.auth.secretId" ? BEARER_SECRET_ID : undefined}
          label={label}
          optional={optional}
          error={errors[name] ?? errors["spec.remote.auth"]}
        >
          {(control) => (
            <SecretSelect
              label={label.toLowerCase()}
              id={control.id}
              invalid={control["aria-invalid"]}
              describedBy={control["aria-describedby"]}
              required={!optional}
              value={field.state.value}
              onChange={field.handleChange}
              onClear={optional ? () => field.handleChange("") : undefined}
            />
          )}
        </ControlField>
      )}
    </form.Field>
  );
  return (
    <form.Subscribe selector={(state) => state.values.spec}>
      {(spec) => (
        <div className="grid gap-4">
          {spec.kind === "container-stdio" || spec.kind === "container-http" ? (
            <>
              <form.Field name="spec.container.image">
                {(field) => <ImageField field={field} error={errors[field.name]} />}
              </form.Field>
              {tokenField(
                "spec.container.command",
                "Command override",
                "Command token",
                "Leave empty to use the entrypoint of the image.",
              )}
              {tokenField("spec.container.args")}
              {spec.kind === "container-http" ? (
                <div className="grid gap-4 sm:grid-cols-2">
                  <form.Field
                    name="spec.container.port"
                    listeners={{
                      // The port keeps digits only, so a paste such as "8080/tcp" stays a number.
                      onChange: ({ value, fieldApi }) =>
                        /\D/.test(value) &&
                        fieldApi.setValue(value.replace(/\D/g, ""), { dontRunListeners: true }),
                    }}
                  >
                    {(field) => (
                      <TextField
                        field={field}
                        label="Container port"
                        error={errors[field.name]}
                        inputMode="numeric"
                      />
                    )}
                  </form.Field>
                  {textField("spec.container.path", {
                    label: "MCP path",
                    hint: "Default /mcp.",
                    optional: true,
                  })}
                </div>
              ) : null}
            </>
          ) : null}
          {spec.kind === "package" ? (
            <>
              <form.Field name="spec.package.ecosystem">
                {(field) => (
                  <SegmentedField
                    field={field}
                    label="Ecosystem"
                    hint="npm packages run with npx. PyPI packages run with uvx."
                    error={errors[field.name]}
                    options={[
                      { value: "npm", label: "npm" },
                      { value: "pypi", label: "PyPI" },
                    ]}
                  />
                )}
              </form.Field>
              <form.Field name="spec.package.name">
                {(field) => (
                  <PackageNameField
                    field={field}
                    error={errors[field.name]}
                    ecosystem={spec.package.ecosystem}
                  />
                )}
              </form.Field>
              <form.Field name="spec.package.version">
                {(field) => (
                  <VersionField
                    field={field}
                    error={errors[field.name]}
                    ecosystem={spec.package.ecosystem}
                    name={spec.package.name}
                  />
                )}
              </form.Field>
              {tokenField("spec.package.args")}
            </>
          ) : null}
          {spec.kind === "remote" ? (
            <>
              <form.Field
                name="spec.remote.url"
                listeners={{
                  // A host without a scheme, such as mcp.example.com/mcp, gets https:// on blur.
                  onBlur: ({ value, fieldApi }) =>
                    /^[a-z0-9.-]+\.[a-z]{2,}(:\d+)?(\/\S*)?$/i.test(value.trim()) &&
                    fieldApi.setValue(`https://${value.trim()}`),
                }}
              >
                {(field) => (
                  <TextField
                    {...MACHINE_TEXT}
                    field={field}
                    label="URL"
                    hint="Address of the MCP endpoint, for example https://mcp.example.com/mcp."
                    error={errors[field.name]}
                    type="url"
                  />
                )}
              </form.Field>
              <form.Field name="spec.remote.transport">
                {(field) => (
                  <SegmentedField
                    field={field}
                    label="Transport"
                    error={errors[field.name]}
                    options={[
                      { value: "auto", label: "Auto" },
                      { value: "streamable-http", label: "Streamable HTTP" },
                      { value: "sse", label: "Legacy SSE" },
                    ]}
                  />
                )}
              </form.Field>
              <form.Field name="spec.remote.auth.type">
                {(field) => (
                  <ControlField field={field} label="Authentication" error={errors[field.name]}>
                    {(control) => (
                      <Select
                        items={AUTH_LABELS}
                        value={field.state.value}
                        onValueChange={(next) =>
                          field.handleChange(next as typeof field.state.value)
                        }
                      >
                        <SelectTrigger {...control} className="w-full max-w-sm">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="none">{AUTH_LABELS.none}</SelectItem>
                          <SelectItem value="bearer">{AUTH_LABELS.bearer}</SelectItem>
                          {/* The legacy SSE client cannot send an OAuth token (TDS 5.3.6); the
                              hint keeps full opacity to stay readable. */}
                          <SelectItem
                            value="oauth"
                            disabled={spec.remote.transport === "sse"}
                            className="data-disabled:opacity-100"
                          >
                            <span className="grid in-data-disabled:text-muted-foreground">
                              {AUTH_LABELS.oauth}
                              {spec.remote.transport === "sse" ? (
                                <span className="text-xs text-muted-foreground">
                                  Requires Streamable HTTP.
                                </span>
                              ) : null}
                            </span>
                          </SelectItem>
                        </SelectContent>
                      </Select>
                    )}
                  </ControlField>
                )}
              </form.Field>
              {spec.remote.auth.type === "oauth" ? (
                <fieldset className="grid gap-4" aria-describedby="server-oauth-client-hint">
                  <legend className="mb-1 text-sm font-medium">Pre-registered client</legend>
                  <p id="server-oauth-client-hint" className="text-xs text-muted-foreground">
                    Leave empty to register Signalbox with the authorization server.
                  </p>
                  {textField("spec.remote.auth.clientId", {
                    label: "Client ID",
                    optional: true,
                    autoComplete: "off",
                  })}
                  {secretField("spec.remote.auth.clientSecretId", "Client secret", true)}
                </fieldset>
              ) : null}
              {spec.remote.auth.type === "bearer"
                ? secretField("spec.remote.auth.secretId", "Bearer token secret", false)
                : null}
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
                    onChange={field.handleChange}
                    onUseBearer={(index) => {
                      // The header row moves to bearer authentication with its secret.
                      form.setFieldValue("spec.remote.auth", {
                        ...spec.remote.auth,
                        type: "bearer",
                        secretId: field.state.value[index]?.secretId ?? "",
                      });
                      field.handleChange(field.state.value.filter((_, i) => i !== index));
                      requestAnimationFrame(() =>
                        document.getElementById(BEARER_SECRET_ID)?.focus(),
                      );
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
                    onChange={field.handleChange}
                  />
                )}
              </form.Field>
              <details
                open={advancedOpen}
                onToggle={(event) => setAdvancedOpen(event.currentTarget.open)}
                className="group/advanced border-t pt-3"
              >
                <summary className="flex w-fit cursor-pointer list-none items-center gap-1.5 rounded-xs text-sm font-medium outline-none select-none focus-visible:ring-3 focus-visible:ring-ring [&::-webkit-details-marker]:hidden">
                  <ChevronRight
                    className="size-4 text-muted-foreground group-open/advanced:rotate-90 motion-safe:transition-transform motion-safe:duration-150"
                    aria-hidden="true"
                  />
                  Advanced
                </summary>
                <div className="mt-4 grid gap-4">
                  {spec.kind === "package" ? (
                    <div className="grid gap-4 sm:grid-cols-2">
                      <form.Field name="spec.package.runtimeVersion">
                        {(field) => {
                          /** Runtime versions of the selected ecosystem. */
                          const versions = runtimeVersionsOf(spec.package.ecosystem);
                          /** Select items: the default, then each version by its number. */
                          const items: Record<string, string> = { [DEFAULT_RUNTIME]: "Default" };
                          for (const version of versions) {
                            items[version] = runtimeVersionNumber(version);
                          }
                          /** Stored value, or the default when it belongs to the other ecosystem. */
                          const value =
                            versions.find((v) => v === field.state.value) ?? DEFAULT_RUNTIME;
                          return (
                            <ControlField
                              field={field}
                              label={
                                spec.package.ecosystem === "pypi"
                                  ? "Python version"
                                  : "Node.js version"
                              }
                              error={errors[field.name]}
                            >
                              {(control) => (
                                <Select
                                  items={items}
                                  value={value}
                                  onValueChange={(next) => {
                                    field.handleChange(versions.find((v) => v === next) ?? "");
                                  }}
                                >
                                  <SelectTrigger {...control} className="w-full max-w-40">
                                    <SelectValue />
                                  </SelectTrigger>
                                  <SelectContent>
                                    {Object.entries(items).map(([key, label]) => (
                                      <SelectItem key={key} value={key}>
                                        {label}
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                              )}
                            </ControlField>
                          );
                        }}
                      </form.Field>
                      <form.Field name="spec.package.imageVariant">
                        {(field) => (
                          <SegmentedField
                            field={field}
                            label="Runner image"
                            hint="Full has tools such as git and xz that some packages need to install. Larger download."
                            error={errors[field.name]}
                            options={[
                              { value: "slim", label: "Slim" },
                              { value: "full", label: "Full" },
                            ]}
                          />
                        )}
                      </form.Field>
                    </div>
                  ) : null}
                  <div className="grid gap-4 sm:grid-cols-2">
                    <form.Field name="spec.runtime.cpus">
                      {(field) => (
                        <StepperField
                          field={field}
                          label="CPU limit"
                          hint="0.25 to 8 CPUs."
                          error={errors[field.name]}
                          unit="CPUs"
                          min={0.25}
                          max={8}
                          step={0.25}
                          format={{ useGrouping: false, maximumFractionDigits: 2 }}
                        />
                      )}
                    </form.Field>
                    <form.Field name="spec.runtime.memoryMiB">
                      {(field) => (
                        <StepperField
                          field={field}
                          label="Memory limit"
                          hint="128 to 16384 MiB."
                          error={errors[field.name]}
                          unit="MiB"
                          min={128}
                          max={16384}
                          step={128}
                          format={{ useGrouping: false }}
                        />
                      )}
                    </form.Field>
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
                          field={field}
                          label="Network"
                          hint={
                            spec.kind === "package" && field.state.value === "none"
                              ? "The runner cannot download the package without a network."
                              : undefined
                          }
                          error={errors[field.name]}
                          options={[
                            { value: "network", label: "Network access" },
                            { value: "none", label: "No network" },
                          ]}
                        />
                      )}
                    </form.Field>
                  )}
                  <form.Field name="spec.runtime.mounts">
                    {(field) => (
                      <MountsEditor
                        hint={
                          dockerMode === "dind"
                            ? "A bind source is a path in the dind container. Mounts are read-only by default."
                            : "A bind source is a path on the Docker host, not in the gateway container. Mounts are read-only by default."
                        }
                        error={errors[field.name] ?? errors["spec.runtime"]}
                        value={field.state.value}
                        onChange={field.handleChange}
                      />
                    )}
                  </form.Field>
                  {textField("spec.runtime.user", {
                    label: "User",
                    hint: "User or UID:GID inside the container. Empty uses the image default.",
                    optional: true,
                  })}
                  <form.Field name="spec.runtime.readOnlyRootFs">
                    {(field) => (
                      <Label className="font-normal">
                        <Switch checked={field.state.value} onCheckedChange={field.handleChange} />
                        Read-only root filesystem
                        <span className="text-xs text-muted-foreground">Adds a tmpfs on /tmp.</span>
                      </Label>
                    )}
                  </form.Field>
                  <form.Field name="spec.runtime.keepDefaultCapabilities">
                    {(field) => (
                      <Label className="font-normal">
                        <Switch checked={field.state.value} onCheckedChange={field.handleChange} />
                        Keep default capabilities
                        <span className="text-xs text-muted-foreground">
                          Keeps the Docker default Linux capabilities instead of dropping all.
                        </span>
                      </Label>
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
