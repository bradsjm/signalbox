import {
  AppWindow,
  Bell,
  Blocks,
  BookOpen,
  Bot,
  Box,
  Braces,
  Brain,
  Briefcase,
  Bug,
  BuildingComplex,
  Calendar,
  Camera,
  ChartBar,
  ChartLine,
  Clock,
  Cloud,
  CloudSun,
  Code,
  Contact,
  Container,
  Cpu,
  CreditCard,
  Database,
  EighthNotes,
  FileText,
  FingerprintPattern,
  FlaskConical,
  Folder,
  Gamepad2,
  Gauge,
  GitBranch,
  GitPullRequest,
  Globe,
  GraduationCap,
  HardDrive,
  Hash,
  HeartPulse,
  House,
  Image,
  KeyRound,
  Landmark,
  Languages,
  Library,
  Lightbulb,
  Link,
  ListTodo,
  Lock,
  Mail,
  MapPin,
  MessageSquare,
  Mic,
  Microscope,
  Monitor,
  MousePointerClick,
  Network,
  NotebookPen,
  Package,
  Palette,
  PenTool,
  Phone,
  Plane,
  Plug,
  Puzzle,
  Rocket,
  Route,
  Rss,
  Scale,
  ScanText,
  Search,
  Server,
  Share2,
  Shield,
  ShipWheel,
  ShoppingCart,
  Siren,
  Smartphone,
  Sparkles,
  SquareKanban,
  Table,
  Telescope,
  Terminal,
  TrendingUp,
  Video,
  Warehouse,
  Workflow,
  Wrench,
  Zap,
} from "lucide-react";
import { useEffect, useState } from "react";
import { BRAND_ICON_GROUPS, type ServerIconEntry, type ServerIconGroup } from "./brand-icons";

/** Readable labels of the stored names that do not read well as plain words. */
const ICON_LABELS: Record<string, string> = {
  "lucide-server": "Server",
  "book-open": "Open book",
  "chart-bar": "Bar chart",
  "chart-line": "Line chart",
  "cloud-sun": "Cloud and sun",
  cpu: "CPU",
  "file-text": "Text file",
  "flask-conical": "Flask",
  "key-round": "Key",
  "list-todo": "To-do list",
  "message-square": "Message",
  "mouse-pointer-click": "Pointer click",
  "notebook-pen": "Notebook",
  rss: "RSS",
  "share-2": "Share",
  "square-kanban": "Kanban",
};

/** Returns the sentence-case label of a stored name, for example "Git branch". */
function iconLabel(name: string): string {
  /** Stored name with spaces for its dashes. */
  const words = name.replaceAll("-", " ");
  return ICON_LABELS[name] ?? words.charAt(0).toUpperCase() + words.slice(1);
}

/** Returns a section of Lucide icons from the stored names and their components. */
function group(title: string, icons: Record<string, ServerIconEntry["Icon"]>): ServerIconGroup {
  return {
    title,
    items: Object.entries(icons).map(([name, Icon]) => ({
      name,
      label: iconLabel(name),
      Icon,
    })),
  };
}

/**
 * Sections of the server icon picker: general icons by topic, then product logos. A stored name
 * must stay in the catalog, or its server shows the default icon.
 */
