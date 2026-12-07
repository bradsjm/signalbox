import { useState } from "react";
import { useGetSettings } from "@/api/gen/signalbox";
import { CopyButton } from "@/components/copy-button";
import { LoadError } from "@/components/load-error";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { buildSnippets, type SnippetId } from "./snippets";

/** One snippet block of a Connect tab. */
type SnippetBlock = {
  /** Snippet to show. */
  id: SnippetId;
  /** Heading of the block; the Copy button name derives from it. */
  title: string;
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

/** Connect tabs in display order with the snippet blocks of each. */
const TABS: ConnectTab[] = [
  {
    id: "claude-code",
    label: "Claude Code",
    blocks: [
      { id: "claude-code-cli", title: "Command" },
      { id: "claude-code-json", title: ".mcp.json" },
    ],
  },
  { id: "cursor", label: "Cursor", blocks: [{ id: "cursor", title: ".cursor/mcp.json" }] },
  { id: "vscode", label: "VS Code", blocks: [{ id: "vscode", title: ".vscode/mcp.json" }] },
  {
    id: "claude-desktop",
    label: "Claude Desktop",
    blocks: [{ id: "claude-desktop", title: "Custom connector" }],
  },
  { id: "other", label: "Other", blocks: [{ id: "generic", title: "HTTP client" }] },
];

/** Props of `ConnectPanel`. */
type ConnectPanelProps = {
  /** Client token to write into the snippets; omit it to show `<YOUR_TOKEN>`. */
  token?: string;
};

/**
 * Connect panel: one tab per client with copyable setup snippets, and a toggle between writing
 * the token into the snippet and reading it from an environment variable. The endpoint and the
 * header rule come from the settings.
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
    <div className="grid gap-3">
      {settings.data.clientAuthMode === "none" ? (
        <p className="text-sm text-muted-foreground">
          Client authentication is None, so the snippets have no token.
        </p>
      ) : (
        <div className="grid gap-1">
          <fieldset className="flex w-fit gap-1">
            <legend className="sr-only">Token handling</legend>
            <Button
              type="button"
              size="sm"
              variant={mode === "token" ? "default" : "outline"}
              aria-pressed={mode === "token"}
              onClick={() => setMode("token")}
            >
              Include token
            </Button>
            <Button
              type="button"
              size="sm"
              variant={mode === "env" ? "default" : "outline"}
              aria-pressed={mode === "env"}
              onClick={() => setMode("env")}
            >
              Use environment variable
            </Button>
          </fieldset>
          {mode === "env" ? (
            <p className="text-xs text-muted-foreground">
              Claude Code and Cursor read SIGNALBOX_TOKEN from the environment. VS Code asks for the
              token on first use. Claude Desktop and other clients need the token in the snippet.
            </p>
          ) : null}
        </div>
      )}
      <Tabs defaultValue="claude-code">
        <TabsList variant="line" aria-label="Client">
          {TABS.map((tab) => (
            <TabsTrigger key={tab.id} value={tab.id}>
              {tab.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {TABS.map((tab) => (
          <TabsContent key={tab.id} value={tab.id} className="grid gap-4">
            {tab.blocks.map((block) => (
              <section
                key={block.id}
                className="grid gap-2"
                aria-labelledby={`snippet-${block.id}`}
              >
                <h3 id={`snippet-${block.id}`} className="text-sm font-medium">
                  {block.title}
                </h3>
                {/* The block scrolls sideways, so it takes the keyboard focus. */}
                <pre
                  // biome-ignore lint/a11y/noNoninteractiveTabindex: a scrollable region must be keyboard reachable
                  tabIndex={0}
                  className="overflow-auto rounded-md bg-muted p-3 font-mono text-xs"
                >
                  <code>{snippets[block.id]}</code>
                </pre>
                <div>
                  <CopyButton text={snippets[block.id]} label={`Copy ${block.title}`} />
                </div>
              </section>
            ))}
          </TabsContent>
        ))}
      </Tabs>
    </div>
  );
}
