import { Button } from "@/components/ui/button";

/** Props of `SettingsFooter`. */
type SettingsFooterProps = {
  /** True while the form differs from the saved values. */
  dirty: boolean;
  /** True while a save request runs. */
  saving: boolean;
  /** Resets the form to the saved values. */
  onCancel: () => void;
};

/** Footer of a settings form: the unsaved-changes text, Cancel, and Save. */
export function SettingsFooter({ dirty, saving, onCancel }: SettingsFooterProps) {
  return (
    <div className="flex items-center justify-end gap-2 border-t border-border pt-4">
      {dirty ? (
        <span className="mr-auto text-xs text-muted-foreground">Unsaved changes</span>
      ) : null}
      <Button type="button" variant="outline" disabled={!dirty || saving} onClick={onCancel}>
        Cancel
      </Button>
      <Button type="submit" disabled={saving}>
        Save
      </Button>
    </div>
  );
}
