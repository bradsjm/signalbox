"use client"

import { useColorScheme } from "@/lib/theme"
import { Toaster as Sonner, toast, type ToasterProps } from "sonner"
import {
  CircleCheckIcon,
  CircleXIcon,
  InfoIcon,
  LoaderIcon,
  TriangleAlertIcon,
  XIcon,
} from "lucide-react"

/** Sonner's own error toast, which closes after the default duration. */
const closingError = toast.error

/**
 * Error toast that stays open until the admin closes it with its close button, so an error is
 * never gone before the admin reads it. The app imports `toast` from "sonner" directly, so this
 * one override covers every `toast.error` call; other toast types keep the default duration.
 */
toast.error = (message, data) =>
  closingError(message, { duration: Infinity, closeButton: true, ...data })

const Toaster = ({ ...props }: ToasterProps) => {
  const { rendered: theme } = useColorScheme()

  return (
    <Sonner
      theme={theme}
      className="toaster group"
      icons={{
        success: (
          <CircleCheckIcon className="size-4 text-success" />
        ),
        info: (
          <InfoIcon className="size-4 text-link" />
        ),
        warning: (
          <TriangleAlertIcon className="size-4 text-warning" />
        ),
        error: (
          <CircleXIcon className="size-4 text-destructive" />
        ),
        loading: (
          <LoaderIcon className="size-4 text-selection motion-safe:animate-spin" />
        ),
        close: <XIcon className="size-3.5" />,
      }}
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
          "--border-radius": "var(--radius-md)",
        } as React.CSSProperties
      }
      toastOptions={{
        /** Accessible name of the close button of an error toast. */
        closeButtonAriaLabel: "Close notification",
        classNames: {
          /**
           * A toast past the visible count is hidden from the keyboard too, so Tab never lands on
           * a toast or a close button that the admin cannot see.
           */
          toast: "cn-toast shadow-pop! font-sans! text-sm! data-[visible=false]:invisible",
          /**
           * Ghost icon button at the end of the toast, level with the first text line, in place of
           * Sonner's round badge on the corner. The `!` marks beat Sonner's own selectors. While its
           * toast sits collapsed behind the front toast, the button is invisible, so Tab skips it;
           * hover or Alt+T expands the stack and shows it.
           */
          closeButton:
            "[[data-expanded=false][data-front=false]_&]:invisible static! order-last -my-1 -me-1 size-6! shrink-0 self-start transform-none! rounded-xs! border-0! bg-transparent! text-ink-2! outline-none transition-[color,background-color,box-shadow]! duration-150! ease-[cubic-bezier(0.2,0.8,0.2,1)]! hover:bg-muted! hover:text-foreground! focus-visible:ring-3! focus-visible:ring-ring",
        },
      }}
      {...props}
    />
  )
}

export { Toaster }
