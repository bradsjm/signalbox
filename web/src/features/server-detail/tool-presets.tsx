import { useQueryClient } from "@tanstack/react-query";
import { Pencil, Plus, Trash2 } from "lucide-react";
import {
  getListToolPresetsQueryKey,
  type ToolPreset,
  useDeleteToolPreset,
} from "@/api/gen/signalbox";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { RowActionsMenu } from "@/components/row-actions-menu";
import { Button } from "@/components/ui/button";
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";

/** Props of `ToolPresets`. */
type ToolPresetsProps = {
  /** Name of the base tool. */
  toolName: string;
  /** Presets of the base tool, ordered by name. */
  presets: ToolPreset[];
  /** Opens the preset sheet: with a preset to edit it, without one to add a new preset. */
  onEdit: (preset?: ToolPreset) => void;
  /** Opens the delete confirmation of a preset. */
  onDelete: (preset: ToolPreset) => void;
};

/**
 * Presets section of an expanded tool row: a table with the name, the fixed values, and the
 * description of each preset, an actions menu per row, and the Add preset button.
 */
export function ToolPresets({ toolName, presets, onEdit, onDelete }: ToolPresetsProps) {
  /** ID of the section heading. */
  const headingId = `presets-${toolName.replace(/[^A-Za-z0-9_-]/g, "-")}`;
  return (
    <section className="grid gap-2" aria-labelledby={headingId}>
      {/* The button follows the heading, so it stays in view when a narrow table scrolls sideways. */}
      <div className="flex min-h-8 items-center gap-3">
        <h3 id={headingId} className="sb-heading">
          Presets
        </h3>
        <Button
          type="button"
          variant="outline"
          size="sm"
          data-testid={`add-preset-${toolName}`}
          onClick={() => onEdit()}
        >
          <Plus aria-hidden="true" />
          Add preset
        </Button>
      </div>
      {presets.length === 0 ? (
        <p className="text-muted-foreground">
          No presets. A preset exposes this tool again with fixed parameter values.
        </p>
      ) : (
        <Table>
          <caption className="sr-only">Presets of {toolName}</caption>
          <TableHeader>
            <TableRow>
              <TableHead scope="col">Name</TableHead>
              <TableHead scope="col">Fixed values</TableHead>
              <TableHead scope="col">Description</TableHead>
              <TableHead scope="col" className="w-10">
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {presets.map((preset) => (
              <TableRow key={preset.id} data-testid={`preset-${preset.name}`}>
                <TableCell className="align-top font-mono">{preset.name}</TableCell>
                <TableCell className="align-top">
                  {/* One `name: JSON value` line per fixed argument; hover shows a cut value. */}
                  {Object.keys(preset.arguments).length === 0 ? (
                    <span className="text-muted-foreground">None</span>
                  ) : (
                    <ul className="m-0 grid list-none gap-0.5 p-0 font-mono text-xs">
                      {Object.entries(preset.arguments).map(([name, value]) => (
                        <li
                          key={name}
                          className="max-w-72 truncate"
                          title={`${name}: ${JSON.stringify(value)}`}
                        >
                          {name}: {JSON.stringify(value)}
                        </li>
                      ))}
                    </ul>
                  )}
                </TableCell>
                <TableCell className="align-top whitespace-normal text-muted-foreground">
                  {preset.description || "Base tool description"}
                </TableCell>
                <TableCell className="text-right align-top">
                  <RowActionsMenu label={`Actions for preset ${preset.name}`}>
                    <DropdownMenuItem onSelect={() => onEdit(preset)}>
                      <Pencil aria-hidden="true" />
                      Edit preset
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" onSelect={() => onDelete(preset)}>
                      <Trash2 aria-hidden="true" />
                      Delete preset
                    </DropdownMenuItem>
                  </RowActionsMenu>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </section>
  );
}

/** Props of `DeletePresetDialog`. */
type DeletePresetDialogProps = {
  /** ID of the server that owns the preset. */
  serverId: string;
  /** Preset to delete; the dialog is closed while it is undefined. */
  preset: ToolPreset | undefined;
  /** Full exposed name of the preset tool, for the consequence text. */
  exposedName: string;
  /** Closes the dialog. */
  onClose: () => void;
};

/**
 * Delete confirmation of a preset; the preset tool leaves every profile. A failed delete shows in
 * the dialog, and the preset list reloads either way.
 */
export function DeletePresetDialog({
  serverId,
  preset,
  exposedName,
  onClose,
}: DeletePresetDialogProps) {
  /** Query client that refreshes the presets after a delete. */
  const queryClient = useQueryClient();
  /** Mutation that deletes a preset. */
  const remove = useDeleteToolPreset();
  return (
    <ConfirmDialog
      open={preset !== undefined}
      onOpenChange={(open) => !open && onClose()}
      title={<>Delete preset {preset?.name}?</>}
      description={
        <>
          Profiles that include it lose the tool{" "}
          <span className="font-mono wrap-anywhere">{exposedName}</span>.
        </>
      }
      confirmLabel="Delete preset"
      onConfirm={async () => {
        try {
          await remove.mutateAsync({ id: serverId, presetId: preset?.id ?? "" });
        } finally {
          await Promise.all([
            queryClient.invalidateQueries({ queryKey: getListToolPresetsQueryKey(serverId) }),
            queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] }),
          ]);
        }
      }}
    />
  );
}
