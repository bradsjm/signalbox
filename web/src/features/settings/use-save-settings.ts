import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  getGetSettingsQueryKey,
  type Settings,
  type SettingsPatch,
  useUpdateSettings,
} from "@/api/gen/signalbox";
import { reportSubmitError } from "@/api/submit-error";
import { PROFILE_PREVIEW_KEY } from "@/features/profiles/use-profile-preview";

/** Props of a settings form that starts from the saved settings. */
export type SettingsFormProps = {
  /** Saved settings that the form shows and that Cancel restores. */
  settings: Settings;
};

/**
 * Returns a function that saves a settings patch. On success it stores the returned settings in
 * the query cache and shows a toast; on failure it reports field errors or an error toast. It
 * resolves to true when the save succeeded.
 */
export function useSaveSettings(): {
  /** Saves the patch and resolves to true on success. */
  save: (
    patch: SettingsPatch,
    setFieldErrors: (errors: Record<string, string>) => void,
  ) => Promise<boolean>;
  /** True while a save request runs. */
  saving: boolean;
} {
  /** Query client that holds the settings cache. */
  const queryClient = useQueryClient();
  /** Mutation that sends the patch. */
  const update = useUpdateSettings();
  return {
    saving: update.isPending,
    save: async (patch, setFieldErrors) => {
      try {
        /** Settings that the API returned after the change. */
        const saved = await update.mutateAsync({ data: patch });
        queryClient.setQueryData(getGetSettingsQueryKey(), saved);
        // The tool separator is part of every exposed tool name in the profile previews.
        if (patch.toolSeparator !== undefined) {
          void queryClient.invalidateQueries({ queryKey: [PROFILE_PREVIEW_KEY] });
        }
        toast.success("Settings saved.");
        return true;
      } catch (error) {
        reportSubmitError(error, "Save", setFieldErrors);
        return false;
      }
    },
  };
}
