import { Monitor, Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { type SchemeChoice, setScheme, useColorScheme } from "@/lib/theme";

/** Top-bar menu with the three color scheme choices; System shows the current scheme. */
export function ThemeMenu() {
  /** Stored choice, system scheme, and the scheme that the page renders. */
  const { choice, system, rendered } = useColorScheme();
  /** Icon of the trigger: the rendered scheme, so the button shows what the user sees. */
  const Icon = rendered === "dark" ? Moon : Sun;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label="Color scheme">
          <Icon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuRadioGroup
          value={choice}
          onValueChange={(value) => setScheme(value as SchemeChoice)}
        >
          <DropdownMenuRadioItem value="system">
            <Monitor />
            System ({system})
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="light">
            <Sun />
            Light
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="dark">
            <Moon />
            Dark
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
