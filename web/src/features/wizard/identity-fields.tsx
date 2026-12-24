import { Combobox } from "@base-ui/react/combobox";
import { RotateCcw } from "lucide-react";
import { useId } from "react";
import { useGetSettings, useListClients, useListProfiles } from "@/api/gen/signalbox";
import { StepperField, TextareaField, TextField } from "@/components/form-fields";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { visibleClients } from "@/features/clients/visible-clients";
import type { ServerIconEntry, ServerIconGroup } from "@/features/servers/brand-icons";
import { findServerIcon, SERVER_ICON_GROUPS, ServerIcon } from "@/features/servers/server-icon";
import { cn } from "@/lib/utils";
import { MACHINE_TEXT } from "./list-editors";
import { SLUG_TAKEN } from "./server-form";
import type { FieldGroupProps } from "./use-server-form";

/** Number of icons in one row of the picker grid. */
const ICON_COLUMNS = 8;

/** The empty name clears the override instead of saving an image as configuration. */
const AUTOMATIC_ICON: ServerIconEntry = {
  name: "",
  label: "Automatic",
  Icon: RotateCcw,
};

/** Keep the automatic option in the same keyboard navigation as the catalog. */
const PICKER_GROUPS = [{ title: "", items: [AUTOMATIC_ICON] }, ...SERVER_ICON_GROUPS];

/** Text that the icon search matches, by stored name: the label, the name, and the section. */
const ICON_SEARCH_TEXT = new Map(
  PICKER_GROUPS.flatMap(({ title, items }) =>
    items.map(({ name, label }) => [name, `${label} ${name} ${title}`]),
  ),
);

/** Props of `IconPicker`. */
type IconPickerProps = {
  /** Stored icon name; an empty name selects automatic mode. */
  value: string;
  /** Image advertised by the MCP server. */
  iconSrc?: string;
  /** Receives the chosen icon name. */
  onChange: (name: string) => void;
};

/**
 * Icon field: one button that shows the current icon and opens a searchable grid of the server
 * icons in titled sections. Focus stays in the search field, the arrow keys move through the grid,
 * and Enter chooses the highlighted icon.
 */
function IconPicker({ value, iconSrc, onChange }: IconPickerProps) {
  /** Id of the trigger. */
  const id = useId();
  /** Locale-aware text match of Base UI. */
  const { contains } = Combobox.useFilter();
  /** The automatic option covers servers without a catalog selection. */
  const selected = findServerIcon(value) ?? AUTOMATIC_ICON;
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id} className="text-xs">
        Icon
      </Label>
      <Combobox.Root
        grid
        autoHighlight
        items={PICKER_GROUPS}
        value={selected}
        onValueChange={(entry) => entry && onChange(entry.name)}
        filter={(entry: ServerIconEntry, query) =>
          contains(ICON_SEARCH_TEXT.get(entry.name) ?? "", query)
        }
      >
        <Combobox.Trigger
          id={id}
          render={<Button type="button" variant="outline" size="icon" />}
          aria-label={`Icon: ${selected.label}`}
        >
          <ServerIcon name={value} src={iconSrc} />
        </Combobox.Trigger>
        <Combobox.Portal>
          <Combobox.Positioner sideOffset={6} align="start" className="z-50">
            <Combobox.Popup
              aria-label="Icons"
              className="sb-pop-motion flex max-h-[min(24rem,var(--available-height))] w-max max-w-[var(--available-width)] min-w-[19rem] flex-col overflow-hidden rounded-md border border-border bg-popover text-popover-foreground shadow-pop outline-none"
            >
              <Combobox.Input
                aria-label="Search icons"
                placeholder="Search icons"
                className="min-h-9 w-full shrink-0 border-b border-border bg-transparent px-3 text-sm text-foreground outline-none placeholder:text-muted-foreground"
              />
              <Combobox.Empty className="px-3 py-2 text-sm text-muted-foreground empty:hidden">
                No icons match.
              </Combobox.Empty>
              <Combobox.List className="sb-scroll overflow-y-auto p-1 empty:hidden">
                {(section: ServerIconGroup) => (
                  <Combobox.Group key={section.title} items={section.items}>
                    {section.title && (
                      <Combobox.GroupLabel className="px-2 pt-2 pb-1 text-xs text-muted-foreground">
                        {section.title}
                      </Combobox.GroupLabel>
                    )}
                    {Array.from(
                      { length: Math.ceil(section.items.length / ICON_COLUMNS) },
                      (_, row) => section.items.slice(row * ICON_COLUMNS, (row + 1) * ICON_COLUMNS),
                    ).map((entries) => (
                      <Combobox.Row
                        key={entries[0]?.name}
                        className="grid grid-cols-[repeat(8,2rem)] gap-1"
                      >
                        {entries.map((entry) => (
                          <Combobox.Item
                            key={entry.name}
                            value={entry}
                            aria-label={entry.label}
                            title={entry.label}
                            className={cn(
                              "inline-flex size-8 cursor-pointer items-center justify-center rounded-xs text-muted-foreground outline-hidden data-highlighted:bg-accent data-highlighted:text-accent-foreground data-selected:bg-selection-soft data-selected:text-link",
                              entry === AUTOMATIC_ICON &&
                                "col-span-full w-full justify-start gap-2 px-2 text-sm",
                            )}
                          >
                            <entry.Icon className="size-4" aria-hidden="true" />
                            {entry === AUTOMATIC_ICON && entry.label}
                          </Combobox.Item>
                        ))}
                      </Combobox.Row>
                    ))}
                  </Combobox.Group>
                )}
              </Combobox.List>
            </Combobox.Popup>
          </Combobox.Positioner>
        </Combobox.Portal>
      </Combobox.Root>
    </div>
  );
}

