import { cn } from "@/lib/utils";

/** Width of the sparkline drawing in viewBox units. */
const WIDTH = 120;

/** Height of the sparkline drawing in viewBox units. */
const HEIGHT = 26;

/** Props of `Sparkline`. */
type SparklineProps = {
  /** Values to draw from left to right; fewer than two values draw a flat line. */
  values: number[];
  /** Optional extra classes on the SVG element. */
  className?: string;
};

/** Builds line and area SVG path strings from numeric series values. */
function sparkPaths(values: number[]): { line: string; area: string } {
  if (values.length < 2) {
    return {
      line: `M0,${HEIGHT - 1.5} L${WIDTH},${HEIGHT - 1.5}`,
      area: `M0,${HEIGHT - 1.5} L${WIDTH},${HEIGHT - 1.5} L${WIDTH},${HEIGHT} L0,${HEIGHT} Z`,
    };
  }
  /** Largest value, at least 1 so an all-zero series draws cleanly along the bottom. */
  const max = Math.max(1, ...values);
  /** Coordinate pairs for each sample. */
  const pts = values.map((value, index) => ({
    x: (index / (values.length - 1)) * WIDTH,
    y: HEIGHT - 2 - (value / max) * (HEIGHT - 5),
  }));
  /** SVG path commands joined across every sample point. */
  const line = pts
    .map((pt, index) => `${index === 0 ? "M" : "L"}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`)
    .join(" ");
  return {
    line,
    area: `${line} L${WIDTH},${HEIGHT} L0,${HEIGHT} Z`,
  };
}

/** Series Gray sparkline with an 8% area under the line; surrounding numerals convey the accessible value. */
export function Sparkline({ values, className }: SparklineProps) {
  /** Line and soft-fill SVG paths. */
  const { line, area } = sparkPaths(values);
  return (
    <svg
      viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
      preserveAspectRatio="none"
      className={cn("block h-6.5 w-full text-series", className)}
      aria-hidden="true"
    >
      <path d={area} fill="currentColor" fillOpacity={0.08} />
      <path
        d={line}
        fill="none"
        stroke="currentColor"
        strokeWidth={1.5}
        strokeLinecap="round"
        strokeLinejoin="round"
        vectorEffect="non-scaling-stroke"
      />
    </svg>
  );
}
