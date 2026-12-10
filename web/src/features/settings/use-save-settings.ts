import type { AnyFormApi } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  getGetSettingsQueryKey,
  type Settings,
  type SettingsPatch,
  useUpdateSettings,
} from "@/api/gen/signalbox";
import { reportSubmitError, type SubmitErrorOptions } from "@/api/submit-error";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";

/** Props of a settings form that starts from the saved settings. */
export type SettingsFormProps = {
  /** Saved settings that the form shows and that Cancel restores. */
  settings: Settings;
};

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
