import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { getGetSettingsQueryOptions } from "@/api/gen/signalbox";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AboutTab } from "@/features/settings/about-tab";
import { DataTab } from "@/features/settings/data-tab";
import { DockerTab } from "@/features/settings/docker-tab";
import { GeneralTab } from "@/features/settings/general-tab";
import { SecretsTab } from "@/features/settings/secrets-tab";
import { SecurityTab } from "@/features/settings/security-tab";
import { oneOf, optional, text } from "@/routes/-search";

/** Settings sections in tab order with their labels. */
const SECTIONS = [
  { id: "general", label: "General" },
  { id: "security", label: "Security" },
  { id: "docker", label: "Docker" },
  { id: "secrets", label: "Secrets" },
  { id: "data", label: "Data" },
  { id: "about", label: "About" },
] as const;

/**
 * Settings route; the search parameter `section` selects the tab, and `secret` opens the value
 * dialog of a secret on the Secrets tab.
 */
export const Route = createFileRoute("/_app/settings")({
  /** Search parameter `section` names the open tab and defaults to General. */
  validateSearch: (search: Record<string, unknown>) => ({
    section:
      oneOf(search.section, ["general", "security", "docker", "secrets", "data", "about"]) ??
      "general",
    ...optional({ secret: text(search.secret) }),
  }),
  /**
   * Starts the settings that most sections read.
   * It starts the prefetches without waiting, so navigation never waits for data or retries.
   */
  loader: ({ context }) => {
    void Promise.all([context.queryClient.prefetchQuery(getGetSettingsQueryOptions())]);
  },
  /** Renders the tabs. */
  component: SettingsPage,
});

/** Settings page with one tab for each section. */
function SettingsPage() {
  /** Open section and the secret to update from the search parameters. */
  const { section, secret } = Route.useSearch();
  /** Navigation function that changes the search parameter. */
  const navigate = useNavigate({ from: Route.fullPath });
  return (
    <div className="grid grid-cols-1 gap-4">
      <h1 className="sb-title">Settings</h1>
      <Tabs
        value={section}
        onValueChange={(value) =>
          navigate({ search: { section: value as (typeof SECTIONS)[number]["id"] } })
        }
      >
        {/* A narrow screen scrolls the tab bar sideways instead of widening the page. */}
        <TabsList variant="line" className="overflow-x-auto [scrollbar-width:none]">
          {SECTIONS.map((item) => (
            <TabsTrigger key={item.id} value={item.id}>
              {item.label}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="general">
          <GeneralTab />
        </TabsContent>
        <TabsContent value="security">
          <SecurityTab />
        </TabsContent>
        <TabsContent value="docker">
          <DockerTab />
        </TabsContent>
        <TabsContent value="secrets">
          <SecretsTab
            updateId={secret}
            onUpdateClosed={() => void navigate({ search: { section }, replace: true })}
          />
        </TabsContent>
        <TabsContent value="data">
          <DataTab />
        </TabsContent>
        <TabsContent value="about">
          <AboutTab />
        </TabsContent>
      </Tabs>
    </div>
  );
}
