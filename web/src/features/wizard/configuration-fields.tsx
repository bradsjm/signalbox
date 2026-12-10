import type { DeepKeysOfType } from "@tanstack/react-form";
import { ChevronRight } from "lucide-react";
import { type ComponentProps, useEffect, useState } from "react";
import { ControlField, SegmentedField, StepperField, TextField } from "@/components/form-fields";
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
import { ENV_NAME, HEADER_NAME, type ServerFormValues } from "./server-form";
import type { FieldGroupProps } from "./use-server-form";

/** Labels of the authentication types. */
const AUTH_LABELS = { none: "None", bearer: "Bearer token from a secret", oauth: "OAuth" };

/** Element id of the bearer secret picker, which takes the focus after "Use bearer authentication". */
const BEARER_SECRET_ID = "server-bearer-secret";

/** Text field of the server form at `name`, with its message from `errors`. */
export function ServerTextField({
  form,
  errors,
  name,
  ...props
}: FieldGroupProps & {
  /** Name of a text field of the server form. */
  name: DeepKeysOfType<ServerFormValues, string>;
} & Omit<ComponentProps<typeof TextField>, "field" | "error" | "form">) {
  return (
    <form.Field name={name}>
      {(field) => <TextField {...props} field={field} error={errors[name]} />}
    </form.Field>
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
export function ConfigurationFields({ form, errors, dockerMode }: ConfigurationFieldsProps) {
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
  /** Arguments editor of a container or a package. */
  const argsField = (name: "spec.container.args" | "spec.package.args") => (
    <form.Field name={name}>
      {(field) => (
        <TokenListEditor
          label="Arguments"
          itemLabel="Argument"
          error={errors[name]}
          value={field.state.value}
          onChange={field.handleChange}
        />
      )}
    </form.Field>
  );
  return (
    <form.Subscribe selector={(state) => state.values.spec}>
      {(spec) => (
        <div className="grid gap-4">
          {spec.kind === "container-stdio" || spec.kind === "container-http" ? (
            <>
              <ServerTextField
                form={form}
                errors={errors}
                name="spec.container.image"
                {...MACHINE_TEXT}
                label="Image"
                hint="Image reference, for example ghcr.io/acme/server:1.2."
              />
              <form.Field name="spec.container.command">
                {(field) => (
                  <TokenListEditor
                    label="Command override"
                    itemLabel="Command token"
                    hint="Leave empty to use the entrypoint of the image."
                    error={errors[field.name]}
                    value={field.state.value}
                    onChange={field.handleChange}
                  />
                )}
              </form.Field>
              {argsField("spec.container.args")}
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
                  <ServerTextField
                    form={form}
                    errors={errors}
                    name="spec.container.path"
                    {...MACHINE_TEXT}
                    label="MCP path"
                    hint="Default /mcp."
                    optional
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
              <ServerTextField
                form={form}
                errors={errors}
                name="spec.package.name"
                {...MACHINE_TEXT}
                label="Package name"
              />
              <ServerTextField
                form={form}
                errors={errors}
                name="spec.package.version"
                {...MACHINE_TEXT}
                label="Version"
                hint="Default latest."
                optional
              />
              {argsField("spec.package.args")}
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
                  <ServerTextField
                    form={form}
                    errors={errors}
                    name="spec.remote.auth.clientId"
                    {...MACHINE_TEXT}
                    label="Client ID"
                    optional
                    autoComplete="off"
                  />
                  <form.Field name="spec.remote.auth.clientSecretId">
                    {(field) => (
                      <ControlField
                        field={field}
                        label="Client secret"
                        optional
                        error={errors[field.name]}
                      >
                        {(control) => (
                          <SecretSelect
                            label="client secret"
                            id={control.id}
                            invalid={control["aria-invalid"]}
                            describedBy={control["aria-describedby"]}
                            value={field.state.value}
                            onChange={field.handleChange}
                            onClear={() => field.handleChange("")}
                          />
                        )}
                      </ControlField>
                    )}
                  </form.Field>
                </fieldset>
              ) : null}
              {spec.remote.auth.type === "bearer" ? (
                <form.Field name="spec.remote.auth.secretId">
                  {(field) => (
                    <ControlField
                      field={field}
                      id={BEARER_SECRET_ID}
                      label="Bearer token secret"
                      error={errors[field.name] ?? errors["spec.remote.auth"]}
                    >
                      {(control) => (
                        <SecretSelect
                          label="bearer token"
                          id={control.id}
                          invalid={control["aria-invalid"]}
                          describedBy={control["aria-describedby"]}
                          required
                          value={field.state.value}
                          onChange={field.handleChange}
                        />
                      )}
                    </ControlField>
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
                  <ServerTextField
                    form={form}
                    errors={errors}
                    name="spec.runtime.user"
                    {...MACHINE_TEXT}
                    label="User"
                    hint="User or UID:GID inside the container. Empty uses the image default."
                    optional
                  />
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
