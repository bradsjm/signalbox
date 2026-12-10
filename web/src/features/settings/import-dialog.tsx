import { useQueryClient } from "@tanstack/react-query";
import { Equal, FileUp, Loader, Pencil, Plus } from "lucide-react";
import { type FormEvent, type ReactNode, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import { ApiError, errorMessage } from "@/api/errors";
import {
  type ConfigDocument,
  type ConfigImportError,
  type ConfigImportItemAction,
  useApplyConfigImport,
  usePreviewConfigImport,
} from "@/api/gen/signalbox";
import { reportFailure } from "@/api/submit-error";
import { bannerClass } from "@/components/banner";
import { FieldShell } from "@/components/field-shell";
import { Chip } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  actionCounts,
  type ImportErrorRow,
  type ImportGroupKey,
  importErrorRows,
  previewGroups,
} from "./config-import";
import { SecretValueInput } from "./secret-dialog";

/** Heading of each preview list and the label of one item of the list. */
const GROUP_TEXT: Record<ImportGroupKey, { title: string; item: string }> = {
  servers: { title: "Servers", item: "Server" },
  profiles: { title: "Profiles", item: "Profile" },
  clients: { title: "Clients", item: "Client" },
  registries: { title: "Registry credentials", item: "Registry credential" },
  secrets: { title: "Secrets", item: "Secret" },
};

/** Text and icon of each import action; every action is a neutral chip, because none reports an observed state. */
const ACTIONS: Record<ConfigImportItemAction, { label: string; icon: ReactNode }> = {
  create: { label: "Create", icon: <Plus aria-hidden="true" /> },
  update: { label: "Update", icon: <Pencil aria-hidden="true" /> },
  unchanged: { label: "Unchanged", icon: <Equal aria-hidden="true" /> },
};

/** Returns the item label of an error, for example "Server github" or "Profile #3". */
function errorItemLabel(row: ImportErrorRow): string {
  if (row.kind === "settings") {
    return "Settings";
  }
  if (row.kind === "document") {
    return "File";
  }
  /** Singular label of the item list. */
  const { item } = GROUP_TEXT[row.kind];
  return row.name ? `${item} ${row.name}` : `${item} #${row.index + 1}`;
}

/** Returns the field errors of a 422 problem, or undefined for every other failure. */
function problemErrors(error: unknown): ConfigImportError[] | undefined {
  if (!(error instanceof ApiError) || error.status !== 422 || !error.problem?.errors?.length) {
    return undefined;
  }
  return error.problem.errors.map((item) => ({
    location: item.location ?? "body",
    message: item.message ?? "",
  }));
}

/** File that the user chose, with its parsed content. */
type ChosenFile = {
  /** File name, shown next to the Choose file button. */
  name: string;
  /** Parsed JSON content; the API checks its shape. */
  document: unknown;
};

/** Props of `ImportDialog`. */
type ImportDialogProps = {
  /** Closes the dialog. */
  onClose: () => void;
};

/**
 * Import configuration dialog: the user chooses or drops an exported file, the gateway checks it,
 * and the dialog shows the validation errors with their items, a value field for each missing
 * secret, and the preview table grouped by item list, with the changed items first. "Apply
 * import" stays off until the preview has no errors and every missing secret has a value. A
 * success closes the dialog, shows a toast with the counts, and reloads every query. When the
 * configuration changes between the preview and the apply (409), the dialog checks the file again.
 */
