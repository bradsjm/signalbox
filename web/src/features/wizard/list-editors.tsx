import {
  ArrowDown,
  ArrowUp,
  CircleCheck,
  CircleDashed,
  CircleX,
  FileUp,
  Plus,
  TriangleAlert,
  X,
} from "lucide-react";
import { type ReactNode, useId, useLayoutEffect, useRef, useState } from "react";
import { FieldGroup } from "@/components/field-shell";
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
import { Label } from "@/components/ui/label";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";
import { SecretSelect } from "./secret-select";
import { type MountRow, parseDotEnv, SECRET_NAME, splitTokens, type VarRow } from "./server-form";
import type { FieldErrors } from "./use-server-form";

/** Arguments of the row renderer of `RowList`. */
type RowArgs<T> = {
  /** Value of the row. */
  row: T;
  /** Position of the row. */
  index: number;
  /** Element id of the row error; the row controls list it in `aria-describedby`. */
  errorId: string;
  /** Replaces the row. */
  update: (next: T) => void;
  /** Replaces the row with pasted rows, reports the count, and focuses the last new row. */
  paste: (rows: T[]) => void;
};

/** Props that every list editor has. */
type EditorProps<T> = {
  /** Help text under the list. */
  hint?: string;
  /** Error of the whole list; it marks the first input. */
  error?: string;
  /** Current rows in order. */
  value: T[];
  /** Receives each change as a function of the current rows, so changes in one commit add up. */
  onChange: (change: (value: T[]) => T[]) => void;
};

/** Props of `RowList`. */
type RowListProps<T> = EditorProps<T> & {
  /** Visible group label. */
  label: string;
  /** Singular noun of one row, for example "Argument", in the button names and the paste status. */
  noun: string;
  /**
   * Column names above the rows of a list at least 32rem wide. With columns, each row is a card in
   * a narrower list and a subgrid row of `className` in a wider one; without them, a flex line.
   */
  columns?: string[];
  /** Grid template of the columns of a list at least 32rem wide. */
  className?: string;
  /** Value of a new row. */
  newRow: T;
  /** Shows the move up and move down buttons. */
  movable?: boolean;
  /** Extra buttons after the Add button. */
  actions?: ReactNode;
  /** Returns the error of one row. */
  rowError?: (index: number) => string | undefined;
  /** Renders the cells of one row before its buttons. */
  children: (args: RowArgs<T>) => ReactNode;
};

/** Move buttons of a row: the direction, the position change, and the icon. */
const MOVES = [
  ["up", -1, ArrowUp],
  ["down", 1, ArrowDown],
] as const;

/**
 * Row list of the token, variable, and mount editors (A1, A4, A10): a fieldset with the column
 * header row, the rows with their move and remove buttons and their error lines, and the Add
 * button. Add focuses the first text input of the new row; Remove focuses the Remove button of the
 * next row, or else Add; Move focuses the same arrow on the moved row, or the other arrow when that
 * one is disabled at the end of the list.
 */
