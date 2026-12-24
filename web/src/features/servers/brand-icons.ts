/*
 * Product logos of the server icon picker. Each logo must be readable at 16px.
 *
 * Filled logos come from Simple Icons (CC0; the trademarks stay with their owners). Outlined
 * logos come from Tabler Icons, for products that Simple Icons lacks or draws as a wordmark:
 *
 * MIT License, Copyright (c) 2020-2026 Paweł Kuna
 *
 * Permission is hereby granted, free of charge, to any person obtaining a copy of this software
 * and associated documentation files (the "Software"), to deal in the Software without
 * restriction, including without limitation the rights to use, copy, modify, merge, publish,
 * distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the
 * Software is furnished to do so, subject to the following conditions:
 *
 * The above copyright notice and this permission notice shall be included in all copies or
 * substantial portions of the Software.
 *
 * THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING
 * BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND
 * NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM,
 * DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
 * OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
 */

import { createLucideIcon } from "lucide-react";
import type { ComponentType, SVGProps } from "react";
import {
  siAirtable,
  siAnthropic,
  siAsana,
  siBitbucket,
  siBlender,
  siBrave,
  siClaude,
  siClickhouse,
  siCloudflare,
  siConfluence,
  siDatabricks,
  siDigitalocean,
  siDiscord,
  siDocker,
  siDuckdb,
  siElasticsearch,
  siFigma,
  siFirebase,
  siFirefoxbrowser,
  siGit,
  siGithub,
  siGitlab,
  siGmail,
  siGodotengine,
  siGooglebigquery,
  siGooglecalendar,
  siGooglechrome,
  siGooglecloud,
  siGoogledrive,
  siGooglegemini,
  siGrafana,
  siHomeassistant,
  siHubspot,
  siHuggingface,
  siJira,
  siKubernetes,
  siLinear,
  siMariadb,
  siMongodb,
  siNeo4j,
  siNetlify,
  siNotion,
  siNpm,
  siObsidian,
  siOllama,
  siPagerduty,
  siPaypal,
  siPerplexity,
  siPostgresql,
  siPostman,
  siPrometheus,
  siProxmox,
  siQdrant,
  siRedis,
  siSentry,
  siShopify,
  siSnowflake,
  siSqlite,
  siStripe,
  siSupabase,
  siTelegram,
  siTerraform,
  siTrello,
  siUnity,
  siVercel,
  siWhatsapp,
  siWikipedia,
  siZendesk,
} from "simple-icons";

/** One entry of the server icon catalog. */
export type ServerIconEntry = {
  /** Stored icon name. */
  name: string;
  /** Readable name, which the picker shows and searches. */
  label: string;
  /** Glyph component in `currentColor`. */
  Icon: ComponentType<SVGProps<SVGSVGElement>>;
};

/** One titled section of the icon picker. */
export type ServerIconGroup = {
  /** Section title. */
  title: string;
  /** Icons in display order. */
  items: ServerIconEntry[];
};

/** Returns the entry of a filled Simple Icons logo; the path replaces the Lucide stroke. */
function filled(name: string, { title, path }: { title: string; path: string }): ServerIconEntry {
  return {
    name: `brand-${name}`,
    label: title,
    Icon: createLucideIcon(name, [
      ["path", { d: path, fill: "currentColor", stroke: "none", key: name }],
    ]),
  };
}

/** Returns the entry of an outlined Tabler logo, drawn with the stroke of the Lucide icons. */
function outlined(name: string, label: string, paths: string[]): ServerIconEntry {
  return {
    name: `brand-${name}`,
    label,
    Icon: createLucideIcon(
      name,
      paths.map((path) => ["path", { d: path, key: path }]),
    ),
  };
}

