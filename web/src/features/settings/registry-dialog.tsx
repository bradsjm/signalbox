import { useForm } from "@tanstack/react-form";
import {
  type RegistryCredentialBody,
  useListRegistryCredentials,
  useListServers,
} from "@/api/gen/signalbox";
import { CreateRegistryCredentialBody } from "@/api/gen/signalbox.zod";
import { reportSubmitError } from "@/api/submit-error";
import { ControlField, TextField } from "@/components/form-fields";
import { FormRoot, SubmitButton } from "@/components/submit-form";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { SecretSelect } from "@/features/wizard/secret-select";
import { zodCheck } from "@/lib/zod-check";

/** Registries that many images come from; the Registry field suggests them. */
const KNOWN_REGISTRIES = "docker.io ghcr.io quay.io registry.gitlab.com public.ecr.aws".split(" ");

/**
 * Returns the lower-case registry host of an image reference, a URL, or a host:
 * "https://ghcr.io/org/img:tag" and "ghcr.io/org/img" give "ghcr.io". A first path part without a
 * dot, a port, or "localhost" is a Docker Hub namespace, so "library/node" gives "docker.io".
 */
function registryHost(text: string): string {
  /** First path part and the parts after it, without the scheme. */
  const [first = "", ...path] = text
    .trim()
    .replace(/^\w+:\/\//, "")
    .split("/");
  return path.length === 0 || /[.:]|^localhost$/i.test(first) ? first.toLowerCase() : "docker.io";
}

/** Message for a registry host that does not match the API pattern. */
const REGISTRY_FORMAT = "Use lowercase letters, digits, dots, and hyphens, then an optional port.";

/** Validator of the API pattern of the registry host, with the format message. */
const checkRegistryFormat = zodCheck(CreateRegistryCredentialBody.shape.registry, REGISTRY_FORMAT);

/** Field validator of the registry host: a value first, then the API pattern. */
const checkRegistry = ({ value }: { value: string }) =>
  value === "" ? "Enter a value." : checkRegistryFormat({ value });

/** Field validator of the user name: the API length bounds. */
const checkUsername = zodCheck(CreateRegistryCredentialBody.shape.username);

/** Field validator of the password secret: a secret must be selected. */
const checkSecret = ({ value }: { value: string }) => (value ? undefined : "Select a secret.");

/** Props of `RegistryDialog`. */
type RegistryDialogProps = {
  /** Dialog title. */
  title: string;
  /** Label of the submit button. */
  submitLabel: string;
  /** Values of the credential to edit; omit it to add a credential. */
  initial?: RegistryCredentialBody;
  /** Sends the values; it rejects with the API error when the request fails. */
  onSubmit: (values: RegistryCredentialBody) => Promise<void>;
  /** Closes the dialog. */
  onClose: () => void;
};

/**
 * Dialog with the registry host, the user name, and the secret that holds the password, for adding
 * and editing a registry credential. The Registry field suggests the known registries and the
 * registries of container server images that have no credential yet; it lowercases what the admin
 * types and turns a pasted image reference or URL into its host. The password is picked from the
 * stored secrets, so the dialog never shows or sends a password.
 */
export function RegistryDialog({
  title,
  submitLabel,
  initial = { registry: "", username: "", secretId: "" },
  onSubmit,
  onClose,
}: RegistryDialogProps) {
  /** Servers, for the registries of their container images. */
  const servers = useListServers();
  /** Stored credentials, whose registries the suggestions leave out. */
  const credentials = useListRegistryCredentials();
  /** Suggested registries: the known ones and those of container images, less the credentials. */
  const suggestions = [
    ...new Set([
      ...KNOWN_REGISTRIES,
      ...(servers.data ?? []).flatMap(({ spec }) =>
        spec.container?.image.includes("/") ? [registryHost(spec.container.image)] : [],
      ),
    ]),
  ].filter((host) => !credentials.data?.some((credential) => credential.registry === host));
  /** Form state with the three credential fields. */
  const form = useForm({
    defaultValues: initial,
    onSubmit: async ({ value }) => {
      try {
        await onSubmit(value);
        onClose();
      } catch (error) {
        reportSubmitError(error, "Save", form);
      }
    },
  });
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <FormRoot form={form} className="grid gap-4">
          <form.Field
            name="registry"
            validators={{ onChange: checkRegistry }}
            listeners={{
              onChange: ({ value, fieldApi }) =>
                fieldApi.setValue(value.toLowerCase(), { dontRunListeners: true }),
            }}
          >
            {(field) => (
              <TextField
                field={field}
                id="registry-host"
                label="Registry"
                hint="Host name with an optional port, for example ghcr.io. Docker Hub images use docker.io."
                list="registry-suggestions"
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
                className="font-mono"
                onPaste={(event) => {
                  /** Pasted text; only an image reference or a URL replaces the field. */
                  const text = event.clipboardData.getData("text");
                  if (text.includes("/")) {
                    event.preventDefault();
                    field.handleChange(registryHost(text));
                  }
                }}
              />
            )}
          </form.Field>
          <datalist id="registry-suggestions">
            {suggestions.map((host) => (
              <option key={host} value={host} />
            ))}
          </datalist>
          <form.Field name="username" validators={{ onChange: checkUsername }}>
            {(field) => (
              <TextField
                field={field}
                id="registry-username"
                label="Username"
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
              />
            )}
          </form.Field>
          <form.Field name="secretId" validators={{ onChange: checkSecret }}>
            {(field) => (
              <ControlField field={field} id="registry-secret" label="Password">
                {(control) => (
                  <SecretSelect
                    label="registry password"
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
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <SubmitButton form={form}>{submitLabel}</SubmitButton>
          </DialogFooter>
        </FormRoot>
      </DialogContent>
    </Dialog>
  );
}
