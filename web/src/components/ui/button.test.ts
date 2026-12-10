// Contract: a busy or `aria-disabled` Button cancels its click and never runs the caller's click
// handler; an enabled Button runs it once. A busy Button also marks itself busy and disabled and
// shows the spinner. The canceled click is what stops a double submit and the implicit submit of a
// clean form when the admin presses Enter in a field.
// Defect it catches: a guard that only styles the button (`pointer-events: none`) and lets a
// keyboard or implicit-submit click through, or a guard that drops the click of an enabled button.
// Why no stronger test covers it: the Vitest suite has no DOM; this test renders the real Button
// through `react-dom/server` and calls the click handler that reaches the rendered element. The
// e2e spec `leave-guard.spec.ts` covers the implicit submit in a browser.
import { createElement, type HTMLAttributes, type MouseEvent } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { Button } from "./button";

/** Renders a Button and returns its markup and the click handler of the rendered element. */
function renderButton(props: Record<string, unknown>) {
  let handler: ((event: { preventDefault: () => void }) => void) | undefined;
  const markup = renderToStaticMarkup(
    createElement(Button, {
      ...props,
      render: (elementProps: HTMLAttributes<HTMLButtonElement>) => {
        // Test double: the guard reads only `preventDefault` of the click event.
        handler = (event) => elementProps.onClick?.(event as MouseEvent<HTMLButtonElement>);
        return createElement("button", elementProps);
      },
    }),
  );
  return { markup, click: handler };
}

describe("Button activation guard", () => {
  it.each([
    { state: "aria-disabled", props: { "aria-disabled": true }, runs: false },
    { state: "aria-disabled as text", props: { "aria-disabled": "true" }, runs: false },
    { state: "busy", props: { busy: true }, runs: false },
    { state: "enabled", props: {}, runs: true },
  ])("$state: the handler runs is $runs", ({ props, runs }) => {
    const onClick = vi.fn();
    const preventDefault = vi.fn();
    const { click } = renderButton({ ...props, onClick });

    click?.({ preventDefault });

    expect(onClick).toHaveBeenCalledTimes(runs ? 1 : 0);
    expect(preventDefault).toHaveBeenCalledTimes(runs ? 0 : 1);
  });

  it("marks a busy button busy and disabled and shows the spinner", () => {
    const { markup } = renderButton({ busy: true, children: "Save" });

    expect(markup).toContain('aria-busy="true"');
    expect(markup).toContain('aria-disabled="true"');
    expect(markup).toContain("data-busy-icon");
  });
});
