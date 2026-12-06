/** Width of the sparkline drawing in viewBox units. */
const WIDTH = 120;

/** Height of the sparkline drawing in viewBox units. */
const HEIGHT = 28;

/** Props of `Sparkline`. */
type SparklineProps = {
  /** Values to draw from left to right; fewer than two values draw a flat line. */
  values: number[];
};

/** Returns the `points` attribute of a polyline for the values; the largest value touches the top edge. */
function polylinePoints(values: number[]): string {
  if (values.length < 2) {
    return `0,${HEIGHT - 1} ${WIDTH},${HEIGHT - 1}`;
  }
  /** Largest value, at least 1 so an all-zero series draws along the bottom. */
  const max = Math.max(1, ...values);
  return values
    .map((value, index) => {
      /** Horizontal position of the value. */
      const x = (index / (values.length - 1)) * WIDTH;
      /** Vertical position; 1 unit of padding keeps the stroke inside the box. */
      const y = HEIGHT - 1 - (value / max) * (HEIGHT - 2);
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(" ");
}

/** Small decorative line chart as an inline SVG polyline; the numbers next to it carry the meaning. */
export function Sparkline({ values }: SparklineProps) {
  return (
    <svg
      viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
      preserveAspectRatio="none"
      className="h-7 w-full text-primary"
      aria-hidden="true"
    >
      <polyline
        points={polylinePoints(values)}
        fill="none"
        stroke="currentColor"
        strokeWidth={1.5}
        vectorEffect="non-scaling-stroke"
      />
    </svg>
  );
}
