import { useState } from "react";
import { useListProfiles } from "@/api/gen/signalbox";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { SERVER_ICONS, ServerIcon } from "@/features/servers/server-icon";
import { cn } from "@/lib/utils";
import { fieldId, StepperField, TextField } from "./text-field";
import type { FieldGroupProps } from "./use-server-form";

/** Returns the readable name of a stored icon name, for example "file text". */
function iconName(name: string): string {
  return name.replaceAll("-", " ");
}

/** Props of `IconPicker`. */
type IconPickerProps = {
  /** Stored icon name; an empty name shows the default icon. */
  value: string;
  /** Receives the chosen icon name. */
  onChange: (name: string) => void;
};

/** Icon field: one button that shows the current icon and opens a grid of the server icons. */
function IconPicker({ value, onChange }: IconPickerProps) {
  /** True while the icon grid is open. */
  const [open, setOpen] = useState(false);
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={fieldId("icon")}>Icon</Label>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={
            <Button
              id={fieldId("icon")}
              type="button"
              variant="outline"
              size="icon"
              aria-label={`Icon: ${iconName(value || "server")}`}
            />
          }
        >
          <ServerIcon name={value} />
        </PopoverTrigger>
        <PopoverContent align="start" className="w-auto p-2">
          <fieldset className="m-0 grid grid-cols-6 gap-1 border-0 p-0">
            <legend className="sr-only">Icons</legend>
            {Object.entries(SERVER_ICONS).map(([name, Icon]) => (
              <button
                key={name}
                type="button"
                aria-label={iconName(name)}
                aria-pressed={value === name}
                title={iconName(name)}
                className={cn(
                  "inline-flex size-8 cursor-pointer items-center justify-center rounded-xs text-muted-foreground outline-none transition-colors hover:bg-muted hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/45",
                  value === name &&
                    "bg-primary/12 text-primary hover:bg-primary/12 hover:text-primary",
                )}
                onClick={() => {
                  onChange(name);
                  setOpen(false);
                }}
              >
                <Icon className="size-4" aria-hidden="true" />
              </button>
            ))}
          </fieldset>
        </PopoverContent>
      </Popover>
    </div>
  );
}

/** Props of `IdentityFields`. */
type IdentityFieldsProps = FieldGroupProps & {
  /** True in the Settings tab: the slug is read-only and the profile list is hidden. */
  existing?: boolean;
  /** Called when the user edits the slug, so the wizard stops generating it from the source. */
  onSlugEdit?: () => void;
};

/** One checkbox row of the Profiles list. */
type ProfileRow = {
  /** Profile ID. */
  id: string;
  /** Profile name, or the ID when the list has no profile with this ID. */
  name: string;
  /** True when a rule includes every server, so the choice is locked. */
  includesAll: boolean;
  /** True when the list has no profile with this ID, for example after a delete. */
  unlisted: boolean;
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
      <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-3">
        <form.Field name="icon">
          {(field) => (
            <IconPicker
              value={field.state.value}
              onChange={(name) => {
                clear("icon");
                field.handleChange(name);
              }}
            />
          )}
        </form.Field>
        <TextField {...group} name="displayName" label="Display name" />
      </div>
      <TextField
        {...group}
        name="description"
        label="Description"
        hint="Clients receive this text in the gateway instructions. Name the tasks that the server handles."
        multiline
      />
      {existing ? null : (
        <form.Field name="profileIds">
          {(field) => {
            /** IDs of the selected profiles, in the order of the create request. */
            const selected = field.state.value;
            /** IDs of the profiles that the list returned. */
            const listed = new Set((profiles.data ?? []).map((profile) => profile.id));
            /**
             * Rows of the list: each listed profile, then each selected ID without a listed profile,
             * for example a profile deleted after the selection, so the user can clear it.
             */
            const rows: ProfileRow[] = [
              ...(profiles.data ?? []).map((profile) => ({
                id: profile.id,
                name: profile.name,
                includesAll: (profile.rules ?? []).some((rule) => rule.kind === "all"),
                unlisted: false,
              })),
              ...(profiles.data ? selected.filter((id) => !listed.has(id)) : []).map((id) => ({
                id,
                name: id,
                includesAll: false,
                unlisted: true,
              })),
            ];
            /** First API message of the profile list or of one selected ID. */
            const error = Object.entries(errors).find(([key]) => key.startsWith("profileIds"))?.[1];
            /** Selected IDs that the API rejected; the error key `profileIds[i]` names position `i`. */
            const rejected = new Set(
              Object.keys(errors).flatMap((key) => {
                /** Position in the error key, or undefined for another key. */
                const index = /^profileIds\[(\d+)\]/.exec(key)?.[1];
                /** Selected ID at that position. */
                const id = index === undefined ? undefined : selected[Number(index)];
                return id === undefined ? [] : [id];
              }),
            );
            /** Element id of the error text. */
            const errorId = `${fieldId("profileIds")}-error`;
            return (
              <fieldset className="grid gap-1.5">
                <legend className="text-sm font-medium">Profiles</legend>
                {profiles.isError ? <LoadError queries={[profiles]} /> : null}
                {rows.map((row) => {
                  /** True when the API rejected this profile. */
                  const invalid = rejected.has(row.id);
                  return (
                    // biome-ignore lint/a11y/noLabelWithoutControl: the label wraps a Radix checkbox button
                    <label key={row.id} className="flex items-center gap-2 text-sm">
                      <Checkbox
                        checked={row.includesAll || selected.includes(row.id)}
                        disabled={row.includesAll}
                        aria-invalid={invalid}
                        aria-describedby={invalid ? errorId : undefined}
                        onCheckedChange={(next) => {
                          clear("profileIds");
                          field.handleChange(
                            next === true
                              ? [...selected, row.id]
                              : selected.filter((id) => id !== row.id),
                          );
                        }}
                      />
                      <span className={cn(row.unlisted && "font-mono")}>{row.name}</span>
                      {row.includesAll ? (
                        <span className="text-xs text-muted-foreground">Includes all servers</span>
                      ) : null}
                    </label>
                  );
                })}
                <p
                  id={errorId}
                  aria-live="polite"
                  className="text-xs text-destructive empty:hidden"
                >
                  {error}
                </p>
              </fieldset>
            );
          }}
        </form.Field>
      )}
      <StepperField
        {...group}
        name="callTimeoutSec"
        label="Call timeout"
        hint="Leave empty to use the default call timeout from Settings."
        unit="s"
        min={1}
        max={600}
        step={1}
      />
    </div>
  );
}
