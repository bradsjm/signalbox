import type { AnyFormApi } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { toast } from "sonner";
import {
  getGetSettingsQueryKey,
  type Settings,
  type SettingsPatch,
  useGetSettings,
  useUpdateSettings,
} from "@/api/gen/signalbox";
import { reportSubmitError, type SubmitErrorOptions } from "@/api/submit-error";
import { LoadError } from "@/components/load-error";
import { Skeleton } from "@/components/ui/skeleton";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";

/** Props of a settings form that starts from the saved settings. */
export type SettingsFormProps = {
  /** Saved settings that the form shows and that Cancel restores. */
  settings: Settings;
};

/** Props of `SettingsGate`. */
type SettingsGateProps = {
  /** Height class of the skeleton that shows while the settings load, for example "h-32". */
  skeletonClassName: string;
  /** Renders the content with the loaded settings. */
  children: (settings: Settings) => ReactNode;
};

/** Loads the settings for a settings form: a skeleton while they load, the load error on failure. */
export function SettingsGate({ skeletonClassName, children }: SettingsGateProps) {
  /** Current settings. */
  const settings = useGetSettings();
  if (settings.data) {
    return children(settings.data);
  }
  return settings.isError ? (
    <LoadError queries={[settings]} className="max-w-2xl" />
  ) : (
    <Skeleton className={`max-w-2xl ${skeletonClassName}`} />
  );
}

/**
 * Returns a function that saves a settings patch. On success it stores the returned settings in
 * the query cache, shows a toast, and resolves to them; on failure it shows the field errors in
 * `form` or an error toast, and resolves to undefined.
 */
export function useSaveSettings(): {
  /** Saves the patch; `options` maps API locations to the fields of `form`. */
  save: (
    patch: SettingsPatch,
    form: AnyFormApi,
    options?: SubmitErrorOptions,
  ) => Promise<Settings | undefined>;
} {
  /** Query client that holds the settings cache. */
  const queryClient = useQueryClient();
  /** Mutation that sends the patch. */
  const update = useUpdateSettings();
  return {
    save: async (patch, form, options) => {
      try {
        /** Settings that the API returned after the change. */
        const saved = await update.mutateAsync({ data: patch });
        queryClient.setQueryData(getGetSettingsQueryKey(), saved);
        // The tool separator is part of every exposed tool name in the profile previews.
        if (patch.toolSeparator !== undefined) {
          void queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] });
        }
        toast.success("Settings saved.");
        return saved;
      } catch (error) {
        reportSubmitError(error, "Save", form, options);
        return undefined;
      }
    },
  };
}
