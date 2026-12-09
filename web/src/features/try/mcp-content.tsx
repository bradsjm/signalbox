import { CodeBlock } from "@/components/code-block";
import { Button } from "@/components/ui/button";

/** MCP content block of a tool result or prompt message, as the upstream sent it. */
export type McpContent = {
  /** Block type, for example `text`, `image`, `audio`, `resource_link`, or `resource`. */
  type?: string;
  /** Text of a `text` block. */
  text?: string;
  /** Base64 data of an `image` or `audio` block. */
  data?: string;
  /** Media type of a binary block or a resource link. */
  mimeType?: string;
  /** URI of a `resource_link` block. */
  uri?: string;
  /** Name of a `resource_link` block. */
  name?: string;
  /** Title of a `resource_link` block. */
  title?: string;
  /** Embedded contents of a `resource` block. */
  resource?: McpResourceContents;
  /** Any other field. */
  [key: string]: unknown;
};

/** Contents of one resource: text or a base64 blob. */
export type McpResourceContents = {
  /** Resource URI. */
  uri: string;
  /** Media type, when the server sets one. */
  mimeType?: string;
  /** Text contents. */
  text?: string;
  /** Base64 contents. */
  blob?: string;
};

/** One message of a prompt result. */
export type McpPromptMessage = {
  /** Speaker: `user` or `assistant`. */
  role: string;
  /** Content block of the message. */
  content: McpContent;
};

/** Text length above which the view skips syntax highlighting. */
const HIGHLIGHT_LIMIT = 200_000;

/** Matches a media type of the form `type/subtype`. */
const MIME_PATTERN = /^[\w.+-]+\/[\w.+-]+$/;

/** Returns the text as formatted JSON when it is a JSON object or array, else undefined. */
function prettyJson(text: string): string | undefined {
  /** Text without surrounding spaces. */
  const trimmed = text.trim();
  if (!trimmed.startsWith("{") && !trimmed.startsWith("[")) {
    return undefined;
  }
  try {
    return JSON.stringify(JSON.parse(trimmed), null, 2);
  } catch {
    return undefined;
  }
}

/** Props of `TextView`. */
type TextViewProps = {
  /** Text to show. */
  text: string;
  /** Accessible label of the copy button. */
  copyLabel?: string;
  /** True when the text is JSON by its media type. */
  json?: boolean;
};

/** Text result: formatted and highlighted when it is JSON, plain monospace otherwise. */
export function TextView({ text, copyLabel = "Copy text", json }: TextViewProps) {
  /** Formatted JSON, when the text parses as an object or array. */
  const pretty = prettyJson(text) ?? (json ? text : undefined);
  /** True when the text is short enough to highlight. */
  const highlight = text.length <= HIGHLIGHT_LIMIT;
  return (
    <CodeBlock
      code={pretty ?? text}
      language={pretty !== undefined && highlight ? "json" : "text"}
      copyLabel={copyLabel}
      className="max-h-[32rem] overflow-auto"
    />
  );
}

/** Props of `BinaryView`. */
type BinaryViewProps = {
  /** Base64 data. */
  data: string;
  /** Media type, when known. */
  mimeType?: string;
  /** Name or URI of the data, for the alternative text and the file name. */
  name?: string;
};

/** Binary result: an image, an audio player, or a download link. */
export function BinaryView({ data, mimeType, name }: BinaryViewProps) {
  /** Media type that is safe to put into a data URL. */
  const mime = mimeType && MIME_PATTERN.test(mimeType) ? mimeType : "application/octet-stream";
  /** Data URL of the bytes. */
  const url = `data:${mime};base64,${data}`;
  if (mime.startsWith("image/")) {
    return <img src={url} alt={name || "Image result"} className="max-h-96 rounded-md border" />;
  }
  if (mime.startsWith("audio/")) {
    return (
      // biome-ignore lint/a11y/useMediaCaption: tool results carry no caption track
      <audio controls src={url} aria-label={name || "Audio result"} />
    );
  }
  /** Decoded size in bytes. */
  const size = Math.floor((data.length * 3) / 4);
  /** File name: the last URI segment, or a generic name. */
  const fileName = name?.split("/").filter(Boolean).pop() || "download";
  return (
    <a href={url} download={fileName} className="text-primary underline underline-offset-4">
      Download ({Math.ceil(size / 1024)} KB)
    </a>
  );
}

/** Returns true for a JSON media type. */
function isJsonMime(mimeType: string | undefined): boolean {
  return mimeType === "application/json" || Boolean(mimeType?.endsWith("+json"));
}

/** Props of `ResourceContentsView`. */
type ResourceContentsViewProps = {
  /** Contents of one resource read. */
  contents: McpResourceContents[];
};

/** Resource contents: text, JSON, images, audio, or download links; URIs show when there are several. */
export function ResourceContentsView({ contents }: ResourceContentsViewProps) {
  if (contents.length === 0) {
    return <p className="text-muted-foreground">No contents.</p>;
  }
  return (
    <div className="grid gap-3">
      {contents.map((item, index) => (
        // Contents can repeat a URI, so the index is part of the key.
        // biome-ignore lint/suspicious/noArrayIndexKey: resource contents are positional
        <div key={`${item.uri}-${index}`} className="grid gap-1.5">
          {contents.length > 1 ? (
            <p className="font-mono text-xs break-all text-muted-foreground">{item.uri}</p>
          ) : null}
          {typeof item.text === "string" ? (
            <TextView text={item.text} json={isJsonMime(item.mimeType)} copyLabel="Copy contents" />
          ) : typeof item.blob === "string" ? (
            <BinaryView data={item.blob} mimeType={item.mimeType} name={item.uri} />
          ) : (
            <CodeBlock code={JSON.stringify(item, null, 2)} language="json" />
          )}
        </div>
      ))}
    </div>
  );
}

/** Props of `ContentView`. */
type ContentViewProps = {
  /** Content block. */
  block: McpContent;
  /** Opens a resource link; omit to hide the Read button. */
  onReadResource?: (uri: string) => void;
};

/** One content block in the form that fits its type. */
export function ContentView({ block, onReadResource }: ContentViewProps) {
  switch (block.type) {
    case "text":
      return <TextView text={block.text ?? ""} />;
    case "image":
    case "audio":
      return <BinaryView data={block.data ?? ""} mimeType={block.mimeType} />;
    case "resource_link":
      return (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border p-3">
          <div className="grid min-w-0 gap-0.5">
            <span className="font-medium">{block.title || block.name || block.uri}</span>
            <span className="font-mono text-xs break-all text-muted-foreground">{block.uri}</span>
          </div>
          {onReadResource && block.uri ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => onReadResource(block.uri as string)}
            >
              Read
            </Button>
          ) : null}
        </div>
      );
    case "resource":
      return block.resource ? <ResourceContentsView contents={[block.resource]} /> : null;
    default:
      return <CodeBlock code={JSON.stringify(block, null, 2)} language="json" />;
  }
}
