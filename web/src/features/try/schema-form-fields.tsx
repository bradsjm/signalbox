import { Plus, X } from "lucide-react";
import type { ChangeEvent, ComponentProps, ReactNode } from "react";
import { type FieldControlProps, FieldShell } from "@/components/field-shell";
import { Chip } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Combobox } from "@/components/ui/combobox";
import { Input } from "@/components/ui/input";
import { SegmentedControl } from "@/components/ui/segmented-control";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";
import {
  type EnumOption,
  errorMessage,
  type FieldError,
  type FieldModel,
  type FormValue,
  type FormValues,
  isRecord,
  localDateTime,
  parseJson,
  rfc3339,
} from "./schema-form";

/** Select and segmented value that stands for an unset optional value. */
const UNSET = "__unset__";

/** Attributes that keep the browser from changing machine text: no capitals, corrections, or autofill. */
const MACHINE_TEXT = {
  autoCapitalize: "none",
  autoCorrect: "off",
  autoComplete: "off",
  spellCheck: false,
} as const;

/** Options of an optional boolean. */
const BOOLEAN_OPTIONS = [
  { value: UNSET, label: "Not set" },
  { value: "true", label: "True" },
  { value: "false", label: "False" },
];

/** Schema keywords of value limits, with the hint text before the limit. */
const LIMITS = [
  ["minimum", "minimum"],
  ["maximum", "maximum"],
  ["exclusiveMinimum", "greater than"],
  ["exclusiveMaximum", "less than"],
  ["minLength", "minimum length"],
  ["maxLength", "maximum length"],
] as const;

/** Linking attributes of a control: from the field shell, or an id and a name for a list item. */
type ControlAttributes = Partial<FieldControlProps> & { "aria-label"?: string };

/** Props of `SchemaFormFields`. */
type SchemaFormFieldsProps = {
  /** Fields of one object level. */
  fields: FieldModel[];
  /** Values of the level by property name. */
  values: FormValues;
  /** Errors of the whole form by field path. */
  errors: Record<string, FieldError>;
  /** Receives the changed values of the level. */
  onChange: (values: FormValues) => void;
  /** Prefix of the element ids, unique within the page. */
  idPrefix: string;
};

/** Returns a schema value as display text: a string as it is, any other value as JSON. */
function shown(value: unknown): string {
  return typeof value === "string" ? value : JSON.stringify(value);
}

/** Label of a generated field: the title and the mono property name, then "Required" and "JSON". */
function FieldLabel({ field }: { field: FieldModel }) {
  /** True when the schema has a title, so the property name follows it in Ink 3. */
  const titled = field.label !== field.name;
  return (
    <>
      {titled ? field.label : null}
      {field.name ? (
        <span className={cn("font-mono", titled && "font-normal text-muted-foreground")}>
          {field.name}
        </span>
      ) : null}
      {field.required ? (
        <span className="text-2xs font-normal text-muted-foreground">Required</span>
      ) : null}
      {field.kind === "json" ? <Chip>JSON</Chip> : null}
    </>
  );
}

/** Hint of a generated field: the description, then one line with the limits and the default. */
function fieldHint(field: FieldModel): ReactNode {
  /** Number kind and limits as one sentence without its period. */
  const line = [
    field.kind === "number" ? (field.integer ? "Whole number" : "Number") : "",
    ...LIMITS.map(([key, text]) =>
      typeof field.schema[key] === "number" ? `${text} ${field.schema[key]}` : "",
    ),
  ]
    .filter(Boolean)
    .join(", ");
  /** Regular expression of a string field. */
  const pattern = field.kind === "string" ? shown(field.schema.pattern ?? "") : "";
  /** Schema default of a simple field; list, object, and JSON values show in the field. */
  const fallback = ["list", "object", "json"].includes(field.kind) ? null : field.schema.default;
  return (
    <>
      {field.description}
      {line || pattern || fallback != null ? (
        <span className="block">
          {line ? `${line.charAt(0).toUpperCase()}${line.slice(1)}. ` : null}
          {pattern ? (
            <>
              Pattern <span className="font-mono">{pattern}</span>.{" "}
            </>
          ) : null}
          {fallback != null ? `Default: ${shown(fallback)}.` : null}
        </span>
      ) : null}
    </>
  );
}

/** Props of `EnumSelect`. */
type EnumSelectProps = {
  /** Linking attributes of the trigger. */
  control: ControlAttributes;
  /** Allowed values. */
  options: EnumOption[];
  /** Text of the current value; empty for unset. */
  value: string;
  /** True when the select offers "Not set". */
  optional: boolean;
  /** Receives the text of the chosen value; empty for unset. */
  onChange: (value: string) => void;
};

/**
 * Pick list over fixed values with an optional "Not set" entry: a select, or a combobox with a
 * search field for more than 8 values.
 */
