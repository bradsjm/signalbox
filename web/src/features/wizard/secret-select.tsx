import { useQueryClient } from "@tanstack/react-query";
import { X } from "lucide-react";
import { useEffect, useState } from "react";
import { getListSecretsQueryKey, useCreateSecret, useListSecrets } from "@/api/gen/signalbox";
import { CreateSecretBody } from "@/api/gen/signalbox.zod";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import { Combobox } from "@/components/ui/combobox";
import { SecretDialog } from "@/features/settings/secret-dialog";

/** Props of `SecretSelect`. */
type SecretSelectProps = {
  /** Accessible name of the picker without a field label, for example "Variable 2". */
  label: string;
  /** ID of the selected secret, or an empty string. */
  value: string;
  /** Receives the ID of the newly selected secret. */
  onChange: (secretId: string) => void;
  /** Element id of the picker trigger, so a field label can point to it. */
  id?: string;
  /** True while the field shows an error. */
  invalid?: boolean;
  /** Describes the picker with the hint and error elements. */
  describedBy?: string;
  /** True when the form requires a secret; it sets `aria-required` on the picker. */
  required?: boolean;
  /**
   * Name of the value, for example a variable row name: a picker without a selection takes the
   * secret with this name, ignoring case, and "Create secret" proposes it for an empty search.
   */
  initialName?: string;
  /**
   * Removes the selection; set it for an optional secret. A Clear button then shows while a
   * secret is selected.
   */
  onClear?: () => void;
};

/**
 * Picker for a stored secret with type-to-filter, the servers that use each secret, and a
 * "Create secret" option that opens the create dialog with the search text as the name, so the
 * user stays in the wizard.
 */
export function SecretSelect({
  label,
  value,
  onChange,
  id,
  invalid,
  describedBy,
  required,
  initialName = "",
  onClear,
}: SecretSelectProps) {
  /** Query client that refreshes the secret list after an inline create. */
  const queryClient = useQueryClient();
  /** Stored secrets without their values. */
  const secrets = useListSecrets();
  /** Mutation that creates a secret; gcTime 0 drops its variables, which hold the value, after the call. */
  const create = useCreateSecret({ mutation: { gcTime: 0 } });
  /** Name for the create dialog; the dialog is open while it is set. */
  const [creating, setCreating] = useState<string>();
  /** ID of the secret whose name is `initialName`, ignoring case. */
  const match = secrets.data?.find((s) => s.name.toLowerCase() === initialName.toLowerCase())?.id;
  // A picker without a selection takes the secret with the row name (A6).
  useEffect(() => {
    if (!value && match) {
      onChange(match);
    }
  }, [value, match, onChange]);
  if (secrets.isError && !secrets.data) {
    return <LoadError queries={[secrets]} />;
  }
  return (
    <div className="flex min-w-0 gap-1.5">
      <Combobox
        id={id}
        aria-label={id ? undefined : label}
        aria-invalid={invalid}
        aria-describedby={describedBy}
        // The shared picker does not list `aria-required` yet; the trigger receives it as is.
        {...({ "aria-required": required } as object)}
        className="w-0 min-w-40 flex-1"
        items={(secrets.data ?? []).map((secret) => ({
          value: secret.id,
          label: secret.name,
          hint: secret.usedBy?.length ? `Used by ${secret.usedBy.join(", ")}` : undefined,
        }))}
        value={value}
        onValueChange={onChange}
        placeholder="Select a secret"
        searchLabel="Search secrets"
        emptyText="No secrets match."
        onCreate={(query) => setCreating(query || initialName)}
        createLabel={(query) => (query ? `Create secret "${query}"` : "Create secret")}
      />
      {onClear && value ? (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={`Clear ${label}`}
          onClick={onClear}
        >
          <X />
        </Button>
      ) : null}
      {creating !== undefined ? (
        <SecretDialog
          title="New secret"
          submitLabel="Create secret"
          initialName={creating}
          nameSchema={CreateSecretBody.shape.name}
          valueSchema={CreateSecretBody.shape.value}
          onSubmit={async (values) => {
            /** Secret that the API created. */
            const created = await create.mutateAsync({ data: values });
            await queryClient.invalidateQueries({ queryKey: getListSecretsQueryKey() });
            onChange(created.id);
          }}
          onClose={() => setCreating(undefined)}
        />
      ) : null}
    </div>
  );
}
