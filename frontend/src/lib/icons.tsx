import {
  Boxes,
  Cloud,
  Container,
  Database,
  Radar,
  Film,
  FolderSync,
  GitBranch,
  Home,
  Images,
  MonitorCheck,
  Play,
  ShieldCheck,
  Zap,
  type LucideIcon,
} from "lucide-react";

const icons: Record<string, LucideIcon> = {
  cloud: Cloud,
  photos: Images,
  image: Images,
  film: Film,
  play: Play,
  dns: Radar,
  container: Container,
  home: Home,
  database: Database,
  bolt: Zap,
  vault: ShieldCheck,
  sync: FolderSync,
  git: GitBranch,
  monitor: MonitorCheck,
};

export function appIcon(name: string): LucideIcon {
  return icons[name] ?? Boxes;
}
