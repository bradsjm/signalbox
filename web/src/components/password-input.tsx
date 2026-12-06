import { Eye, EyeOff } from "lucide-react";
import { type ComponentProps, useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

/** Password field with a button that shows or hides the typed text. */
export function PasswordInput(props: Omit<ComponentProps<typeof Input>, "type">) {
  /** True while the text is visible. */
  const [visible, setVisible] = useState(false);
  return (
    <div className="flex gap-1.5">
      <Input {...props} type={visible ? "text" : "password"} />
      <Button
        type="button"
        variant="outline"
        size="icon"
        aria-label="Show password"
        aria-pressed={visible}
        onClick={() => setVisible((value) => !value)}
      >
        {visible ? <EyeOff /> : <Eye />}
      </Button>
    </div>
  );
}
