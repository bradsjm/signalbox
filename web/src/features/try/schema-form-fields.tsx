import { Plus, X } from "lucide-react";
import { type FieldControlProps, FieldShell } from "@/components/field-shell";
import { Button } from "@/components/ui/button";
import { Combobox } from "@/components/ui/combobox";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  errorMessage,
  type FieldError,
  type FieldModel,
  type FormValue,
  type FormValues,
} from "./schema-form";

/** Select value that stands for an unset optional value. */
const UNSET = "__unset__";

/** Returns an element id from a prefix and a field path. */
function fieldId(idPrefix: string, path: string): string {
  return `${idPrefix}-${path.replace(/[^A-Za-z0-9_-]/g, "-")}`;
}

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

/** Props of `EnumSelect`. */
type EnumSelectProps = {
  /** Linking attributes from the field shell, or an accessible name for a list item. */
  control: Partial<FieldControlProps> & { "aria-label"?: string };
  /** Allowed values. */
  options: string[];
  /** Current value; empty for unset. */
  value: string;
  /** True when the select offers "Not set". */
  optional: boolean;
  /** Receives the chosen value; empty for unset. */
  onChange: (value: string) => void;
};

/**
 * Pick list over string values with an optional "Not set" entry: a select, or a combobox with a
 * search field for more than 8 values.
 */
function EnumSelect({ control, options, value, optional, onChange }: EnumSelectProps) {
  /** Options in display order; the empty value stands for "Not set". */
  const items = [
    ...(optional || value === "" ? [{ value: "", label: "Not set" }] : []),
    ...options.map((option) => ({ value: option, label: option })),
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

/** One input per list item with Remove buttons, then an Add item button. */
function ListField({ field, items, errors, control, onChange }: ListFieldProps) {
  /** Input type of the items. */
  const numeric = field.item !== "string";
  return (
    <div className="grid gap-2">
      {items.map((item, index) => {
        /** Error of the item. */
        const error = errors[`${field.path}[${index}]`];
        /** Linking attributes: the first item takes the label, the others an accessible name. */
        const itemControl =
          index === 0
            ? control
            : { "aria-label": `${field.label} item ${index + 1}`, "aria-invalid": Boolean(error) };
        /** Replaces this item. */
        const set = (text: string) => onChange(items.map((old, i) => (i === index ? text : old)));
        return (
          // Items have no stable identity; the index is the only key.
          // biome-ignore lint/suspicious/noArrayIndexKey: list items are positional
          <div key={index} className="grid gap-1">
            <div className="flex items-center gap-2">
              {field.enumValues ? (
                <EnumSelect
                  control={itemControl}
                  options={field.enumValues}
                  value={item}
                  optional
                  onChange={set}
                />
              ) : (
                <Input
                  {...itemControl}
                  type={numeric ? "number" : "text"}
                  step={field.item === "integer" ? 1 : numeric ? "any" : undefined}
                  value={item}
                  onChange={(event) => set(event.target.value)}
                />
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={`Remove item ${index + 1}`}
                onClick={() => onChange(items.filter((_, i) => i !== index))}
              >
                <X />
              </Button>
            </div>
            {error ? <p className="text-xs text-destructive">{errorMessage(error)}</p> : null}
          </div>
        );
      })}
      <div>
        <Button type="button" variant="outline" size="sm" onClick={() => onChange([...items, ""])}>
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
        /** Element id of the control. */
        const id = fieldId(idPrefix, field.path);
        /** Error of the field. */
        const error = errors[field.path];
        if (field.kind === "object") {
          return (
            <fieldset key={field.name} className="grid gap-3 rounded-md border p-3">
              <legend className="px-1 text-sm font-medium">
                {field.label}
                {field.required ? " (required)" : ""}
              </legend>
              {field.description ? (
                <p className="text-xs text-muted-foreground">{field.description}</p>
              ) : null}
              <SchemaFormFields
                fields={field.fields}
                values={(value as FormValues | undefined) ?? {}}
                errors={errors}
                onChange={(nested) => set(field.name, nested)}
                idPrefix={idPrefix}
              />
            </fieldset>
          );
        }
        return (
          <FieldShell
            key={field.name}
            id={id}
            label={`${field.label}${field.required ? " (required)" : ""}`}
            hint={field.description}
            error={error ? errorMessage(error) : undefined}
          >
            {(control) => {
              switch (field.kind) {
                case "string":
                  return field.enumValues ? (
                    <EnumSelect
                      control={control}
                      options={field.enumValues}
                      value={(value as string | undefined) ?? ""}
                      optional={!field.required}
                      onChange={(next) => set(field.name, next)}
                    />
                  ) : (
                    <Input
                      {...control}
                      value={(value as string | undefined) ?? ""}
                      onChange={(event) => set(field.name, event.target.value)}
                    />
                  );
                case "number":
                  return (
                    <Input
                      {...control}
                      type="number"
                      min={field.minimum}
                      max={field.maximum}
                      step={field.integer ? 1 : "any"}
                      value={(value as string | undefined) ?? ""}
                      onChange={(event) => set(field.name, event.target.value)}
                    />
                  );
                case "boolean":
                  return field.required ? (
                    <Switch
                      {...control}
                      checked={value === true}
                      onCheckedChange={(checked) => set(field.name, checked)}
                    />
                  ) : (
                    <EnumSelect
                      control={control}
                      options={["true", "false"]}
                      value={value === undefined ? "" : String(value)}
                      optional
                      onChange={(next) =>
                        set(field.name, next === "" ? undefined : next === "true")
                      }
                    />
                  );
                case "list":
                  return (
                    <ListField
                      field={field}
                      items={(value as string[] | undefined) ?? []}
                      errors={errors}
                      control={control}
                      onChange={(items) => set(field.name, items)}
                    />
                  );
                case "json":
                  return (
                    <Textarea
                      {...control}
                      className="font-mono"
                      rows={4}
                      spellCheck={false}
                      value={(value as string | undefined) ?? ""}
                      onChange={(event) => set(field.name, event.target.value)}
                    />
                  );
              }
            }}
          </FieldShell>
        );
      })}
    </div>
  );
}

/** Props of `RootJsonField`. */
type RootJsonFieldProps = {
  /** Element id of the text area. */
  id: string;
  /** JSON text. */
  value: string;
  /** Error of the text, if any. */
  error: FieldError | undefined;
  /** Receives the changed text. */
  onChange: (value: string) => void;
};

/** One JSON text area for all arguments of a schema without declared properties. */
export function RootJsonField({ id, value, error, onChange }: RootJsonFieldProps) {
  return (
    <FieldShell id={id} label="Arguments (JSON)" error={error ? errorMessage(error) : undefined}>
      {(control) => (
        <Textarea
          {...control}
          data-testid="try-arguments-json"
          className="font-mono"
          rows={6}
          spellCheck={false}
          placeholder="{}"
          value={value}
          onChange={(event) => onChange(event.target.value)}
        />
      )}
    </FieldShell>
  );
}
