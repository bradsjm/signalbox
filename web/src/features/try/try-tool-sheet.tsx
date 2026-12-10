import { useEffect, useMemo, useState } from "react";
import {
  callServerTool,
  type Server,
  type ToolInfo,
  useListToolPresets,
} from "@/api/gen/signalbox";
import { ConfirmDialog } from "@/components/confirm-dialog";
import { Chip, Pill } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { annotationChips } from "@/features/server-detail/annotation-chips";
import { ContentView, type McpContent } from "./mcp-content";
import { fieldsOf } from "./schema-form";
import { TryForm } from "./try-form";
import { type ConsoleState, TrySheet, useConsoleRequest } from "./try-sheet";

/** Last run of a tool, kept while the Tools tab stays open; `TryForm` keeps the values. */
export type ToolDraft = ConsoleState<Parameters<typeof callServerTool>[1]>;

/** Answer to one input request: the elicitation result that the retry sends. */
type InputAnswer = {
  /** Elicitation action. */
  action: "accept" | "decline" | "cancel";
  /** Entered content of an accepted request. */
  content?: Record<string, unknown>;
};

/** One input request of an input-required result. */
type InputRequest = {
  /** Request method, for example `elicitation/create`. */
  method?: string;
  /** Request parameters. */
  params?: {
    /** Question for the user. */
    message?: string;
    /** Schema of the requested content. */
    requestedSchema?: Record<string, unknown>;
  };
};

/** Props of `TryToolSheet`. */
type TryToolSheetProps = {
  /** Server that owns the tool. */
  server: Server;
  /** Tool to run. */
  tool: ToolInfo;
  /** Last run of the tool, which the sheet shows again when it reopens. */
  draft: ToolDraft | undefined;
  /** Receives the last run of the tool after each response. */
  onDraft: (draft: ToolDraft) => void;
  /** Opens a resource link of the result. */
  onReadResource: (uri: string) => void;
  /** Closes the sheet. */
  onClose: () => void;
};

/**
 * Try tool sheet: a form generated from the input schema, a confirmation for destructive tools,
 * the formatted result, and forms for elicitation requests that retry the call.
 */
export function TryToolSheet({
  server,
  tool,
  draft,
  onDraft,
  onReadResource,
  onClose,
}: TryToolSheetProps) {
  /** Fields of the input schema, or undefined for one root JSON field. */
  const fields = useMemo(() => fieldsOf(tool.inputSchema), [tool.inputSchema]);
  /** Presets of the server; the form can fill in the fixed values of this tool's presets. */
  const presets = useListToolPresets(server.id).data?.filter((item) => item.toolName === tool.name);
  /** Arguments that wait for the destructive confirmation. */
  const [confirming, setConfirming] = useState<Record<string, unknown>>();
  /** Answers to the input requests of the current result by request ID. */
  const [answers, setAnswers] = useState<Record<string, InputAnswer>>({});
  /** Runner of the tool calls. */
  const runner = useConsoleRequest(callServerTool, server.id, draft);
  /** Last request and response. */
  const { request, response } = runner;
  // Each response goes back to the Tools tab, so a reopened sheet shows the last result.
  useEffect(() => {
    if (response) {
      onDraft({ request, response });
    }
  }, [request, response, onDraft]);

  /** Sends the first call with new arguments. */
  const start = (args: Record<string, unknown>) => {
    setAnswers({});
    void runner.run({ name: tool.name, arguments: args });
  };

  /** Records one input answer and retries when every request has an answer. */
  const answer = (id: string, action: InputAnswer["action"], content?: InputAnswer["content"]) => {
    /** Answers including this one. */
    const next = { ...answers, [id]: { action, content } };
    setAnswers(next);
    if (request && inputRequests.every(([key]) => key in next)) {
      setAnswers({});
      void runner.run({
        name: tool.name,
        arguments: request.arguments,
        inputResponses: next,
        requestState: response?.result?.requestState as string | undefined,
      });
    }
  };

  /** Input requests of an input-required result. */
  const inputRequests =
    response?.outcome === "input_required"
      ? Object.entries(
          (response.result?.inputRequests as Record<string, InputRequest> | undefined) ?? {},
        )
      : [];
  /** Content blocks of the result. */
  const content = (response?.result?.content as McpContent[] | undefined) ?? [];
  /** Annotation chips of the tool. */
  const chips = annotationChips(tool);

  return (
    <TrySheet
      title={tool.name}
      description={tool.description}
      onClose={onClose}
      chips={
        chips.length > 0 || !tool.enabled ? (
          <>
            {chips.map((chip) => (
              <Chip key={chip} tone={chip === "Destructive" ? "caution" : "neutral"}>
                {chip}
              </Chip>
            ))}
            {tool.enabled ? null : <Pill>Disabled</Pill>}
          </>
        ) : undefined
      }
    >
      <TryForm
        fields={fields}
        label={`Arguments of ${tool.name}`}
        server={server}
        storage={`tool:${tool.name}`}
        runner={runner}
        presets={presets}
        onRun={(args) => (tool.destructive ? setConfirming(args) : start(args))}
        result={
          inputRequests.length > 0 ? (
            inputRequests.map(([id, item]) =>
              item.method === "elicitation/create" ? (
                id in answers ? null : (
                  <div key={id} className="grid gap-3">
                    {item.params?.message ? (
                      <p className="font-medium">{item.params.message}</p>
                    ) : null}
                    <TryForm
                      // Elicitation schemas are flat objects.
                      fields={fieldsOf(item.params?.requestedSchema ?? {}) ?? []}
                      label={item.params?.message ?? "Requested input"}
                      server={server}
                      runner={runner}
                      runLabel="Send"
                      onRun={(content) => answer(id, "accept", content)}
                      // While the retry runs, Cancel of the Run bar stops it instead.
                      actions={
                        runner.running ? null : (
                          <>
                            <Button variant="outline" onClick={() => answer(id, "decline")}>
                              Decline
                            </Button>
                            <Button variant="ghost" onClick={() => answer(id, "cancel")}>
                              Cancel
                            </Button>
                          </>
                        )
                      }
                    />
                  </div>
                )
              ) : (
                <p key={id} className="text-muted-foreground">
                  Input request {item.method} is not supported.
                </p>
              ),
            )
          ) : content.length === 0 ? (
            <p className="text-muted-foreground">No content.</p>
          ) : (
            content.map((block, index) => (
              // Content blocks have no identity; their order is the result order.
              // biome-ignore lint/suspicious/noArrayIndexKey: result blocks are positional
              <ContentView key={index} block={block} onReadResource={onReadResource} />
            ))
          )
        }
      />
      <ConfirmDialog
        open={confirming !== undefined}
        onOpenChange={(open) => !open && setConfirming(undefined)}
        title={`Run ${tool.name}?`}
        description={`This tool is marked destructive. It can change or delete data on ${server.displayName}.`}
        confirmLabel="Run"
        // Running a tool is not a delete or a rotate, so it uses the primary look.
        variant="default"
        onConfirm={() => {
          if (confirming) {
            start(confirming);
          }
        }}
      />
    </TrySheet>
  );
}