export function ImportDialog({ onClose }: ImportDialogProps) {
  /** Query client that reloads every view after the import. */
  const queryClient = useQueryClient();
  /** Mutation that checks a document; its state follows the latest check only. */
  const preview = usePreviewConfigImport();
  /** Mutation that merges a document; gcTime 0 drops its variables, which hold secret values, when the dialog closes. */
  const apply = useApplyConfigImport({ mutation: { gcTime: 0 } });
  /** Hidden file input that the Choose file button opens. */
  const inputRef = useRef<HTMLInputElement>(null);
  /** Chosen file, or undefined before the first choice. */
  const [file, setFile] = useState<ChosenFile>();
  /** Validation errors of a rejected import; a changed secret value clears its own error. */
  const [applyErrors, setApplyErrors] = useState<ConfigImportError[]>([]);
  /** Typed values of the missing secrets, by secret name. */
  const [values, setValues] = useState<Record<string, string>>({});
  /** True after a 409: the configuration changed after the preview, so the preview is new. */
  const [changed, setChanged] = useState(false);

  /** Preview of the chosen file, or undefined before a successful check. */
  const result = preview.data;
  /** True while the gateway checks the file. */
  const checking = preview.isPending;
  /** Field errors of a document that fails the request schema. */
  const schemaErrors = problemErrors(preview.error);
  /** Validation errors of the check; any error blocks the import. */
  const checkErrors = result?.errors ?? schemaErrors ?? [];
  /** Error of the file itself: not JSON, or a check that failed without field errors. */
  const fileError =
    file && file.document === undefined
      ? "The file is not valid JSON. Choose a file from Export configuration."
      : preview.error && !schemaErrors
        ? `Check failed. ${errorMessage(preview.error)}`
        : undefined;

  // While the dialog is open, a file dragged anywhere may drop: on the popup it is chosen, and
  // elsewhere nothing happens, so the browser does not open the file in place of the app.
  useEffect(() => {
    /** Cancels the browser default of a file drag; other drags keep their default. */
    const keep = (event: DragEvent) =>
      event.dataTransfer?.types.includes("Files") && event.preventDefault();
    window.addEventListener("dragover", keep);
    window.addEventListener("drop", keep);
    return () => {
      window.removeEventListener("dragover", keep);
      window.removeEventListener("drop", keep);
    };
  }, []);

  /** Asks the gateway for the preview of a document; a new check replaces a running one. */
  const check = (document: unknown) => {
    setApplyErrors([]);
    preview.mutate({ data: { document: document as ConfigDocument } });
  };

  /** Reads a chosen or dropped file, parses it, and checks it. */
  const chooseFile = async (chosen: File) => {
    // A new file drops the state of the previous one, and any check of it that still runs.
    preview.reset();
    setApplyErrors([]);
    setValues({});
    setChanged(false);
    /** Parsed file content; undefined for a file that is not JSON. */
    const document = await chosen
      .text()
      .then((text) => JSON.parse(text) as unknown)
      .catch(() => undefined);
    setFile({ name: chosen.name, document });
    if (document !== undefined) {
      check(document);
    }
  };

  /** Names of the secrets that the import creates; each needs a value. */
  const missing = result?.missingSecrets ?? [];
  /** Number of missing secrets without a value yet. */
  const needed = missing.filter((name) => (values[name] ?? "") === "").length;
  /** True when the preview and the last import have no errors and every missing secret has a value. */
  const ready =
    result !== undefined &&
    checkErrors.length === 0 &&
    applyErrors.length === 0 &&
    needed === 0 &&
    !checking;

  /** Sends the document with the values of the missing secrets. */
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!ready || !file || apply.isPending) {
      return;
    }
    try {
      /** Result of the import, in the form of the preview. */
      const done = await apply.mutateAsync({
        data: {
          document: file.document as ConfigDocument,
          secretValues: Object.fromEntries(missing.map((name) => [name, values[name] ?? ""])),
        },
      });
      /** Item counts by action. */
      const counts = actionCounts(done);
      toast.success(`Configuration imported. ${counts.create} created, ${counts.update} updated.`);
      onClose();
      // The import can change every list and the settings.
      await queryClient.invalidateQueries();
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setChanged(true);
        check(file.document);
        return;
      }
      /** Field errors of the rejected import. */
      const fields = problemErrors(error);
      if (fields) {
        setApplyErrors(fields);
        return;
      }
      reportFailure(error, "Import");
    }
  };

  /** Errors of the check and of the last import, attached to their items. */
  const errorRows = importErrorRows(file?.document, [...checkErrors, ...applyErrors]);
  /** Non-empty item lists of the preview. */
  const groups = result ? previewGroups(result) : [];
  /** Item counts of the preview by action. */
  const counts = result ? actionCounts(result) : undefined;
  /** True when the import creates a client; created clients have no token. */
  const createsClient = (result?.clients ?? []).some((item) => item.action === "create");
  /** Status line after a check: the error count, the item counts, and the values still needed. */
  const status = [
    errorRows.length > 0
      ? `${errorRows.length} ${errorRows.length === 1 ? "error" : "errors"}.`
      : "",
    counts
      ? `${counts.create} to create, ${counts.update} to update, ${counts.unchanged} unchanged.`
      : "",
    needed > 0 ? `${needed === 1 ? "1 secret value" : `${needed} secret values`} needed.` : "",
  ]
    .filter(Boolean)
    .join(" ");

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        className="sm:max-w-xl"
        onDrop={(event) => {
          /** Dropped file; a drop without a file keeps its default. */
          const dropped = event.dataTransfer.files[0];
          if (dropped) {
            event.preventDefault();
            // A new file during the apply would show a file that the gateway does not import.
            if (!apply.isPending) {
              void chooseFile(dropped);
            }
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>Import configuration</DialogTitle>
          <DialogDescription>
            The import keeps items that are not in the file and sets the tool name separator,
            default call timeout, payload capture, and metrics settings from the file.
          </DialogDescription>
        </DialogHeader>
        <form noValidate className="grid min-w-0 gap-5" onSubmit={submit}>
          <div className="grid gap-1.5">
            <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5">
              <Button
                type="button"
                variant="outline"
                data-testid="import-choose-file"
                aria-describedby="import-file-name import-file-error"
                // A new file during the apply would show a file that the gateway does not import.
                disabled={apply.isPending}
                onClick={() => inputRef.current?.click()}
              >
                <FileUp aria-hidden="true" />
                Choose file
              </Button>
              <span
                id="import-file-name"
                title={file?.name}
                className="min-w-0 flex-1 truncate text-sm text-muted-foreground empty:hidden"
              >
                {file?.name}
              </span>
            </div>
            <input
              ref={inputRef}
              type="file"
              accept=".json,application/json"
              hidden
              data-testid="import-file"
              onChange={(event) => {
                /** File of the selection. */
                const chosen = event.target.files?.[0];
                // An empty value lets the user choose the same file again after a correction.
                event.target.value = "";
                if (chosen) {
                  void chooseFile(chosen);
                }
              }}
            />
            <p
              id="import-file-error"
              aria-live="polite"
              className="text-xs text-destructive empty:hidden"
            >
              {fileError}
            </p>
          </div>

          <p
            role="status"
            data-testid="import-status"
            className="flex items-center gap-2 text-sm empty:hidden"
          >
            {checking ? (
              <>
                <Loader className="size-4 motion-safe:animate-spin" aria-hidden="true" />
                Checking the file...
              </>
            ) : (
              status || null
            )}
          </p>

          {changed && !checking ? (
            <p role="alert" className={bannerClass("caution")}>
              The configuration changed after the preview. Check the updated preview.
            </p>
          ) : null}

          {errorRows.length > 0 ? (
            <section aria-labelledby="import-errors-heading" className="grid gap-2">
              <div className="grid gap-0.5">
                <h3 id="import-errors-heading" className="sb-heading">
                  Errors
                </h3>
                <p className="text-xs text-muted-foreground">
                  Correct these items in the file, then choose it again.
                </p>
              </div>
              <ul
                data-testid="import-errors"
                className="grid rounded-sm bg-destructive-soft text-xs"
              >
                {errorRows.map((row, index) => (
                  <li
                    // biome-ignore lint/suspicious/noArrayIndexKey: errors have no ID; the API returns them in a stable order
                    key={index}
                    className="grid gap-0.5 px-3 py-2 not-last:border-b not-last:border-border"
                  >
                    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
                      <span className="font-medium break-words">{errorItemLabel(row)}</span>
                      {row.field ? (
                        <code className="font-mono text-xs break-all text-muted-foreground">
                          {row.field}
                        </code>
                      ) : null}
                    </span>
                    <span className="break-words text-destructive">{row.message}</span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}

          {missing.length > 0 ? (
            <section aria-labelledby="import-secrets-heading" className="grid gap-3">
              <div className="grid gap-0.5">
                <h3 id="import-secrets-heading" className="sb-heading">
                  Secret values
                </h3>
                <p className="text-xs text-muted-foreground">
                  The gateway has no secrets with these names.
                </p>
              </div>
              {missing.map((name, index) => (
                <FieldShell
                  key={name}
                  id={`import-secret-${index}`}
                  label={<span className="font-mono">{name}</span>}
                >
                  {(props) => (
                    <SecretValueInput
                      {...props}
                      data-testid="import-secret-value"
                      value={values[name] ?? ""}
                      onValueChange={(value) => {
                        // Only the error of this secret value is out of date now.
                        setApplyErrors((current) =>
                          current.filter((e) => e.location !== `body.secretValues.${name}`),
                        );
                        setValues((current) => ({ ...current, [name]: value }));
                      }}
                    />
                  )}
                </FieldShell>
              ))}
            </section>
          ) : null}

          {result ? (
            groups.length > 0 ? (
              <div className="grid gap-2">
                <Table data-testid="import-preview">
                  <caption className="sr-only">Import preview</caption>
                  <TableHeader>
                    <TableRow>
                      <TableHead scope="col">Name</TableHead>
                      <TableHead scope="col" className="w-32">
                        Action
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  {groups.map((group) => (
                    <TableBody key={group.key}>
                      <TableRow className="bg-muted hover:bg-muted">
                        <TableHead scope="rowgroup" colSpan={2} className="h-8 text-foreground">
                          {GROUP_TEXT[group.key].title}
                        </TableHead>
                      </TableRow>
                      {group.items.map((item) => (
                        <TableRow
                          // The preview lists each name once: it skips the duplicates of a list.
                          key={item.name}
                          data-group={group.key}
                          data-action={item.action}
                        >
                          <TableCell className="py-1.5 whitespace-normal break-all">
                            {item.name}
                          </TableCell>
                          <TableCell className="py-1.5">
                            <Chip>
                              {ACTIONS[item.action].icon}
                              {ACTIONS[item.action].label}
                            </Chip>
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  ))}
                </Table>
                {createsClient ? (
                  <p className="text-xs text-muted-foreground">
                    New clients have no token. Create one on the Clients page.
                  </p>
                ) : null}
              </div>
            ) : (
              <p className="text-sm text-muted-foreground">The file lists no items.</p>
            )
          ) : null}

          {/*
            A long preview scrolls under the footer, so Apply import stays in reach. The footer
            covers the bottom padding of the dialog, which also offsets the sticky position.
          */}
          <DialogFooter className="sticky -bottom-6 -mb-6 bg-popover pt-1 pb-6">
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            {/* aria-disabled keeps the focus on the button while a 409 checks the file again; disabled would drop it. */}
            <Button
              type="submit"
              data-testid="apply-import"
              aria-disabled={!ready}
              busy={apply.isPending}
            >
              Apply import
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
