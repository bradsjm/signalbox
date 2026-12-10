import { CircleCheck, CircleX, FileUp, Plus, TriangleAlert, X } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";
import { SecretSelect } from "./secret-select";
import { parseDotEnv, type VarRow } from "./server-form";
import type { FieldErrors } from "./use-server-form";

/** Props of `VarEditor`. */
type VarEditorProps = {
  /** Visible group label, for example "Environment variables". */
  label: string;
  /** Singular noun of one row, for example "Variable", used in accessible names. */
  noun: string;
  /** Form path of the row list, for example `spec.env`; error keys start with it. */
  path: string;
  /** Pattern that a valid name matches. */
  namePattern: RegExp;
  /** Help text under the list. */
  hint?: string;
  /** Shows the "Load .env" button. */
  allowDotEnv?: boolean;
  /** Current rows. */
  value: VarRow[];
  /** Receives the new rows after any change. */
  onChange: (value: VarRow[]) => void;
  /** Current error messages by field name. */
  errors: FieldErrors;
};

/** Status of one row: its icon and text. */
function rowStatus(
  row: VarRow,
  namePattern: RegExp,
): { text: string; kind: "ok" | "warn" | "bad" } {
  if (!namePattern.test(row.name)) {
    return { text: "Invalid name", kind: "bad" };
  }
  if (row.secret) {
    return row.secretId ? { text: "Set", kind: "ok" } : { text: "Missing secret", kind: "warn" };
  }
  return row.literal === "" ? { text: "Missing value", kind: "warn" } : { text: "Set", kind: "ok" };
}

/** Props of `StatusLabel`. */
type StatusLabelProps = {
  /** Status text, for example Set or Invalid name. */
  text: string;
  /** Status kind that picks the icon and the color. */
  kind: "ok" | "warn" | "bad";
};

/** Icon and text that show the status of a row; the text keeps the status readable without color. */
function StatusLabel({ text, kind }: StatusLabelProps) {
  /** Icon for the status kind. */
  const Icon = kind === "ok" ? CircleCheck : kind === "warn" ? TriangleAlert : CircleX;
  /** Color class for the status kind. */
  const color =
    kind === "ok" ? "text-success" : kind === "warn" ? "text-warning" : "text-destructive";
  return (
    <span className={`inline-flex items-center gap-1 text-xs whitespace-nowrap ${color}`}>
      <Icon className="size-3.5" aria-hidden="true" />
      {text}
    </span>
  );
}

/** Props of `DotEnvDialog`. */
type DotEnvDialogProps = {
  /** Receives the valid variables of the pasted text. */
  onImport: (vars: { name: string; value: string }[]) => void;
  /** Closes the dialog. */
  onClose: () => void;
};

