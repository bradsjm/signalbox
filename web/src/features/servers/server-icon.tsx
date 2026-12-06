import {
  BookOpen,
  Bot,
  Brain,
  Calendar,
  ChartBar,
  Cloud,
  Code,
  Cpu,
  Database,
  FileText,
  Folder,
  GitBranch,
  Globe,
  Image,
  KeyRound,
  Mail,
  MessageSquare,
  Package,
  Search,
  Server,
  Shield,
  Terminal,
  Wrench,
  Zap,
} from "lucide-react";
import type { ComponentType, SVGProps } from "react";

/** Icon components of the server icon picker, by the stored icon name. The list has 24 entries. */
export const SERVER_ICONS: Record<string, ComponentType<SVGProps<SVGSVGElement>>> = {
  server: Server,
  database: Database,
  globe: Globe,
  cloud: Cloud,
  terminal: Terminal,
  code: Code,
  "file-text": FileText,
  folder: Folder,
  search: Search,
  mail: Mail,
  "message-square": MessageSquare,
  calendar: Calendar,
  bot: Bot,
  brain: Brain,
  cpu: Cpu,
  "git-branch": GitBranch,
  shield: Shield,
  "key-round": KeyRound,
  "chart-bar": ChartBar,
  wrench: Wrench,
  zap: Zap,
  package: Package,
  image: Image,
  "book-open": BookOpen,
};

/** Props of `ServerIcon`. */
type ServerIconProps = {
  /** Stored icon name; an unknown or empty name shows the default icon. */
  name: string;
  /** Tailwind classes for the icon size; defaults to `size-4`. */
  className?: string;
};

/** Decorative icon of a server; an unknown or empty name shows the default server icon. */
export function ServerIcon({ name, className }: ServerIconProps) {
  /** Component for the stored name, or the default. */
  const Icon = SERVER_ICONS[name] ?? Server;
  return <Icon className={className ?? "size-4"} aria-hidden="true" />;
}