export const SERVER_ICON_GROUPS: ServerIconGroup[] = [
  group("Code and testing", {
    code: Code,
    terminal: Terminal,
    "git-branch": GitBranch,
    "git-pull-request": GitPullRequest,
    bug: Bug,
    "flask-conical": FlaskConical,
    braces: Braces,
    blocks: Blocks,
    package: Package,
    wrench: Wrench,
  }),
  group("Cloud and operations", {
    // The old wizard stored "server" even without an explicit selection.
    "lucide-server": Server,
    cloud: Cloud,
    cpu: Cpu,
    container: Container,
    "ship-wheel": ShipWheel,
    "hard-drive": HardDrive,
    network: Network,
    rocket: Rocket,
    gauge: Gauge,
    siren: Siren,
    workflow: Workflow,
  }),
  group("Data", {
    database: Database,
    "chart-bar": ChartBar,
    "chart-line": ChartLine,
    table: Table,
    warehouse: Warehouse,
    "share-2": Share2,
  }),
  group("Web and browser", {
    globe: Globe,
    search: Search,
    "app-window": AppWindow,
    "mouse-pointer-click": MousePointerClick,
    "scan-text": ScanText,
    telescope: Telescope,
    link: Link,
    rss: Rss,
  }),
  group("Files and knowledge", {
    "file-text": FileText,
    folder: Folder,
    "book-open": BookOpen,
    library: Library,
    "notebook-pen": NotebookPen,
    languages: Languages,
    "graduation-cap": GraduationCap,
  }),
  group("Communication and work", {
    mail: Mail,
    "message-square": MessageSquare,
    calendar: Calendar,
    hash: Hash,
    phone: Phone,
    video: Video,
    bell: Bell,
    "list-todo": ListTodo,
    "square-kanban": SquareKanban,
    clock: Clock,
    contact: Contact,
  }),
  group("Business and money", {
    briefcase: Briefcase,
    building: BuildingComplex,
    "credit-card": CreditCard,
    landmark: Landmark,
    "trending-up": TrendingUp,
    "shopping-cart": ShoppingCart,
    scale: Scale,
  }),
  group("AI and agents", {
    bot: Bot,
    brain: Brain,
    zap: Zap,
    sparkles: Sparkles,
    lightbulb: Lightbulb,
    route: Route,
  }),
  group("Design and media", {
    image: Image,
    palette: Palette,
    "pen-tool": PenTool,
    box: Box,
    gamepad: Gamepad2,
    camera: Camera,
    music: EighthNotes,
    mic: Mic,
  }),
  group("Devices and places", {
    house: House,
    smartphone: Smartphone,
    monitor: Monitor,
    "map-pin": MapPin,
    "cloud-sun": CloudSun,
    plane: Plane,
  }),
  group("Security and more", {
    shield: Shield,
    "key-round": KeyRound,
    lock: Lock,
    fingerprint: FingerprintPattern,
    plug: Plug,
    puzzle: Puzzle,
    "heart-pulse": HeartPulse,
    microscope: Microscope,
  }),
  ...BRAND_ICON_GROUPS,
];

/** Catalog entry of each stored icon name. */
const ENTRIES = new Map(
  SERVER_ICON_GROUPS.flatMap((section) => section.items.map((item) => [item.name, item])),
);

/** Returns the catalog entry of a stored icon name, or undefined for an unknown or empty name. */
export function findServerIcon(name: string): ServerIconEntry | undefined {
  return ENTRIES.get(name);
}

/** Props of `ServerIcon`. */
type ServerIconProps = {
  /** Stored icon override, if any. */
  name: string;
  /** Image advertised by the MCP server. */
  src?: string;
  /** Tailwind classes for the icon size; defaults to `size-4`. */
  className?: string;
};

/** Shows a custom icon first, then the MCP image, then the generic server glyph. */
export function ServerIcon({ name, src, className = "size-4" }: ServerIconProps) {
  /** Only an explicit catalog selection suppresses the server image. */
  const Icon = findServerIcon(name)?.Icon;
  if (Icon) return <Icon className={className} aria-hidden="true" />;
  if (src) return <McpIcon key={src} src={src} className={className} />;
  return <Server className={className} aria-hidden="true" />;
}

/** Loads an MCP image without credentials or redirects and keeps the glyph on failure. */
function McpIcon({ src, className }: { src: string; className: string }) {
  /** Inline images are ready immediately. Remote images use a local object URL. */
  const [image, setImage] = useState(src.startsWith("data:") ? src : "");
  useEffect(() => {
    if (src.startsWith("data:")) return;
    /** Cancel the request when the icon changes or leaves the screen. */
    const controller = new AbortController();
    /** Release the local URL alongside its image. */
    let url = "";
    void fetch(src, {
      credentials: "omit",
      redirect: "error",
      referrerPolicy: "no-referrer",
      signal: controller.signal,
    })
      .then(async (response) => {
        if (!response.ok) return;
        /** Only display a small image response. */
        const blob = await response.blob();
        if (controller.signal.aborted || !blob.type.startsWith("image/") || blob.size > 256 * 1024)
          return;
        url = URL.createObjectURL(blob);
        setImage(url);
      })
      .catch(() => {
        // Network errors leave the default glyph in place.
      });
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [src]);
  return image ? (
    <img src={image} alt="" className={className} onError={() => setImage("")} />
  ) : (
    <Server className={className} aria-hidden="true" />
  );
}