function EnumSelect({ control, options, value, optional, onChange }: EnumSelectProps) {
  /** Options in display order with their values as text; the empty value stands for "Not set". */
  const items = [
    ...(optional || value === "" ? [{ value: "", label: "Not set" }] : []),
    ...options.map((option) => ({ value: String(option.value), label: option.label })),
  ];
  return options.length > 8 ? (
    <Combobox
      {...control}
      className="w-full"
      items={items}
      value={value}
      onValueChange={onChange}
      placeholder="Not set"
      searchLabel="Search values"
      emptyText="No matching values."
    />
  ) : (
    <Select value={value || UNSET} onValueChange={(next) => onChange(next === UNSET ? "" : next)}>
      <SelectTrigger {...control} className="w-full">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {items.map((item) => (
          <SelectItem key={item.value} value={item.value || UNSET}>
            {item.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** Props of `ValueControl`. */
type ValueControlProps = Pick<ComponentProps<"input">, "onKeyDown" | "onPaste"> & {
  /** Field of the control; lists and objects render elsewhere. */
  field: FieldModel;
  /** Current value. */
  value: FormValue;
  /** Linking attributes. */
  control: ControlAttributes;
  /** True for a list item, where free text is a one-line input. */
  line?: boolean;
  /** Receives the changed value. */
  onChange: (value: FormValue) => void;
};

/**
 * Control of one simple field. Free text is a text area that grows with its lines, JSON is a mono
 * text area that formats valid JSON on blur, and numbers and formats use a text input with the
 * matching keypad or the native input of the format, so the browser never blocks Run.
 */
function ValueControl({ field, value, control, line, onChange, ...events }: ValueControlProps) {
  /** Value as text. */
  const text = typeof value === "string" ? value : "";
  if (field.kind === "enum") {
    return (
      <EnumSelect
        control={control}
        options={field.options}
        value={text}
        optional={!field.required}
        onChange={onChange}
      />
    );
  }
  if (field.kind === "boolean") {
    return field.required ? (
      <Switch {...control} checked={value === true} onCheckedChange={onChange} />
    ) : (
      <SegmentedControl
        {...control}
        options={BOOLEAN_OPTIONS}
        value={value === undefined ? UNSET : String(value)}
        onValueChange={(next) => onChange(next === UNSET ? undefined : next === "true")}
      />
    );
  }
  /** True for a date-time, which the input shows in local time and the arguments hold in RFC 3339. */
  const dateTime = field.kind === "string" && field.inputType === "datetime-local";
  /** True for a number that cannot be negative, so the keypad needs no minus key. */
  const positive =
    field.kind === "number" &&
    Number(field.schema.minimum ?? field.schema.exclusiveMinimum ?? -1) >= 0;
  /** Attributes that the text input and the text areas share. */
  const shared = {
    ...control,
    ...MACHINE_TEXT,
    readOnly: field.kind === "const",
    placeholder: Array.isArray(field.schema.examples)
      ? shown(field.schema.examples[0])
      : field.kind === "json" && field.schema.type === "array"
        ? "[]"
        : field.kind === "json" && field.schema.type === "object"
          ? "{}"
          : undefined,
    value: field.kind === "const" ? shown(field.value) : dateTime ? localDateTime(text) : text,
    onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      onChange(dateTime ? rfc3339(event.target.value) : event.target.value),
  };
  if (field.kind === "json") {
    return (
      <Textarea
        {...shared}
        rows={4}
        className="max-h-80 overflow-auto font-mono"
        onBlur={() => {
          /** Parsed text; only valid JSON is formatted. */
          const parsed = parseJson(text);
          if (text.trim() !== "" && !parsed.error) {
            onChange(JSON.stringify(parsed.value, null, 2));
          }
        }}
      />
    );
  }
  return field.kind === "string" && !field.inputType && !line ? (
    <Textarea {...shared} rows={1} className="max-h-60 min-h-8 py-1" />
  ) : (
    <Input
      {...shared}
      {...events}
      className={field.kind === "const" ? "font-mono" : undefined}
      type={field.kind === "string" ? field.inputType : undefined}
      inputMode={
        positive ? (field.kind === "number" && field.integer ? "numeric" : "decimal") : undefined
      }
    />
  );
}

/** Props of `ListField`. */
type ListFieldProps = {
  /** List field. */
  field: FieldModel & { kind: "list" };
  /** Item texts. */
  items: string[];
  /** Errors of the whole form by field path. */
  errors: Record<string, FieldError>;
  /** Linking attributes of the first item. */
  control: FieldControlProps;
  /** Receives the changed item texts. */
  onChange: (items: string[]) => void;
};

/**
 * One control per list item with Remove buttons, then Add item; an empty list shows one empty item.
 * In a text item, Enter adds an item after it, Backspace in an empty item removes it, and a pasted
 * text with several lines becomes one item per line.
 */
function ListField({ field, items, errors, control, onChange }: ListFieldProps) {
  /** Items to show. */
  const rows = items.length > 0 ? items : [""];
  /** Element id of an item; the first item takes the field id, which the label targets. */
  const itemId = (index: number) => (index === 0 ? control.id : `${control.id}-${index}`);
  /**
   * Replaces the item at `index` with `next`, then focuses the item at `focus` after the render. One
   * empty item is stored as an empty list, the value that the list starts with.
   */
  const splice = (index: number, next: string[], focus?: number) => {
    /** Items after the change. */
    const changed = rows.toSpliced(index, 1, ...next);
    onChange(changed.length === 1 && changed[0] === "" ? [] : changed);
    if (focus !== undefined) {
      requestAnimationFrame(() => document.getElementById(itemId(focus))?.focus());
    }
  };
  return (
    <div className="grid gap-2">
      {rows.map((item, index) => {
        /** Error of the item. */
        const error = errors[`${field.path}[${index}]`];
        return (
          // Items have no stable identity; the index is the only key.
          // biome-ignore lint/suspicious/noArrayIndexKey: list items are positional
          <div key={index} className="grid gap-1">
            <div className="flex items-center gap-2">
              <ValueControl
                field={field.item}
                value={item}
                line
                control={{
                  id: itemId(index),
                  "aria-label": index === 0 ? undefined : `${field.label} item ${index + 1}`,
                  "aria-describedby": `${index === 0 ? control["aria-describedby"] : ""} ${itemId(index)}-item-error`,
                  // The first item also carries the error of the whole list, such as Required.
                  "aria-invalid": Boolean(error) || (index === 0 && control["aria-invalid"]),
                }}
                onChange={(next) => splice(index, [String(next ?? "")])}
                onKeyDown={(event) => {
                  /** True while an input method composes text, when Enter confirms the text. */
                  const composing = event.nativeEvent.isComposing || event.keyCode === 229;
                  if (event.key === "Enter" && !event.metaKey && !event.ctrlKey && !composing) {
                    event.preventDefault();
                    splice(index, [item, ""], index + 1);
                  } else if (event.key === "Backspace" && item === "" && rows.length > 1) {
                    event.preventDefault();
                    splice(index, [], Math.max(index - 1, 0));
                  }
                }}
                onPaste={(event) => {
                  /** Non-empty lines of the pasted text. */
                  const lines = event.clipboardData
                    .getData("text")
                    .split(/\r?\n/)
                    .filter((text) => text.trim() !== "");
                  if (lines.length > 1) {
                    event.preventDefault();
                    splice(index, item === "" ? lines : [item, ...lines]);
                  }
                }}
              />
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={`Remove item ${index + 1}`}
                onClick={() => splice(index, [])}
              >
                <X />
              </Button>
            </div>
            <p id={`${itemId(index)}-item-error`} className="text-xs text-destructive empty:hidden">
              {error ? errorMessage(error) : null}
            </p>
          </div>
        );
      })}
      <div>
        <Button variant="outline" size="sm" onClick={() => splice(rows.length, [""], rows.length)}>
          <Plus />
          Add item
        </Button>
      </div>
    </div>
  );
}

/** Form controls for one object level of a JSON Schema; nested objects render as fieldsets. */
export function SchemaFormFields({
  fields,
  values,
  errors,
  onChange,
  idPrefix,
}: SchemaFormFieldsProps) {
  /** Sets the value of one field of this level. */
  const set = (name: string, value: FormValue) => onChange({ ...values, [name]: value });
  return (
    <div className="grid gap-4">
      {fields.map((field) => {
        /** Current value of the field. */
        const value = values[field.name];
        /** Error of the field. */
        const error = errors[field.path];
        return field.kind === "object" ? (
          <fieldset key={field.name} className="grid gap-3 rounded-md border p-3">
            <legend className="flex items-center gap-2 px-1 text-sm font-medium">
              <FieldLabel field={field} />
            </legend>
            {field.description ? (
              <p className="text-xs text-muted-foreground">{field.description}</p>
            ) : null}
            <SchemaFormFields
              fields={field.fields}
              values={isRecord(value) ? (value as FormValues) : {}}
              errors={errors}
              onChange={(nested) => set(field.name, nested)}
              idPrefix={idPrefix}
            />
          </fieldset>
        ) : (
          <FieldShell
            key={field.name}
            id={`${idPrefix}-${field.path.replace(/[^A-Za-z0-9_-]/g, "-")}`}
            label={<FieldLabel field={field} />}
            hint={fieldHint(field)}
            error={error ? errorMessage(error) : undefined}
            group={field.kind === "boolean" && !field.required}
          >
            {(control) =>
              field.kind === "list" ? (
                <ListField
                  field={field}
                  items={Array.isArray(value) ? value : []}
                  errors={errors}
                  control={control}
                  onChange={(items) => set(field.name, items)}
                />
              ) : (
                <ValueControl
                  field={field}
                  value={value}
                  control={control}
                  onChange={(next) => set(field.name, next)}
                />
              )
            }
          </FieldShell>
        );
      })}
    </div>
  );
}
