import { Check, Copy } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import { copyText } from "@/lib/clipboard";

/** Milliseconds that the Copied or Copy failed message stays visible. */
const FEEDBACK_MS = 2000;

/** Props of `CopyButton`. */
type CopyButtonProps = {
  /** Text that the button writes to the clipboard. */
  text: string;
  /** Accessible name of the button; it starts with the visible text "Copy". */
  label: string;
  /** Button size variant; defaults to `sm`. */
  size?: "xs" | "sm" | "default";
};

/**
 * Button with the visible text "Copy" that writes `text` to the clipboard. A live region next to
 * the button announces the outcome and clears itself; a failure also shows. The button stays
 * enabled, so a failed copy can be retried and keyboard focus stays on it. A successful copy
 * dispatches a bubbling `copy` event, so an ancestor's `onCopy` sees copies by button and by
 * keyboard alike.
 */
export function CopyButton({ text, label, size = "sm" }: CopyButtonProps) {
  /** Outcome of the last copy: undefined before a copy and after the message clears. */
  const [result, setResult] = useState<"copied" | "failed">();
  /** Pending timer that clears the message. */
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  return (
    <span className="inline-flex items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size={size}
        aria-label={label}
        onClick={(event) => {
          /** Button that reports the copy to its ancestors. */
          const button = event.currentTarget;
          clearTimeout(timer.current);
          copyText(text).then(
            () => {
              setResult("copied");
              button.dispatchEvent(new ClipboardEvent("copy", { bubbles: true }));
            },
            () => setResult("failed"),
          );
          timer.current = setTimeout(() => setResult(undefined), FEEDBACK_MS);
        }}
      >
        {result === "copied" ? <Check className="text-success" /> : <Copy />}
        {result === "copied" ? "Copied" : "Copy"}
      </Button>
      <span role="status" className={result === "failed" ? "text-xs text-destructive" : "sr-only"}>
        {result === "copied"
          ? "Copied"
          : result === "failed"
            ? "Copy failed. Select the text and copy it by hand."
            : ""}
      </span>
    </span>
  );
}
