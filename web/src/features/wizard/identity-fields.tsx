import { useListProfiles } from "@/api/gen/signalbox";
import { Checkbox } from "@/components/ui/checkbox";
import { SERVER_ICONS } from "@/features/servers/server-icon";
import { cn } from "@/lib/utils";
import { TextField } from "./text-field";
import type { FieldGroupProps } from "./use-server-form";

/** Props of `IdentityFields`. */
type IdentityFieldsProps = FieldGroupProps & {
  /** True in the Settings tab: the slug is read-only and the profile list is hidden. */
  existing?: boolean;
  /** Called when the user edits the slug, so the wizard stops generating it from the source. */
  onSlugEdit?: () => void;
};

/**
 * Step 3 fields: slug, display name, icon, description, profiles that include the server, and
 * the call timeout. The Settings tab shows the same fields without the profile list.
 */
export function IdentityFields({ form, errors, clear, existing, onSlugEdit }: IdentityFieldsProps) {
  /** Shared props of the text fields. */
  const group = { form, errors, clear };
  /** Profiles that can include the server. */
  const profiles = useListProfiles();
  return (
    <div className="grid gap-4">
      <TextField
        {...group}
        name="slug"
        label="Slug"
        hint={
          existing
            ? "Cannot change after create."
            : "Cannot change after create. Tool names start with it."
        }
        readOnly={existing}
        onEdit={onSlugEdit}
        inputProps={{ autoCapitalize: "none", spellCheck: false, className: "font-mono" }}
      />
      <TextField {...group} name="displayName" label="Display name" />
      <form.Field name="icon">
        {(field) => (
          <fieldset className="grid gap-1.5">
            <legend className="text-sm font-medium">Icon</legend>
            <div className="flex flex-wrap gap-1">
              {Object.entries(SERVER_ICONS).map(([name, Icon]) => (
                <button
                  key={name}
                  type="button"
                  aria-label={name.replaceAll("-", " ")}
                  aria-pressed={field.state.value === name}
                  className={cn(
                    "inline-flex size-9 items-center justify-center rounded-md border outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
                    field.state.value === name
                      ? "border-primary bg-primary/10 text-primary"
                      : "hover:bg-muted",
                  )}
                  onClick={() => {
                    clear("icon");
                    field.handleChange(name);
                  }}
                >
                  <Icon className="size-4" aria-hidden="true" />
                </button>
              ))}
            </div>
          </fieldset>
        )}
      </form.Field>
      <TextField {...group} name="description" label="Description" multiline />
      {existing ? null : (
        <form.Field name="profileIds">
          {(field) => (
            <fieldset className="grid gap-1.5">
              <legend className="text-sm font-medium">Profiles</legend>
              {(profiles.data ?? []).map((profile) => {
                /** True when a rule includes every server, so the choice is locked. */
                const includesAll = (profile.rules ?? []).some((rule) => rule.kind === "all");
                /** True when the new server joins the profile. */
                const checked = includesAll || field.state.value.includes(profile.id);
                return (
                  // biome-ignore lint/a11y/noLabelWithoutControl: the label wraps a Radix checkbox button
                  <label key={profile.id} className="flex items-center gap-2 text-sm">
                    <Checkbox
                      checked={checked}
                      disabled={includesAll}
                      onCheckedChange={(next) => {
                        clear("profileIds");
                        field.handleChange(
                          next === true
                            ? [...field.state.value, profile.id]
                            : field.state.value.filter((id) => id !== profile.id),
                        );
                      }}
                    />
                    {profile.name}
                    {includesAll ? (
                      <span className="text-xs text-muted-foreground">Includes all servers</span>
                    ) : null}
                  </label>
                );
              })}
            </fieldset>
          )}
        </form.Field>
      )}
      <TextField
        {...group}
        name="callTimeoutSec"
        label="Call timeout (seconds)"
        hint="Leave empty to use the default call timeout from Settings."
        inputProps={{ type: "number", min: "1", step: "1" }}
      />
    </div>
  );
}
