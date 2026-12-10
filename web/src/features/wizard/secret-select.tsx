import { useQueryClient } from "@tanstack/react-query";
import { Plus, X } from "lucide-react";
import { useState } from "react";
import { getListSecretsQueryKey, useCreateSecret, useListSecrets } from "@/api/gen/signalbox";
import { CreateSecretBody } from "@/api/gen/signalbox.zod";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { SecretDialog } from "@/features/settings/secret-dialog";

/** Props of `SecretSelect`. */
type SecretSelectProps = {
  /** Accessible name of the select; it also names the Create secret button. */
  label: string;
  /** ID of the selected secret, or an empty string. */
  value: string;
  /** Receives the ID of the newly selected secret. */
  onChange: (secretId: string) => void;
  /** Element id of the select trigger, so a field label can point to it. */
  id?: string;
  /** True while the field shows an error. */
  invalid?: boolean;
  /** Describes the select with the hint and error elements. */
  describedBy?: string;
  /** True when the form requires a secret; it sets `aria-required` on the select. */
  required?: boolean;
  /**
   * Removes the selection; set it for an optional secret. A Clear button then shows while a
   * secret is selected.
   */
  onClear?: () => void;
};

/** Picker for a stored secret with an inline "Create secret" dialog, so the user stays in the wizard. */
export function SecretSelect({
  label,
  value,
  onChange,
  id,
  invalid,
  describedBy,
  required,
  onClear,
}: SecretSelectProps) {
  /** Query client that refreshes the secret list after an inline create. */
  const queryClient = useQueryClient();
  /** Stored secrets without their values. */
  const secrets = useListSecrets();
  /** Mutation that creates a secret; gcTime 0 drops its variables, which hold the value, after the call. */
  const create = useCreateSecret({ mutation: { gcTime: 0 } });
  /** True while the create dialog is open. */
  const [creating, setCreating] = useState(false);
  if (secrets.isError && !secrets.data) {
    return <LoadError queries={[secrets]} />;
  }
  return (
    <div className="flex gap-1.5">
      <Select value={value || undefined} onValueChange={onChange}>
        <SelectTrigger
          id={id}
          aria-label={id ? undefined : label}
          aria-invalid={invalid}
          aria-describedby={describedBy}
          aria-required={required}
          // w-0 keeps a long secret name from widening the row; the name truncates with an
          // ellipsis, which the flex display of the shared select value would prevent.
          className="w-0 min-w-40 flex-1 *:data-[slot=select-value]:block *:data-[slot=select-value]:truncate"
        >
          <SelectValue placeholder="Select a secret" />
        </SelectTrigger>
        <SelectContent>
          {(secrets.data ?? []).map((secret) => (
            <SelectItem key={secret.id} value={secret.id}>
              {secret.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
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
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="h-9"
        aria-label={`Create secret for ${label}`}
        onClick={() => setCreating(true)}
      >
        <Plus />
        Create secret
      </Button>
      {creating ? (
        <SecretDialog
          title="New secret"
          submitLabel="Create secret"
          nameSchema={CreateSecretBody.shape.name}
          valueSchema={CreateSecretBody.shape.value}
          onSubmit={async (values) => {
            /** Secret that the API created. */
            const created = await create.mutateAsync({ data: values });
            await queryClient.invalidateQueries({ queryKey: getListSecretsQueryKey() });
            onChange(created.id);
          }}
          onClose={() => setCreating(false)}
        />
      ) : null}
    </div>
  );
}
