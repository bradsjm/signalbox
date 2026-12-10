import { useEffect, useState } from "react";
import type { HighlighterCore } from "shiki/core";
import { CopyButton } from "@/components/copy-button";
import { cn } from "@/lib/utils";

/** Supported syntax languages for the fine-grained Shiki bundle. */
export type CodeLanguage = "json" | "bash" | "text";

/** Shared singleton promise for the JS-engine Shiki highlighter with JSON and Bash grammars only. */
let highlighterPromise: Promise<HighlighterCore> | undefined;

/**
 * Returns the fine-grained Shiki highlighter (no WASM). Shiki loads in its own chunk on the first
 * highlight, so pages with code blocks do not download it before the plain text shows.
 */
function getHighlighter(): Promise<HighlighterCore> {
  if (!highlighterPromise) {
    highlighterPromise = Promise.all([
      import("shiki/core"),
      import("shiki/engine/javascript"),
      import("shiki/langs/bash.mjs"),
      import("shiki/langs/json.mjs"),
      import("shiki/themes/github-dark-default.mjs"),
      import("shiki/themes/github-light.mjs"),
    ]).then(([core, engine, bash, json, dark, light]) =>
      core.createHighlighterCore({
        themes: [light.default, dark.default],
        langs: [json.default, bash.default],
        engine: engine.createJavaScriptRegexEngine(),
      }),
    );
  }
  return highlighterPromise;
}

/** Props of `CodeBlock`. */
type CodeBlockProps = {
  /** Raw source text to render and copy. */
  code: string;
  /** Syntax language; `text` renders plain monospace without highlighting. */
  language: CodeLanguage;
  /** Optional header label (e.g., `.mcp.json` or `Command`). */
  title?: string;
  /** Heading ID referenced by an enclosing `aria-labelledby`; when set, the title renders as an `h3`. */
  titleId?: string;
  /** Accessible label for the integrated copy button; omit to hide the copy button. */
  copyLabel?: string;
  /** Optional extra classes on the outer code surface. */
  className?: string;
  /**
   * Optional extra classes on the scroll region, for example a maximum height. The region is the
   * focusable element, so the keyboard scrolls it while the header with Copy stays in view.
   */
  scrollClassName?: string;
  /** Wraps long lines of plain text instead of scrolling them; JSON highlighting ignores it. */
  wrap?: boolean;
};

/**
 * Integrated Apple-style code surface with fine-grained Shiki dual-theme highlighting and an
 * inline header copy button. Falls back immediately to plain monospace while highlighting runs.
 */
export function CodeBlock({
  code,
  language,
  title,
  titleId,
  copyLabel,
  className,
  scrollClassName,
  wrap = false,
}: CodeBlockProps) {
  /** Highlighted HTML produced by Shiki, or undefined before the highlighter resolves. */
  const [html, setHtml] = useState<string>();

  useEffect(() => {
    if (language === "text") {
      setHtml(undefined);
      return;
    }
    /** Cancellation flag so stale async highlights never overwrite newer text. */
    let active = true;
    void getHighlighter().then((highlighter) => {
      if (!active) {
        return;
      }
      /** Dual-theme Shiki HTML using CSS custom properties for automatic light/dark switching. */
      const rendered = highlighter.codeToHtml(code, {
        lang: language,
        themes: { light: "github-light", dark: "github-dark-default" },
        defaultColor: false,
        transformers: [
          {
            /** Removes Shiki's inner pre tabindex so the outer scroll container is the single tab stop. */
            pre(node) {
              delete node.properties.tabindex;
            },
          },
        ],
      });
      setHtml(rendered);
    });
    return () => {
      active = false;
    };
  }, [code, language]);

  return (
    <div
      className={cn(
        "overflow-hidden rounded-lg border border-border bg-code-bg shadow-[inset_0_1px_0_var(--specular)]",
        className,
      )}
    >
      {title || copyLabel ? (
        <div className="flex min-h-9 items-center justify-between gap-2 border-b border-border bg-muted/45 px-3 py-1.5">
          {title && titleId ? (
            <h3 id={titleId} className="font-mono text-xs font-medium text-muted-foreground">
              {title}
            </h3>
          ) : title ? (
            <span className="font-mono text-xs font-medium text-muted-foreground">{title}</span>
          ) : (
            <span />
          )}
          {copyLabel ? <CopyButton text={code} label={copyLabel} size="xs" /> : null}
        </div>
      ) : null}
      <div
        // biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable code block must be keyboard reachable
        tabIndex={0}
        // The slot lets a parent with its own arrow-key shortcuts leave the keys to this region.
        data-slot="code-scroll"
        className={cn(
          "sb-scroll overflow-x-auto p-3.5 outline-none focus-visible:ring-3 focus-visible:ring-ring/45 focus-visible:ring-inset",
          scrollClassName,
        )}
      >
        {html ? (
          <div
            className="sb-shiki"
            // Shiki escapes source text and emits only themed span/pre/code markup.
            // biome-ignore lint/security/noDangerouslySetInnerHtml: Shiki sanitized syntax output
            dangerouslySetInnerHTML={{ __html: html }}
          />
        ) : (
          <pre
            className={cn(
              "m-0 font-mono text-xs leading-relaxed text-foreground",
              wrap && "whitespace-pre-wrap break-all",
            )}
          >
            <code>{code}</code>
          </pre>
        )}
      </div>
    </div>
  );
}