function RowList<T>(props: RowListProps<T>) {
  const { label, hint, error, noun, columns, className, value: rows, onChange, newRow } = props;
  /** Id prefix of the group, its rows, and their errors. */
  const id = useId();
  /** Element that holds the rows; focus targets are searched in it. */
  const list = useRef<HTMLDivElement>(null);
  /** Polite result of the last paste, for example "Added 3 arguments." */
  const [status, setStatus] = useState("");
  /** Focus targets of the last row change, in order; the next commit of the rows uses them. */
  const pendingFocus = useRef<string[]>([]);
  /** Focuses the first element that matches a selector, in order, after the rows render. */
  const focusLater = (...selectors: string[]) => {
    pendingFocus.current = selectors;
  };
  // Moves the focus in the commit of the changed rows, before the next input event, so a late
  // focus cannot take the focus from a field that the user moved to in the meantime.
  // biome-ignore lint/correctness/useExhaustiveDependencies: the changed rows are the trigger
  useLayoutEffect(() => {
    /** First element that matches, in selector order. */
    const target = pendingFocus.current
      .map((selector) => list.current?.querySelector<HTMLElement>(selector))
      .find(Boolean);
    pendingFocus.current = [];
    target?.focus();
  }, [rows]);
  // Text inputs render no type attribute; switches and radios render typed hidden inputs.
  /** Selector of the first text input of a row. */
  const firstInput = (index: number) => `[data-row="${index}"] input:not([type])`;
  /** Swaps a row with its neighbor and keeps the focus on the moved row. */
  const move = (from: number, to: number, arrow: "up" | "down") => {
    onChange((list) =>
      list.map((row, i) => (i === from ? list[to] : i === to ? list[from] : row) as T),
    );
    focusLater(
      `[data-row="${to}"] [data-move="${arrow}"]:not(:disabled)`,
      `[data-row="${to}"] [data-move]:not(:disabled)`,
    );
  };
  return (
    <FieldGroup id={id} label={label} hint={hint} error={error} className="@container">
      <div ref={list} className={cn("grid gap-2", columns && className)}>
        {columns && rows.length > 0 ? (
          <div
            aria-hidden="true"
            className="hidden text-xs font-medium text-muted-foreground @lg:col-span-full @lg:grid @lg:grid-cols-subgrid"
          >
            {columns.map((column) => (
              <span key={column}>{column}</span>
            ))}
          </div>
        ) : null}
        {rows.map((row, index) => (
          <div
            // biome-ignore lint/suspicious/noArrayIndexKey: rows have no IDs and the API reports errors by index
            key={index}
            data-row={index}
            className={cn(
              "flex flex-wrap items-center gap-1.5",
              columns &&
                "rounded-md border p-2.5 @lg:col-span-full @lg:grid @lg:grid-cols-subgrid @lg:border-0 @lg:p-0",
            )}
          >
            {props.children({
              row,
              index,
              errorId: `${id}-${index}-error`,
              update: (next) => onChange((list) => list.with(index, next)),
              paste: (pasted) => {
                onChange((list) => list.toSpliced(index, 1, ...pasted));
                setStatus(
                  `Added ${pasted.length} ${noun.toLowerCase()}${pasted.length === 1 ? "" : "s"}.`,
                );
                focusLater(firstInput(index + pasted.length - 1));
              },
            })}
            {props.movable
              ? MOVES.map(([arrow, step, Icon]) => (
                  <Button
                    key={arrow}
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    data-move={arrow}
                    aria-label={`Move ${arrow} ${noun} ${index + 1}`}
                    disabled={index + step < 0 || index + step >= rows.length}
                    onClick={() => move(index, index + step, arrow)}
                  >
                    <Icon />
                  </Button>
                ))
              : null}
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              data-remove
              aria-label={`Remove ${noun.toLowerCase()} ${index + 1}`}
              className="ml-auto @lg:ml-0"
              onClick={() => {
                onChange((list) => list.toSpliced(index, 1));
                focusLater(`[data-row="${index}"] [data-remove]`, "[data-add]");
              }}
            >
              <X />
            </Button>
            <p
              id={`${id}-${index}-error`}
              className="basis-full text-xs text-destructive empty:hidden @lg:col-span-full"
            >
              {props.rowError?.(index)}
            </p>
          </div>
        ))}
        <div className="flex flex-wrap gap-1.5 @lg:col-span-full">
          <Button
            type="button"
            variant="outline"
            size="sm"
            data-add
            onClick={() => {
              onChange((list) => [...list, newRow]);
              focusLater(firstInput(rows.length));
            }}
          >
            <Plus />
            Add {noun.toLowerCase()}
          </Button>
          {props.actions}
        </div>
      </div>
      <p role="status" className="sr-only">
        {status}
      </p>
    </FieldGroup>
  );
}

/** Cell of a row card with its column name, which shows only on the card of a narrow list. */
function Cell({ caption, children }: { caption: string; children: ReactNode }) {
  return (
    <div className="grid min-w-0 basis-full gap-1">
      <span aria-hidden="true" className="text-xs text-muted-foreground @lg:hidden">
        {caption}
      </span>
      {children}
    </div>
  );
}

/** Attributes of a machine-text input: monospace, no capitals, no correction, no spell check. */
export const MACHINE_TEXT = {
  autoCapitalize: "none",
  autoCorrect: "off",
  spellCheck: false,
  className: "font-mono",
} as const;

/** Props of `TokenListEditor`. */
type TokenListEditorProps = EditorProps<string> & {
  /** Visible group label, for example "Arguments". */
  label: string;
  /** Singular name of one token, for example "Argument", in the accessible names. */
  noun: string;
};

