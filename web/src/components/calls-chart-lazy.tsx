import { type ComponentProps, lazy, Suspense } from "react";
import { SegmentedControl, type SegmentedOption } from "@/components/ui/segmented-control";
import { Skeleton } from "@/components/ui/skeleton";

/** Statistics windows that the control offers, with their labels. */
const WINDOWS: SegmentedOption<"1h" | "24h" | "7d">[] = [
  { value: "1h", label: "1h" },
  { value: "24h", label: "24h" },
  { value: "7d", label: "7d" },
];

/** Statistics window of the call charts. */
export type StatsWindow = "1h" | "24h" | "7d";

/** Props of `WindowSelect`. */
type WindowSelectProps = {
  /** Selected window. */
  value: StatsWindow;
  /** Called with the window that the user picks. */
  onChange: (value: StatsWindow) => void;
};

/** Segmented window switcher for the call charts. */
export function WindowSelect({ value, onChange }: WindowSelectProps) {
  return (
    <SegmentedControl
      aria-label="Window"
      size="sm"
      options={WINDOWS}
      value={value}
      onValueChange={onChange}
    />
  );
}

/** Chart component; its module, and so the recharts library, loads when the first chart renders. */
const CallsChart = lazy(() =>
  import("@/components/calls-chart").then((module) => ({ default: module.CallsChart })),
);

/**
 * Call charts that load the charting library on demand, so a page that shows them does not wait
 * for it. While the library loads, a skeleton with the height of the charts keeps the layout still.
 */
export function LazyCallsChart(props: ComponentProps<typeof CallsChart>) {
  return (
    <Suspense fallback={<Skeleton className="h-48" />}>
      <CallsChart {...props} />
    </Suspense>
  );
}
