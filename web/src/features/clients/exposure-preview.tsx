import type { ReactNode } from "react";
import { Chip } from "@/components/ui/badge";
import { BudgetMeter } from "@/components/ui/meter";
import { CautionLine } from "@/features/settings/inset-rows";
import { compactCount } from "@/lib/format";
import { cn } from "@/lib/utils";
import {
  automaticReason,
  type EffectiveExposure,
  EXPOSURE_LABELS,
  type ExposureEstimate,
  type ExposureMode,
  effectiveExposure,
  listedTools,
} from "./exposure";

/** Modes that the preview compares, in display order. */
const COMPARED_MODES: EffectiveExposure[] = ["direct", "deferred"];

/** Hint of each exposure mode, for the Tool exposure field. */
export const EXPOSURE_HINTS: Record<ExposureMode, ReactNode> = {
  auto: "Selects Direct or Deferred from the size of the profile. The mode can change when the profile or its server tools change.",
  direct:
    "Lists every profile tool. Use it for clients with native tool search or per-tool approvals.",
  deferred: (
    <>
      Lists <span className="font-mono">search_tools</span> and{" "}
      <span className="font-mono">call_tool</span> in place of the server tools. Allowed Signalbox
      tools stay in the list.
    </>
  ),
};

/** Props of `ExposureBadge`. */
type ExposureBadgeProps = {
  /** Mode that the gateway applies; undefined while it is unknown. */
  exposure: EffectiveExposure | undefined;
  /** Extra classes on the chip, for example a lower height in a table row. */
  className?: string;
};

/** Chip with the effective exposure mode of a client, or a hyphen while the mode is unknown. */
export function ExposureBadge({ exposure, className }: ExposureBadgeProps) {
  return exposure ? (
    <Chip className={className}>{EXPOSURE_LABELS[exposure]}</Chip>
  ) : (
    <span className="text-muted-foreground">-</span>
  );
}

/** Props of `ExposurePreview`. */
type ExposurePreviewProps = {
  /** Mode selected in the form. */
  mode: ExposureMode;
  /** Estimate of the selected profile; undefined when the API reports none. */
  estimate: ExposureEstimate | undefined;
};

/**
 * Preview of the selected mode and profile: the effective mode with its reason, the listed tools
 * and token estimate of Direct and Deferred, the savings, and the approval risk of Deferred.
 */
export function ExposurePreview({ mode, estimate }: ExposurePreviewProps) {
  /** Mode that the gateway applies after a save. */
  const effective = effectiveExposure(mode, estimate);
  return (
    <div className="grid gap-3 text-xs" data-testid="exposure-preview">
      {/* Another profile or mode changes this line without a focus change, so it is a live region. */}
      <div aria-live="polite" className="grid gap-1">
        <p className="flex flex-wrap items-center gap-2">
          <span className="font-medium">Effective mode</span>
          <ExposureBadge exposure={effective} />
        </p>
        {mode === "auto" && estimate ? (
          <p className="text-muted-foreground">{automaticReason(estimate)}</p>
        ) : null}
      </div>
      {estimate ? (
        <ExposureComparison estimate={estimate} effective={effective} />
      ) : (
        <p className="text-muted-foreground">No token estimate for this profile.</p>
      )}
      {effective === "deferred" ? (
        <CautionLine>
          Approval of <span className="font-mono">call_tool</span> in the client can cover every
          server tool in the profile. Use Direct for per-tool approvals or native tool search.
        </CautionLine>
      ) : null}
    </div>
  );
}

/** Listed tools and token estimate of each mode on a shared scale, then the difference. */
function ExposureComparison({
  estimate,
  effective,
}: {
  /** Estimate of the selected profile. */
  estimate: ExposureEstimate;
  /** Mode whose row is emphasized. */
  effective: EffectiveExposure | undefined;
}) {
  /** Listed tools of each mode. */
  const tools = listedTools(estimate);
  /** Token estimate of each mode. */
  const tokens: Record<EffectiveExposure, number> = {
    direct: estimate.directTokens,
    deferred: estimate.deferredTokens,
  };
  /** Tokens that Deferred saves; negative when its two tools cost more than the server tools. */
  const savings = tokens.direct - tokens.deferred;
  return (
    <div className="grid gap-2 tabular-nums">
      <p className="text-muted-foreground">
        {estimate.upstreamTools} server {estimate.upstreamTools === 1 ? "tool" : "tools"},{" "}
        {estimate.systemTools} Signalbox {estimate.systemTools === 1 ? "tool" : "tools"}
      </p>
      {/* The rows share the columns of the list, so the bars and the numbers line up. */}
      <dl className="m-0 grid grid-cols-[auto_minmax(2rem,1fr)_auto_auto] gap-x-3 gap-y-1.5">
        {COMPARED_MODES.map((option) => (
          <div
            key={option}
            className={cn(
              "col-span-4 grid grid-cols-subgrid items-center",
              option === effective ? "font-medium text-foreground" : "text-muted-foreground",
            )}
          >
            <dt>{EXPOSURE_LABELS[option]}</dt>
            <dd className="m-0">
              <BudgetMeter
                value={tokens[option]}
                max={Math.max(tokens.direct, tokens.deferred, 1)}
                label={`${EXPOSURE_LABELS[option]} context tokens`}
                valueText={`≈ ${compactCount(tokens[option])} tokens`}
              />
            </dd>
            <dd className="m-0 text-right">
              {tools[option]} {tools[option] === 1 ? "tool" : "tools"}
            </dd>
            <dd className="m-0 text-right">≈ {compactCount(tokens[option])} tokens</dd>
          </div>
        ))}
      </dl>
      <p>
        {savings > 0
          ? `Deferred saves ≈ ${compactCount(savings)} tokens (${Math.round((savings / tokens.direct) * 100)}%).`
          : savings < 0
            ? `Deferred adds ≈ ${compactCount(-savings)} tokens.`
            : "Direct and Deferred use the same number of tokens."}
      </p>
    </div>
  );
}