/**
 * Editor for an ordered list of command or argument tokens. A paste of text with whitespace
 * outside quotes splits it into one token for each argument (A11).
 */
export function TokenListEditor(props: TokenListEditorProps) {
  return (
    <RowList {...props} newRow="" movable>
      {({ row, index, errorId, update, paste }) => (
        <Input
          {...MACHINE_TEXT}
          aria-label={`${props.noun} ${index + 1}`}
          aria-invalid={index === 0 && Boolean(props.error)}
          aria-describedby={errorId}
          className="w-auto flex-1 font-mono"
          value={row}
          onChange={(event) => update(event.target.value)}
          onPaste={(event) => {
            /** Input that receives the paste. */
            const input = event.currentTarget;
            /** Arguments of the text after the paste replaces the selection. */
            const tokens = splitTokens(
              input.value.slice(0, input.selectionStart ?? 0) +
                event.clipboardData.getData("text") +
                input.value.slice(input.selectionEnd ?? input.value.length),
            );
            if (tokens.length > 1) {
              event.preventDefault();
              paste(tokens);
            }
          }}
        />
      )}
    </RowList>
  );
}

/** Look of a row status kind: its icon and its color. */
const STATUS_LOOK = {
  ok: [CircleCheck, "text-success"],
  warn: [TriangleAlert, "text-warning"],
  bad: [CircleX, "text-destructive"],
  none: [CircleDashed, "text-muted-foreground"],
} as const;

/**
 * Status of a variable row: its text, and its kind. An `advice` status is an amber button that
 * applies the advice: a secret for a credential name (A8), or bearer authentication for an
 * Authorization header (A2). An empty name is neutral, so a new row does not start red (A5).
 */
function rowStatus(
  row: VarRow,
  namePattern: RegExp,
  duplicate: boolean,
  bearer: boolean,
): [string, keyof typeof STATUS_LOOK | "advice"] {
  if (row.name === "") {
    return ["No name", "none"];
  }
  if (bearer) {
    return ["Use bearer authentication", "advice"];
  }
  if (!namePattern.test(row.name)) {
    return ["Invalid name", "bad"];
  }
  if (duplicate) {
    return ["Duplicate name", "bad"];
  }
  if (row.secret) {
    return row.secretId ? ["Set", "ok"] : ["Missing secret", "warn"];
  }
  if (row.literal === "") {
    return ["Missing value", "warn"];
  }
  return SECRET_NAME.test(row.name) ? ["Use a secret", "advice"] : ["Set", "ok"];
}

/** Returns a variable row with a literal value. */
function literalRow(name: string, literal: string): VarRow {
  return { name, literal, secret: false, secretId: "" };
}

/** Props of `DotEnvDialog`. */
type DotEnvDialogProps = {
  /** Current rows; rows that use a secret stay. */
  rows: VarRow[];
  /** Receives the rows after the import. */
  onImport: (rows: VarRow[]) => void;
  /** Closes the dialog. */
  onClose: () => void;
};

/**
 * Dialog that imports `KEY=value` lines from a file or pasted text (A12). A live summary names the
 * count, the skipped lines, and the secret rows that stay. A name that exists gets the new value.
 */