/** Product logo sections of the icon picker. */
export const BRAND_ICON_GROUPS: ServerIconGroup[] = [
  {
    title: "Code logos",
    items: [
      filled("github", siGithub),
      filled("gitlab", siGitlab),
      filled("bitbucket", siBitbucket),
      filled("git", siGit),
      filled("docker", siDocker),
      filled("kubernetes", siKubernetes),
      filled("terraform", siTerraform),
      filled("postman", siPostman),
      filled("npm", siNpm),
    ],
  },
  {
    title: "Data logos",
    items: [
      filled("postgresql", siPostgresql),
      outlined("mysql", "MySQL", [
        "M13 21c-1.427 -1.026 -3.59 -3.854 -4 -6c-.486 .77 -1.501 2 -2 2c-1.499 -.888 -.574 -3.973 0 -6c-1.596 -1.433 -2.468 -2.458 -2.5 -4c-3.35 -3.44 -.444 -5.27 2.5 -3h1c8.482 .5 6.421 8.07 9 11.5c2.295 .522 3.665 2.254 5 3.5c-2.086 -.2 -2.784 -.344 -3.5 0c.478 1.64 2.123 2.2 3.5 3",
        "M9 7h.01",
      ]),
      filled("mariadb", siMariadb),
      filled("sqlite", siSqlite),
      filled("redis", siRedis),
      filled("mongodb", siMongodb),
      filled("supabase", siSupabase),
      filled("neo4j", siNeo4j),
      filled("elasticsearch", siElasticsearch),
      filled("clickhouse", siClickhouse),
      filled("snowflake", siSnowflake),
      filled("databricks", siDatabricks),
      filled("qdrant", siQdrant),
      filled("duckdb", siDuckdb),
      filled("bigquery", siGooglebigquery),
      filled("firebase", siFirebase),
    ],
  },
  {
    title: "Cloud logos",
    items: [
      filled("google-cloud", siGooglecloud),
      outlined("azure", "Azure", [
        "M6 7.5l-4 9.5h4l6 -15l-6 5.5",
        "M22 20l-7 -15l-3 7l4 5l-8 3l14 0",
      ]),
      filled("cloudflare", siCloudflare),
      filled("vercel", siVercel),
      filled("netlify", siNetlify),
      filled("digitalocean", siDigitalocean),
      filled("proxmox", siProxmox),
      filled("grafana", siGrafana),
      filled("prometheus", siPrometheus),
      filled("sentry", siSentry),
      filled("pagerduty", siPagerduty),
    ],
  },
  {
    title: "Work logos",
    items: [
      outlined("slack", "Slack", [
        "M12 12v-6a2 2 0 0 1 4 0v6m0 -2a2 2 0 1 1 2 2h-6",
        "M12 12h6a2 2 0 0 1 0 4h-6m2 0a2 2 0 1 1 -2 2v-6",
        "M12 12v6a2 2 0 0 1 -4 0v-6m0 2a2 2 0 1 1 -2 -2h6",
        "M12 12h-6a2 2 0 0 1 0 -4h6m-2 0a2 2 0 1 1 2 -2v6",
      ]),
      outlined("teams", "Microsoft Teams", [
        "M3 7h10v10h-10l0 -10",
        "M6 10h4",
        "M8 10v4",
        "M8.104 17c.47 2.274 2.483 4 4.896 4a5 5 0 0 0 5 -5v-7h-5",
        "M18 18a4 4 0 0 0 4 -4v-5h-4",
        "M13.003 8.83a3 3 0 1 0 -1.833 -1.833",
        "M15.83 8.36a2.5 2.5 0 1 0 .594 -4.117",
      ]),
      filled("discord", siDiscord),
      filled("telegram", siTelegram),
      filled("whatsapp", siWhatsapp),
      filled("gmail", siGmail),
      filled("google-drive", siGoogledrive),
      filled("google-calendar", siGooglecalendar),
      filled("notion", siNotion),
      filled("obsidian", siObsidian),
      filled("confluence", siConfluence),
      filled("jira", siJira),
      filled("linear", siLinear),
      filled("asana", siAsana),
      filled("trello", siTrello),
      outlined("linkedin", "LinkedIn", [
        "M8 11v5",
        "M8 8v.01",
        "M12 16v-5",
        "M16 16v-3a2 2 0 1 0 -4 0",
        "M3 7a4 4 0 0 1 4 -4h10a4 4 0 0 1 4 4v10a4 4 0 0 1 -4 4h-10a4 4 0 0 1 -4 -4l0 -10",
      ]),
    ],
  },
  {
    title: "Business and design logos",
    items: [
      filled("stripe", siStripe),
      filled("paypal", siPaypal),
      filled("shopify", siShopify),
      filled("hubspot", siHubspot),
      filled("zendesk", siZendesk),
      filled("airtable", siAirtable),
      filled("figma", siFigma),
      filled("blender", siBlender),
      filled("unity", siUnity),
      filled("godot", siGodotengine),
    ],
  },
  {
    title: "Web, AI, and home logos",
    items: [
      filled("chrome", siGooglechrome),
      filled("firefox", siFirefoxbrowser),
      filled("brave", siBrave),
      filled("perplexity", siPerplexity),
      filled("wikipedia", siWikipedia),
      outlined("openai", "OpenAI", [
        "M11.217 19.384a3.501 3.501 0 0 0 6.783 -1.217v-5.167l-6 -3.35",
        "M5.214 15.014a3.501 3.501 0 0 0 4.446 5.266l4.34 -2.534v-6.946",
        "M6 7.63c-1.391 -.236 -2.787 .395 -3.534 1.689a3.474 3.474 0 0 0 1.271 4.745l4.263 2.514l6 -3.348",
        "M12.783 4.616a3.501 3.501 0 0 0 -6.783 1.217v5.067l6 3.45",
        "M18.786 8.986a3.501 3.501 0 0 0 -4.446 -5.266l-4.34 2.534v6.946",
        "M18 16.302c1.391 .236 2.787 -.395 3.534 -1.689a3.474 3.474 0 0 0 -1.271 -4.745l-4.308 -2.514l-5.955 3.42",
      ]),
      filled("claude", siClaude),
      filled("anthropic", siAnthropic),
      filled("gemini", siGooglegemini),
      filled("huggingface", siHuggingface),
      filled("ollama", siOllama),
      filled("home-assistant", siHomeassistant),
    ],
  },
];
