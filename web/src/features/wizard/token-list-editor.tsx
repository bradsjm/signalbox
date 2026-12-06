import { ArrowDown, ArrowUp, Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

/** Props of `TokenListEditor`. */
type TokenListEditorProps = {
  /** Visible group label, for example "Arguments". */
  label: string;
  /** Singular name of one token, used in the accessible names of its controls. */
  itemLabel: string;
  /** Help text under the list. */
  hint?: string;
  /** Error message of the list. */
  error?: string;
  /** Current tokens in order. */
  value: string[];
  /** Receives the new token list after an add, edit, remove, or move. */
  onChange: (value: string[]) => void;
};

/** Editor for an ordered list of command or argument tokens with add, edit, remove, and move buttons. */
export function TokenListEditor({
  label,
  itemLabel,
  hint,
  error,
  value,
  onChange,
}: TokenListEditorProps) {
  /** Returns a copy of the list with the tokens at two positions swapped. */
  const swap = (from: number, to: number): string[] => {
    /** Copy that the swap changes. */
    const next = [...value];
    [next[from], next[to]] = [next[to] ?? "", next[from] ?? ""];
    return next;
  };
  return (
    <fieldset className="grid gap-1.5">
      <legend className="text-sm font-medium">{label}</legend>
      {value.map((token, index) => (
        // The list has no stable IDs, so the position is the key.
        // biome-ignore lint/suspicious/noArrayIndexKey: tokens are plain strings without IDs
        <div key={index} className="flex items-center gap-1.5">
          <Input
            aria-label={`${itemLabel} ${index + 1}`}
            className="font-mono"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            value={token}
            onChange={(event) =>
              onChange(value.map((current, i) => (i === index ? event.target.value : current)))
            }
          />
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`Move up ${itemLabel} ${index + 1}`}
            disabled={index === 0}
            onClick={() => onChange(swap(index, index - 1))}
          >
            <ArrowUp />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`Move down ${itemLabel} ${index + 1}`}
            disabled={index === value.length - 1}
            onClick={() => onChange(swap(index, index + 1))}
          >
            <ArrowDown />
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={`Remove ${itemLabel} ${index + 1}`}
            onClick={() => onChange(value.filter((_, i) => i !== index))}
          >
            <X />
          </Button>
        </div>
      ))}
      <div>
        <Button type="button" variant="outline" size="sm" onClick={() => onChange([...value, ""])}>
          <Plus />
          Add {itemLabel.toLowerCase()}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground empty:hidden">{hint}</p>
      <p aria-live="polite" className="text-xs text-destructive empty:hidden">
        {error}
      </p>
    </fieldset>
  );
}
