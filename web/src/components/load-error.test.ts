// Contract: when a query of a view failed, `LoadError` renders an alert, and one click on its
// Retry button refetches each failed query once and leaves the healthy queries alone.
// Defect: a view whose query failed showed its loading skeleton forever; an alert whose button
// does not refetch the failed query leaves the user with no recovery short of a page reload.
// No stronger test covers it: the other web tests cover plain logic; none renders a load state.
// The file is `.ts` because Vitest collects only `src/**/*.test.ts`; the test calls the
// component as a function, so it needs no JSX and no DOM.
import { isValidElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, type Mock, vi } from "vitest";
import { ApiError } from "@/api/errors";
import { LoadError, type LoadErrorQuery } from "./load-error";

/** Returns the click handlers of the elements in a React element tree, in tree order. */
function clickHandlers(node: ReactNode): (() => void)[] {
  if (Array.isArray(node)) {
    return node.flatMap((child: ReactNode) => clickHandlers(child));
  }
  if (!isValidElement<{ onClick?: () => void; children?: ReactNode }>(node)) {
    return [];
  }
  return [
    ...(node.props.onClick ? [node.props.onClick] : []),
    ...clickHandlers(node.props.children),
  ];
}

/** Returns a query stub whose `refetch` is a spy. */
function query(isError: boolean): LoadErrorQuery & { refetch: Mock<() => unknown> } {
  return {
    isError,
    error: isError ? new ApiError(503, { detail: "Store unavailable" }) : null,
    isFetching: false,
    refetch: vi.fn<() => unknown>(),
  };
}

describe("LoadError", () => {
  it("renders an alert whose Retry button refetches only the failed queries", () => {
    const failedA = query(true);
    const healthy = query(false);
    const failedB = query(true);
    const element = LoadError({ queries: [failedA, healthy, failedB] });

    // The root element of the rendered markup carries the alert role.
    expect(renderToStaticMarkup(element)).toMatch(/^<div\b[^>]*\brole="alert"/);
    const handlers = clickHandlers(element);
    expect(handlers).toHaveLength(1);
    handlers[0]?.();
    expect(failedA.refetch).toHaveBeenCalledTimes(1);
    expect(failedB.refetch).toHaveBeenCalledTimes(1);
    expect(healthy.refetch).not.toHaveBeenCalled();
  });
});