/** Props of `IdentityFields`. */
type IdentityFieldsProps = FieldGroupProps & {
  /** True in the Settings tab: the slug is read-only and the profile list is hidden. */
  existing?: boolean;
  /** Image from the last MCP connection. */
  iconSrc?: string;
  /** Slugs of the other servers; a taken slug shows its error while the user types. */
  takenSlugs?: readonly string[];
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
  /** Names of the clients with this profile. */
  clients: string[];
};

/** Most client names that a profile row lists. */
const MAX_CLIENT_NAMES = 3;

/** Returns the note of a profile row: "Includes all servers" and the clients with the profile. */
function profileNote({ includesAll, clients }: ProfileRow): string {
  /** Client names, then the number of clients that do not fit. */
  const names =
    clients.length > MAX_CLIENT_NAMES
      ? `${clients.slice(0, MAX_CLIENT_NAMES).join(", ")}, and ${clients.length - MAX_CLIENT_NAMES} more`
      : clients.join(", ") || "No clients";
  return includesAll ? `Includes all servers. ${names}` : names;
}

/**
 * Step 3 fields: slug, display name, icon, description, profiles that include the server, and
 * the call timeout. The Settings tab shows the same fields without the profile list.
 */
export function IdentityFields({
  form,
  errors,
  existing,
  iconSrc,
  takenSlugs = [],
  onSlugEdit,
}: IdentityFieldsProps) {
  /** Profiles that can include the server. */
  const profiles = useListProfiles();
  /** Settings with the tool name separator, the default call timeout, and the client auth mode. */
  const settings = useGetSettings();
  /** Clients, which each profile row lists; the wizard only needs them for a new server. */
  const clients = useListClients({ query: { enabled: !existing } });
  /** Clients that the UI shows; undefined until both lists have loaded. */
  const shownClients =
    clients.data && settings.data
      ? visibleClients(clients.data, settings.data.clientAuthMode)
      : undefined;
  return (
    <div className="grid gap-4">
      <form.Field
        name="slug"
        listeners={{
          // The slug follows the slug rule while the user types: lower case, dashes for spaces.
          onChange: ({ value, fieldApi }) => {
            /** Typed value in the slug form. */
            const slug = value.toLowerCase().replace(/[\s_]/g, "-");
            if (slug !== value) {
              fieldApi.setValue(slug, { dontRunListeners: true });
            }
            onSlugEdit?.();
          },
        }}
      >
        {(field) => (
          <TextField
            {...MACHINE_TEXT}
            field={field}
            label="Tool prefix"
            hint={
              <>
                Cannot change after create. Tool names:{" "}
                <span className="font-mono text-foreground">
                  {field.state.value || "prefix"}
                  {settings.data?.toolSeparator ?? "__"}tool
                </span>
              </>
            }
            error={
              errors.slug ??
              (!existing && takenSlugs.includes(field.state.value.trim()) ? SLUG_TAKEN : undefined)
            }
            readOnly={existing}
            maxLength={32}
          />
        )}
      </form.Field>
      <div className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-3">
        <form.Field name="icon">
          {(field) => (
            <IconPicker iconSrc={iconSrc} value={field.state.value} onChange={field.handleChange} />
          )}
        </form.Field>
        <form.Field name="displayName">
          {(field) => <TextField field={field} label="Display name" error={errors[field.name]} />}
        </form.Field>
      </div>
      <form.Field name="description">
        {(field) => (
          <TextareaField
            field={field}
            label="Description"
            hint="Clients receive this text in the gateway instructions. Name the tasks that the server handles."
            optional
            error={errors[field.name]}
            rows={3}
          />
        )}
      </form.Field>
      {existing ? null : (
        <form.Field name="profileIds">
          {(field) => {
            /** IDs of the selected profiles, in the order of the create request. */
            const selected = field.state.value;
            /** IDs of the profiles that the list returned. */
            const listed = new Set((profiles.data ?? []).map((profile) => profile.id));
            /** Returns the names of the clients with a profile. */
            const clientsOf = (profileId: string) =>
              (shownClients ?? [])
                .filter((client) => client.profileId === profileId)
                .map((client) => client.name);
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
                clients: clientsOf(profile.id),
              })),
              ...(profiles.data ? selected.filter((id) => !listed.has(id)) : []).map((id) => ({
                id,
                name: id,
                includesAll: false,
                unlisted: true,
                clients: [],
              })),
            ];
            /** Number of clients that can use the server with the current selection. */
            const reach = rows
              .filter((row) => row.includesAll || selected.includes(row.id))
              .reduce((sum, row) => sum + row.clients.length, 0);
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
            const errorId = "server-profiles-error";
            return (
              <fieldset className="grid gap-1.5">
                <legend className="text-sm font-medium">Profiles</legend>
                {/* Without the clients or the settings, the reach of the server is unknown. */}
                {profiles.isError || clients.isError || settings.isError ? (
                  <LoadError queries={[profiles, clients, settings]} />
                ) : null}
                {profiles.isPending ? (
                  <div aria-busy="true" className="grid gap-2">
                    <Skeleton className="h-5 w-40" />
                    <Skeleton className="h-5 w-32" />
                  </div>
                ) : null}
                {profiles.data && rows.length === 0 ? (
                  <p className="text-muted-foreground">No profiles yet.</p>
                ) : null}
                {rows.map((row) => {
                  /** True when the API rejected this profile. */
                  const invalid = rejected.has(row.id);
                  return (
                    <Label key={row.id} className="font-normal">
                      <Checkbox
                        checked={row.includesAll || selected.includes(row.id)}
                        disabled={row.includesAll}
                        aria-invalid={invalid}
                        aria-describedby={invalid ? errorId : undefined}
                        onCheckedChange={(next) =>
                          field.handleChange(
                            next === true
                              ? [...selected, row.id]
                              : selected.filter((id) => id !== row.id),
                          )
                        }
                      />
                      <span className={cn(row.unlisted && "font-mono")}>{row.name}</span>
                      {shownClients && !row.unlisted ? (
                        <span className="text-xs text-muted-foreground">{profileNote(row)}</span>
                      ) : null}
                    </Label>
                  );
                })}
                {/* Without any client, there is nobody to select a profile for. */}
                {shownClients && shownClients.length > 0 && profiles.data ? (
                  <p
                    role="status"
                    className={cn("text-xs", reach > 0 ? "text-muted-foreground" : "text-warning")}
                    data-testid="server-reach"
                    data-count={reach}
                  >
                    {reach > 0
                      ? `${reach} ${reach === 1 ? "client gets" : "clients get"} this server.`
                      : "No client gets this server. Select a profile with clients."}
                  </p>
                ) : null}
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
      <form.Field name="callTimeoutSec">
        {(field) => (
          <StepperField
            field={field}
            label="Call timeout"
            hint="Leave empty to use the default call timeout from Settings."
            optional
            error={errors[field.name]}
            unit="s"
            min={1}
            max={600}
            step={1}
            format={{ useGrouping: false, maximumFractionDigits: 2 }}
            placeholder={
              settings.data ? String(settings.data.defaultCallTimeoutMs / 1000) : undefined
            }
          />
        )}
      </form.Field>
    </div>
  );
}