/** Dialog that imports `KEY=value` lines into the row list. */
function DotEnvDialog({ onImport, onClose }: DotEnvDialogProps) {
  /** Text typed or pasted into the dialog. */
  const [text, setText] = useState("");
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Load .env</DialogTitle>
          <DialogDescription>
            One KEY=value pair for each line. Lines that start with # are ignored.
          </DialogDescription>
        </DialogHeader>
        <Textarea
          aria-label="Contents of .env"
          rows={8}
          className="font-mono"
          spellCheck={false}
          autoCapitalize="none"
          value={text}
          onChange={(event) => setText(event.target.value)}
        />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            onClick={() => {
              /** Parsed variables and skipped lines. */
              const result = parseDotEnv(text);
              onImport(result.vars);
              if (result.invalid.length > 0) {
                toast.warning(
                  `Skipped ${result.invalid.length} invalid ${result.invalid.length === 1 ? "line" : "lines"}: ${result.invalid.map((item) => item.line).join(", ")}.`,
                );
              }
              onClose();
            }}
          >
            Import variables
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/**
 * Editor for environment variables or headers: each row has a name, a literal value or a secret,
 * a secret toggle, and a status. The secret toggle swaps the value input for a secret picker.
 */
export function VarEditor({
  label,
  noun,
  path,
  namePattern,
  hint,
  allowDotEnv,
  value,
  onChange,
  errors,
}: VarEditorProps) {
  /** True while the .env dialog is open. */
  const [importing, setImporting] = useState(false);
  /** Returns a copy of the rows with one row replaced by its changed version. */
  const patch = (index: number, change: Partial<VarRow>): VarRow[] =>
    value.map((row, i) => (i === index ? { ...row, ...change } : row));
  return (
    <fieldset className="grid gap-2">
      <legend className="text-sm font-medium">{label}</legend>
      {value.map((row, index) => {
        /** Status of the row. */
        const status = rowStatus(row, namePattern);
        /** First server error that belongs to the row. */
        const rowError = Object.entries(errors).find(([key]) =>
          key.startsWith(`${path}[${index}]`),
        )?.[1];
        return (
          // biome-ignore lint/suspicious/noArrayIndexKey: rows have no IDs and the API reports errors by index
          <div key={index} className="grid gap-1">
            <div className="flex flex-wrap items-center gap-1.5">
              <Input
                aria-label={`${noun} ${index + 1} name`}
                className="w-48 font-mono"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                value={row.name}
                onChange={(event) => onChange(patch(index, { name: event.target.value }))}
              />
              {/* The secret picker and its Create secret button need about 18rem; a smaller minimum
                  lets them overflow onto the Secret switch instead of wrapping the row. */}
              <div className={cn("flex-1", row.secret ? "min-w-72" : "min-w-48")}>
                {row.secret ? (
                  <SecretSelect
                    label={`${noun} ${index + 1}`}
                    value={row.secretId}
                    onChange={(secretId) => onChange(patch(index, { secretId }))}
                  />
                ) : (
                  <Input
                    aria-label={`${noun} ${index + 1} value`}
                    className="font-mono"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                    autoComplete="off"
                    value={row.literal}
                    onChange={(event) => onChange(patch(index, { literal: event.target.value }))}
                  />
                )}
              </div>
              {/* biome-ignore lint/a11y/noLabelWithoutControl: the label wraps a Radix switch button */}
              <label className="flex items-center gap-1.5 text-sm">
                <Switch
                  size="sm"
                  checked={row.secret}
                  onCheckedChange={(secret) => onChange(patch(index, { secret }))}
                  aria-label={`${noun} ${index + 1} from a secret`}
                />
                Secret
              </label>
              <StatusLabel {...status} />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={`Remove ${noun.toLowerCase()} ${index + 1}`}
                onClick={() => onChange(value.filter((_, i) => i !== index))}
              >
                <X />
              </Button>
            </div>
            <p aria-live="polite" className="text-xs text-destructive empty:hidden">
              {rowError}
            </p>
          </div>
        );
      })}
      <div className="flex gap-1.5">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            onChange([...value, { name: "", literal: "", secret: false, secretId: "" }])
          }
        >
          <Plus />
          Add {noun.toLowerCase()}
        </Button>
        {allowDotEnv ? (
          <Button type="button" variant="outline" size="sm" onClick={() => setImporting(true)}>
            <FileUp />
            Load .env
          </Button>
        ) : null}
      </div>
      <p className="text-xs text-muted-foreground empty:hidden">{hint}</p>
      <p aria-live="polite" className="text-xs text-destructive empty:hidden">
        {errors[path]}
      </p>
      {importing ? (
        <DotEnvDialog
          onImport={(vars) => {
            /** Rows after the import: a name that exists gets the new literal value. */
            let next = [...value];
            /** One imported variable. */
            for (const variable of vars) {
              /** Position of an existing row with the same name. */
              const at = next.findIndex((row) => row.name === variable.name);
              if (at >= 0) {
                next = next.map((row, i) =>
                  i === at ? { ...row, literal: variable.value, secret: false } : row,
                );
              } else {
                next.push({
                  name: variable.name,
                  literal: variable.value,
                  secret: false,
                  secretId: "",
                });
              }
            }
            onChange(next);
          }}
          onClose={() => setImporting(false)}
        />
      ) : null}
    </fieldset>
  );
}
