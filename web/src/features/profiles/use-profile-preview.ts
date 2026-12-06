import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { previewProfile, type Rule } from "@/api/gen/signalbox";

/** Key prefix of every profile preview query; a saved profile invalidates it. */
export const PROFILE_PREVIEW_KEY = "profile-preview";

/**
 * Returns the tools and the token estimate that a rule set exposes, from `preview-profile`. The
 * query waits while `rules` is undefined and keeps the previous result while a new rule set loads.
 * `profileId` only has to name an existing profile; the preview does not save the rules.
 */
export function useProfilePreview(profileId: string, rules: Rule[] | undefined) {
  return useQuery({
    queryKey: [PROFILE_PREVIEW_KEY, profileId, rules],
    queryFn: () => previewProfile(profileId, { rules: rules ?? [] }),
    enabled: rules !== undefined,
    placeholderData: keepPreviousData,
  });
}