function DotEnvDialog({ rows, onImport, onClose }: DotEnvDialogProps) {
  /** Text typed, pasted, or read from the file. */
  const [text, setText] = useState("");
  /** Id of the summary, which describes the text area. */
  const summaryId = useId();
  /** Variables and invalid lines of the text. */
  const result = parseDotEnv(text);
  /** Names of the rows that use a secret; the import keeps them. */
  const secretNames = new Set(rows.filter((row) => row.secret).map((row) => row.name));
  /** Values to import by name; a later line wins. */
  const vars = new Map(
    result.vars.filter((v) => !secretNames.has(v.name)).map((v) => [v.name, v.value]),
  );
  /** Names whose secret rows stay. */
  const kept = result.vars.filter((v) => secretNames.has(v.name)).map((v) => v.name);
  /** Line numbers of the skipped lines. */
  const skipped = result.invalid.map((line) => line.line);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Load .env</DialogTitle>
          <DialogDescription>
            One KEY=value pair for each line. Lines that start with # are ignored.
          </DialogDescription>
        </DialogHeader>
        <Input
          type="file"
          accept=".env,text/plain"
          aria-label="Choose file"
          onChange={async (event) => setText((await event.target.files?.[0]?.text()) ?? text)}
        />
        <Textarea
          {...MACHINE_TEXT}
          aria-label="Contents of .env"
          aria-describedby={summaryId}
          rows={8}
          value={text}
          onChange={(event) => setText(event.target.value)}
        />
        <p id={summaryId} className="text-xs text-muted-foreground">
          {vars.size} {vars.size === 1 ? "variable" : "variables"}.
          {skipped.length > 0
            ? ` Skips ${skipped.length === 1 ? "line" : "lines"} ${skipped.join(", ")}.`
            : null}
          {kept.length > 0 ? ` Keeps the secret of ${kept.join(", ")}.` : null}
        </p>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            type="button"
            disabled={vars.size === 0}
            onClick={() => {
              onImport([
                ...rows.map((row) =>
                  vars.has(row.name) ? { ...row, literal: vars.get(row.name) ?? "" } : row,
                ),
                ...[...vars]
                  .filter(([name]) => !rows.some((row) => row.name === name))
                  .map(([name, literal]) => literalRow(name, literal)),
              ]);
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

/** Props of `VarEditor`. */
type VarEditorProps = Omit<EditorProps<VarRow>, "error"> & {
  /** Visible group label, for example "Environment variables". */
  label: string;
  /** Singular noun of one row, for example "Variable", used in accessible names. */
  noun: string;
  /** Form path of the row list, for example `spec.env`; error keys start with it. */
  path: "spec.env" | "spec.remote.headers";
  /** Pattern that a valid name matches. */
  namePattern: RegExp;
  /** Shows the "Load .env" button and splits a pasted `KEY=value` text into rows (A11). */
  allowDotEnv?: boolean;
  /** Messages to show by field name. */
  errors: FieldErrors;
  /** Moves an Authorization header row to bearer authentication; it adds the advice button. */
  onUseBearer?: (index: number) => void;
};

/**
 * Editor for environment variables or headers: each row has a name, a literal value or a secret,
 * a secret toggle, and a status. Names compare case-insensitively for headers.
 */
export function VarEditor(props: VarEditorProps) {
  const { noun, path, namePattern, value, onChange, errors, onUseBearer } = props;
  /** True while the .env dialog is open. */
  const [importing, setImporting] = useState(false);
  /** Returns the name as the gateway compares it. */
  const nameKey = (name: string) => (path === "spec.env" ? name : name.toLowerCase());

  /** Name message and value message of a row, at the API locations. */
  const messages = (index: number) => {
    /** Location of the row. */
    const at = `${path}[${index}]`;
    return [
      errors[`${at}.name`],
      errors[at] ?? errors[`${at}.literal`] ?? errors[`${at}.secretId`],
    ];
  };
  return (
    <>
      <RowList
        {...props}
        error={errors[path]}
        columns={["Name", "Value"]}
        className="@lg:grid-cols-[fit-content(18rem)_minmax(8rem,1fr)_auto_auto_auto]"
        newRow={literalRow("", "")}
        rowError={(index) => messages(index).find(Boolean)}
        actions={
          props.allowDotEnv ? (
            <Button type="button" variant="outline" size="sm" onClick={() => setImporting(true)}>
              <FileUp />
              Load .env
            </Button>
          ) : null
        }
      >
        {({ row, index, errorId, update, paste }) => {
          /** Name and value messages of the row. */
          const [nameError, valueError] = messages(index);
          /** True for an Authorization header that bearer authentication replaces. */
          const bearer = Boolean(onUseBearer) && row.name.toLowerCase() === "authorization";
          /** Status text and kind of the row. */
          const [text, kind] = rowStatus(
            row,
            namePattern,
            value.slice(0, index).some((other) => nameKey(other.name) === nameKey(row.name)),
            bearer,
          );
          /** Icon and color of a plain status. */
          const [Icon, color] = STATUS_LOOK[kind === "advice" ? "warn" : kind];
          return (
            <>
              <Cell caption="Name">
                <Input
                  {...MACHINE_TEXT}
                  aria-label={`${noun} ${index + 1} name`}
                  aria-invalid={Boolean(nameError) || (index === 0 && Boolean(errors[path]))}
                  aria-describedby={errorId}
                  className="min-w-32 font-mono field-sizing-content"
                  value={row.name}
                  onChange={(event) => update({ ...row, name: event.target.value })}
                  onPaste={(event) => {
                    /** Pasted text. */
                    const pasted = event.clipboardData.getData("text");
                    /** Variables of a pasted `KEY=value` text. */
                    const vars =
                      /[=\n]/.test(pasted) && props.allowDotEnv ? parseDotEnv(pasted).vars : [];
                    if (vars.length > 0) {
                      event.preventDefault();
                      paste(vars.map((v) => literalRow(v.name, v.value)));
                    }
                  }}
                />
              </Cell>
              <Cell caption="Value">
                {row.secret ? (
                  <SecretSelect
                    label={`${noun} ${index + 1}`}
                    initialName={row.name}
                    invalid={Boolean(valueError)}
                    describedBy={errorId}
                    value={row.secretId}
                    onChange={(secretId) => update({ ...row, secretId })}
                  />
                ) : (
                  <Input
                    {...MACHINE_TEXT}
                    aria-label={`${noun} ${index + 1} value`}
                    aria-invalid={Boolean(valueError)}
                    aria-describedby={errorId}
                    autoComplete="off"
                    value={row.literal}
                    onChange={(event) => update({ ...row, literal: event.target.value })}
                  />
                )}
              </Cell>
              <Label className="gap-1.5 font-normal">
                <Switch
                  size="sm"
                  checked={row.secret}
                  onCheckedChange={(secret) => update({ ...row, secret })}
                  aria-label={`${noun} ${index + 1} from a secret`}
                />
                Secret
              </Label>
              {kind === "advice" ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  aria-label={`${text} for ${noun.toLowerCase()} ${index + 1}`}
                  className="text-warning hover:text-warning"
                  onClick={() => (bearer ? onUseBearer?.(index) : update({ ...row, secret: true }))}
                >
                  <TriangleAlert />
                  {text}
                </Button>
              ) : (
                <span
                  className={cn("inline-flex items-center gap-1 text-xs whitespace-nowrap", color)}
                >
                  <Icon className="size-3.5" aria-hidden="true" />
                  {text}
                </span>
              )}
            </>
          );
        }}
      </RowList>
      {importing ? (
        <DotEnvDialog
          rows={value}
          onImport={(rows) => onChange(() => rows)}
          onClose={() => setImporting(false)}
        />
      ) : null}
    </>
  );
}

/** Props of `MountsEditor`; the hint states the path rule of the current Docker mode. */
type MountsEditorProps = EditorProps<MountRow>;

/** Editor for the mount rows of the Advanced section; the source label follows the mount type. */
export function MountsEditor(props: MountsEditorProps) {
  return (
    <RowList
      {...props}
      label="Mounts"
      noun="Mount"
      columns={["Type", "Source", "Container path"]}
      className="@lg:grid-cols-[auto_minmax(0,1fr)_minmax(0,1fr)_auto_auto]"
      newRow={{ type: "bind", source: "", target: "", readOnly: true }}
    >
      {({ row, index, errorId, update }) => {
        /** Name of the source for the mount type. */
        const source = row.type === "bind" ? "Host path" : "Volume name";
        return (
          <>
            <Cell caption="Type">
              <SegmentedControl
                aria-label={`Mount ${index + 1} type`}
                options={[
                  { value: "bind", label: "Bind" },
                  { value: "volume", label: "Volume" },
                ]}
                value={row.type}
                onValueChange={(type) => update({ ...row, type })}
              />
            </Cell>
            <Cell caption={source}>
              <Input
                {...MACHINE_TEXT}
                aria-label={`Mount ${index + 1} ${source.toLowerCase()}`}
                aria-invalid={index === 0 && Boolean(props.error)}
                aria-describedby={errorId}
                placeholder={source}
                value={row.source}
                onChange={(event) => update({ ...row, source: event.target.value })}
              />
            </Cell>
            <Cell caption="Container path">
              <Input
                {...MACHINE_TEXT}
                aria-label={`Mount ${index + 1} container path`}
                aria-describedby={errorId}
                value={row.target}
                onChange={(event) => update({ ...row, target: event.target.value })}
              />
            </Cell>
            <Label className="gap-1.5 font-normal">
              <Switch
                size="sm"
                checked={row.readOnly}
                onCheckedChange={(readOnly) => update({ ...row, readOnly })}
                aria-label={`Mount ${index + 1} read-only`}
              />
              Read-only
            </Label>
          </>
        );
      }}
    </RowList>
  );
}
