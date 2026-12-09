import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { z } from "zod";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { AboutTab } from "@/features/settings/about-tab";
import { DataTab } from "@/features/settings/data-tab";
import { DockerTab } from "@/features/settings/docker-tab";
import { GeneralTab } from "@/features/settings/general-tab";
import { SecretsTab } from "@/features/settings/secrets-tab";
import { SecurityTab } from "@/features/settings/security-tab";

/** Settings sections in tab order with their labels. */
const SECTIONS = [
  { id: "general", label: "General" },
  { id: "security", label: "Security" },
  { id: "docker", label: "Docker" },
  { id: "secrets", label: "Secrets" },
  { id: "data", label: "Data" },
  { id: "about", label: "About" },
] as const;

/** Settings route; the search parameter `section` selects the tab. */
export const Route = createFileRoute("/_app/settings")({
  /** Search parameter `section` names the open tab and defaults to General. */
  validateSearch: z.object({
    section: z.enum(["general", "security", "docker", "secrets", "data", "about"]).catch("general"),
  }),
  /** Renders the tabs. */
  component: SettingsPage,
});

/** Settings page with one tab for each section. */
function SettingsPage() {
  /** Open section from the search parameter. */
  const { section } = Route.useSearch();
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
          <SecretsTab />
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
