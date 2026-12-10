import { useRouter } from "@tanstack/react-router";
import { useCallback, useReducer, useRef } from "react";
import { ApiError, errorMessage } from "@/api/errors";
import { fieldErrors } from "@/api/form-errors";
import type { TestErrorEvent, TestResultEvent, TestServerRequest } from "@/api/gen/signalbox";
import { redirectToLogin } from "@/lib/session-redirect";
import { type SSEEvent, streamSSE, type TestEvents } from "@/live/sse";

/** Test steps in run order. */
export const TEST_STEPS = ["pull", "start", "connect", "discover", "list"] as const;

/** Name of one test step. */
export type TestStepName = (typeof TEST_STEPS)[number];

/** Progress of one test step. */
export type StepStatus = "pending" | "running" | "ok" | "failed";

/** State of one server test run. */
export type TestState = {
  /** `idle` before the first run, `passed` after a result, `failed` after an error. */
  phase: "idle" | "running" | "passed" | "failed";
  /** Status of each step. */
  steps: Record<TestStepName, StepStatus>;
  /** Layer download progress by layer ID. */
  pull: Record<string, { current: number; total: number }>;
  /** Result of a passed test. */
  result?: TestResultEvent;
  /** Failure that the server reported. */
  error?: TestErrorEvent;
  /** API failure that happened before the stream started, with its field errors. */
  problem?: ApiError;
  /** Failure of the connection itself. */
  message?: string;
};

/** Initial state before a run. */
const IDLE: TestState = {
  phase: "idle",
  steps: {
    pull: "pending",
    start: "pending",
    connect: "pending",
    discover: "pending",
    list: "pending",
  },
  pull: {},
};

/** Reducer action of the test state. */
type TestAction =
  | { type: "begin" }
  | { type: "event"; event: SSEEvent<TestEvents> }
  | { type: "problem"; error: ApiError }
  | { type: "message"; message: string }
  | { type: "end" };

/** Applies one action to the test state. */
function reduce(state: TestState, action: TestAction): TestState {
  switch (action.type) {
    case "begin":
      return { ...IDLE, phase: "running" };
    case "event": {
      /** Event under reduction. */
      const event = action.event;
      if (event.name === "step") {
        return { ...state, steps: { ...state.steps, [event.data.name]: event.data.status } };
      }
      if (event.name === "pull_progress") {
        return {
          ...state,
          pull: {
            ...state.pull,
            [event.data.id]: { current: event.data.current, total: event.data.total },
          },
        };
      }
      if (event.name === "result") {
        return { ...state, phase: "passed", result: event.data };
      }
      return { ...state, phase: "failed", error: event.data };
    }
    case "problem":
      return { ...state, phase: "failed", problem: action.error };
    case "message":
      return { ...state, phase: "failed", message: action.message };
    case "end":
      return state.phase === "running"
        ? { ...state, phase: "failed", message: "The test ended without a result." }
        : state;
  }
}

/** Test state with the functions that start and abort a run. */
export type ServerTest = {
  /** Current state. */
  state: TestState;
  /**
   * Aborts a running test and starts a new one. `onFieldErrors` receives the field errors, by API
   * location, of a request that the API rejected.
   */
  start: (body: TestServerRequest, onFieldErrors: (errors: Record<string, string>) => void) => void;
  /** Aborts a running test without starting a new one. */
  abort: () => void;
};

/**
 * Runs `POST /servers/test` through the SSE helper and keeps the steps, pull progress, and result
 * in state. A new run or `abort` closes the previous stream, which stops the test on the server.
 * A rejected request with a 401 sends the user to the login page, as the query cache handler does.
 */
export function useServerTest(): ServerTest {
  /** State of the current run. */
  const [state, dispatch] = useReducer(reduce, IDLE);
  /** Router for the login redirect of an expired session. */
  const router = useRouter();
  /** Controller of the stream that is open now. */
  const controller = useRef<AbortController | undefined>(undefined);
  /** Aborts the open stream. */
  const abort = useCallback(() => {
    controller.current?.abort();
    controller.current = undefined;
  }, []);
  /** Starts a run and reads its stream until it ends. */
  const start = useCallback(
    (body: TestServerRequest, onFieldErrors: (errors: Record<string, string>) => void) => {
      abort();
      /** Controller that belongs to this run. */
      const own = new AbortController();
      controller.current = own;
      dispatch({ type: "begin" });
      streamSSE<TestEvents>("/servers/test", {
        method: "POST",
        body,
        signal: own.signal,
        onEvent: (event) => dispatch({ type: "event", event }),
      }).then(
        () => {
          if (!own.signal.aborted) {
            dispatch({ type: "end" });
          }
        },
        (error: unknown) => {
          if (own.signal.aborted) {
            return;
          }
          if (error instanceof ApiError) {
            if (error.status === 401) {
              redirectToLogin(router);
            }
            dispatch({ type: "problem", error });
            /** Field messages of the problem by API location. */
            const fields = fieldErrors(error.problem);
            if (Object.keys(fields).length > 0) {
              onFieldErrors(fields);
            }
          } else {
            dispatch({
              type: "message",
              message: errorMessage(error),
            });
          }
        },
      );
    },
    [abort, router],
  );
  return { state, start, abort };
}
