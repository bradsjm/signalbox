import { useCallback, useEffect, useMemo } from "react";
import {
  type ResourceReadBody,
  readServerResource,
  type Server,
  type TemplateInfo,
} from "@/api/gen/signalbox";
import { type McpResourceContents, ResourceContentsView } from "./mcp-content";
import { fieldsOf, stringsSchema } from "./schema-form";
import { TryForm } from "./try-form";
import { disabledReason, ResultPanel, TrySheet, useConsoleRequest } from "./try-sheet";
import { expandTemplate, templateVariables } from "./uri-template";

/** What the sheet reads: one resource URI, or a template that asks for its variables. */
export type ReadTarget = { uri: string } | { template: TemplateInfo };

/** Props of `ReadResourceSheet`. */
type ReadResourceSheetProps = {
  /** Server that owns the resource. */
  server: Server;
  /** Resource or template to read. */
  target: ReadTarget;
  /** Closes the sheet. */
  onClose: () => void;
};

/**
 * Read resource sheet: a URI reads when the sheet opens; a template first asks for its variables
 * and shows the expanded URI. The result renders by media type.
 */
export function ReadResourceSheet({ server, target, onClose }: ReadResourceSheetProps) {
  /** Template of the target, if any. */
  const template = "template" in target ? target.template : undefined;
  /** Fields of the template variables; empty for a plain URI. */
  const fields = useMemo(
    () =>
      template ? (fieldsOf(stringsSchema(templateVariables(template.uriTemplate))) ?? []) : [],
    [template],
  );
  /** Returns the URI that Read sends: the target URI, or the template expanded with the values. */
  const uriOf = (values: Record<string, unknown>) =>
    template
      ? expandTemplate(template.uriTemplate, values as Record<string, string>)
      : (target as { uri: string }).uri;
  /** Sends one read. */
  const send = useCallback(
    (body: ResourceReadBody, signal: AbortSignal) =>
      readServerResource(server.id, body, { signal }),
    [server.id],
  );
  /** Runner of the reads. */
  const runner = useConsoleRequest(send);
  /** Reason why reads cannot run. */
  const blocked = disabledReason(server);
  /** First read of a plain URI, once per opened sheet. */
  const { run } = runner;
  /** URI of a plain target, read when the sheet opens. */
  const plainUri = template ? undefined : (target as { uri: string }).uri;
  useEffect(() => {
    if (plainUri !== undefined && !blocked) {
      void run({ uri: plainUri });
    }
  }, [plainUri, blocked, run]);
  /** Contents of the result. */
  const contents = (runner.response?.result?.contents as McpResourceContents[] | undefined) ?? [];

  return (
    <TrySheet
      title={template ? template.uriTemplate : uriOf({})}
      description={template?.description}
      onClose={onClose}
    >
      <TryForm
        fields={fields}
        label="Resource URI"
        server={server}
        storage={template ? `template:${template.uriTemplate}` : undefined}
        runner={runner}
        runLabel={runner.response ? "Read again" : "Read"}
        onRun={(args) => void runner.run({ uri: uriOf(args) })}
        preview={(values) =>
          template ? (
            <p className="font-mono text-xs break-all text-muted-foreground">{uriOf(values)}</p>
          ) : null
        }
        result={
          runner.response ? (
            <ResultPanel request={runner.request} response={runner.response}>
              <ResourceContentsView contents={contents} />
            </ResultPanel>
          ) : null
        }
      />
    </TrySheet>
  );
}
