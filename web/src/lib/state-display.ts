/** Color group of a state pill, mapped to design tokens by the pill component. */
export type StateTone = "success" | "info" | "warning" | "danger" | "neutral";

/** Lucide icon names that server states use. */
export type StateIcon =
  | "circle-check"
  | "loader"
  | "key-round"
  | "log-in"
  | "circle-x"
  | "circle-pause"
  | "triangle-alert";

/** How the UI shows one server state (TDS 6.2). */
export type StateDisplay = {
  /** Text label of the pill. */
  label: string;
  /** Lucide icon name. */
  icon: StateIcon;
  /** Color group. */
  tone: StateTone;
  /** True when the icon spins. */
  spin: boolean;
  /** Amber badge next to a `Ready` pill whose health check fails; undefined otherwise. */
  badge?: { label: string; icon: StateIcon; tone: StateTone };
};

/** Display rows by supervisor state name. */
const DISPLAY: Record<string, Omit<StateDisplay, "badge">> = {
  Ready: { label: "Ready", icon: "circle-check", tone: "success", spin: false },
  Starting: { label: "Starting", icon: "loader", tone: "info", spin: true },
  Connecting: { label: "Connecting", icon: "loader", tone: "info", spin: true },
  NeedsConfig: { label: "Needs config", icon: "key-round", tone: "warning", spin: false },
  NeedsAuth: { label: "Needs auth", icon: "log-in", tone: "warning", spin: false },
  Failed: { label: "Failed", icon: "circle-x", tone: "danger", spin: false },
  Disabled: { label: "Disabled", icon: "circle-pause", tone: "neutral", spin: false },
  Stopping: { label: "Stopping", icon: "circle-pause", tone: "neutral", spin: false },
};

/** Fields of a server that decide whether it needs the admin; the API `Server` type has them. */
type AttentionSubject = {
  /** False when the admin stopped the server. */
  enabled: boolean;
  /** Supervisor state and health. */
  status: { state: string; healthy: boolean };
};

/**
 * Returns true when an enabled server needs the admin: it failed, it needs authentication or
 * configuration, or it is `Ready` with a failing health check. Every attention count and filter
 * (sidebar badge, dashboard strip, command palette, Servers filter, inspector) uses this rule, so
 * their counts agree.
 */
export function needsAttention(server: AttentionSubject): boolean {
  /** Supervisor state name. */
  const state = server.status.state;
  return (
    server.enabled &&
    (state === "Failed" ||
      state === "NeedsAuth" ||
      state === "NeedsConfig" ||
      (state === "Ready" && !server.status.healthy))
  );
}

/**
 * Returns the label, icon, and tone for a supervisor state. `Ready` with `healthy` false adds the
 * amber "Unhealthy" badge. An unknown state shows its raw name with the neutral tone.
 */
export function stateDisplay(state: string, healthy: boolean): StateDisplay {
  /** Row for the state, or a neutral fallback for an unknown name. */
  const row = DISPLAY[state] ?? {
    label: state,
    icon: "circle-pause" as const,
    tone: "neutral" as const,
    spin: false,
  };
  if (state === "Ready" && !healthy) {
    return { ...row, badge: { label: "Unhealthy", icon: "triangle-alert", tone: "warning" } };
  }
  return { ...row };
}
