import { useState } from "react";
import { useGetSettings } from "@/api/gen/signalbox";
import { CodeBlock, type CodeLanguage } from "@/components/code-block";
import { LoadError } from "@/components/load-error";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { buildSnippets, type SnippetId } from "./snippets";

/** One snippet block of a Connect tab. */
type SnippetBlock = {
  /** Snippet to show. */
  id: SnippetId;
  /** Heading of the block; the Copy button name derives from it. */
  title: string;
  /** Shiki language used to highlight the snippet. */
  language: CodeLanguage;
};

/** One tab of the Connect panel. */
type ConnectTab = {
  /** Tab value. */
  id: string;
  /** Visible tab label. */
  label: string;
  /** Snippet blocks that the tab shows, in order. */
  blocks: SnippetBlock[];
};

/** Token handling options for the segmented control. */
const TOKEN_MODES: SegmentedOption<"token" | "env">[] = [
  { value: "token", label: "Include token" },
  { value: "env", label: "Use environment variable" },
];

/** Connect tabs in display order with the snippet blocks of each. */
const TABS: ConnectTab[] = [
  {
    id: "claude-code",
    label: "Claude Code",
    blocks: [
      { id: "claude-code-cli", title: "Command", language: "bash" },
      { id: "claude-code-json", title: ".mcp.json", language: "json" },
    ],
  },
  {
    id: "cursor",
    label: "Cursor",
    blocks: [{ id: "cursor", title: ".cursor/mcp.json", language: "json" }],
  },
  {
    id: "vscode",
    label: "VS Code",
    blocks: [{ id: "vscode", title: ".vscode/mcp.json", language: "json" }],
  },
  {
    id: "claude-desktop",
    label: "Claude Desktop",
    blocks: [{ id: "claude-desktop", title: "Custom connector", language: "text" }],
  },
  {
    id: "other",
    label: "Other",
    blocks: [{ id: "generic", title: "HTTP client", language: "json" }],
  },
];

/** Props of `ConnectPanel`. */
type ConnectPanelProps = {
  /** Client token to write into the snippets; omit it to show `<YOUR_TOKEN>`. */
  token?: string;
};

/**
 * Connect panel: one tab per client with Shiki-highlighted setup snippets and a segmented
 * toggle between writing the token inline and reading it from an environment variable.
 */
export function ConnectPanel({ token }: ConnectPanelProps) {
  /** Settings with the public URL and the client authentication mode. */
  const settings = useGetSettings();
  /** Selected token handling. */
  const [mode, setMode] = useState<"token" | "env">("token");
  if (!settings.data) {
    return settings.isError ? <LoadError queries={[settings]} /> : <Skeleton className="h-48" />;
  }
  /** Snippets of every client for the selected mode. */
  const snippets = buildSnippets({
    endpoint: `${settings.data.publicURL.replace(/\/+$/, "")}/mcp`,
    token,
    mode,
    auth: settings.data.clientAuthMode === "none" ? "none" : "token",
  });
  return (
    <div className="grid grid-cols-1 gap-4">
      {settings.data.clientAuthMode === "none" ? (
        <p className="text-sm text-muted-foreground">
          Client authentication is None, so the snippets have no token.
        </p>
      ) : (
        <div className="grid gap-1.5">
          <SegmentedControl
            aria-label="Token handling"
            options={TOKEN_MODES}
            value={mode}
            onValueChange={setMode}
          />
          {mode === "env" ? (
            <p className="text-xs text-muted-foreground">
              Claude Code and Cursor read SIGNALBOX_TOKEN from the environment. VS Code asks for the
              token on first use. Claude Desktop and other clients need the token in the snippet.
            </p>
          ) : null}
        </div>
      )}
      <Tabs defaultValue="claude-code">
        {/* A narrow screen scrolls the tab bar sideways instead of widening the page. */}
        <TabsList
          variant="line"
          aria-label="Client"
          className="overflow-x-auto [scrollbar-width:none]"
        >
          {TABS.map((tab) => (
            <TabsTrigger key={tab.id} value={tab.id}>
              {tab.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {TABS.map((tab) => (
          <TabsContent key={tab.id} value={tab.id} className="grid grid-cols-1 gap-4 pt-2">
            {tab.blocks.map((block) => (
              <section
                key={block.id}
                className="grid grid-cols-1 gap-1.5"
                aria-labelledby={`snippet-${block.id}`}
              >
                <CodeBlock
                  code={snippets[block.id]}
                  language={block.language}
                  title={block.title}
                  titleId={`snippet-${block.id}`}
                  copyLabel={`Copy ${block.title}`}
                />
              </section>
            ))}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}
