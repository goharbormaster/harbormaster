"use client"

import { useTheme } from "next-themes"
import { Toaster as Sonner, type ToasterProps } from "sonner"
import { CircleCheckIcon, InfoIcon, TriangleAlertIcon, OctagonXIcon, Loader2Icon } from "lucide-react"

const Toaster = ({ ...props }: ToasterProps) => {
  const { theme = "system" } = useTheme()

  return (
    <Sonner
      theme={theme as ToasterProps["theme"]}
      className="toaster group"
      closeButton
      richColors
      icons={{
        success: (
          <CircleCheckIcon className="size-4" />
        ),
        info: (
          <InfoIcon className="size-4" />
        ),
        warning: (
          <TriangleAlertIcon className="size-4" />
        ),
        error: (
          <OctagonXIcon className="size-4" />
        ),
        loading: (
          <Loader2Icon className="size-4 animate-spin" />
        ),
      }}
      style={
        {
          "--normal-bg": "var(--popover)",
          "--normal-text": "var(--popover-foreground)",
          "--normal-border": "var(--border)",
          // Type colors follow the app palette instead of Sonner's
          // light/dark presets (richColors reads these).
          "--success-bg": "color-mix(in oklch, var(--success) 12%, var(--popover))",
          "--success-border": "color-mix(in oklch, var(--success) 45%, var(--popover))",
          "--success-text": "var(--success)",
          "--info-bg": "color-mix(in oklch, var(--primary) 12%, var(--popover))",
          "--info-border": "color-mix(in oklch, var(--primary) 45%, var(--popover))",
          "--info-text": "var(--primary)",
          "--warning-bg": "color-mix(in oklch, var(--warn) 14%, var(--popover))",
          "--warning-border": "color-mix(in oklch, var(--warn) 45%, var(--popover))",
          "--warning-text": "var(--warn)",
          "--error-bg": "color-mix(in oklch, var(--danger) 12%, var(--popover))",
          "--error-border": "color-mix(in oklch, var(--danger) 45%, var(--popover))",
          "--error-text": "var(--danger)",
          "--border-radius": "var(--radius)",
          // Close button on the right: Sonner pins it to the start
          // (left) side for bottom-right toasts via these vars;
          // flip them so it sits half-outside the top-right corner.
          "--toast-close-button-start": "unset",
          "--toast-close-button-end": "0",
          "--toast-close-button-transform": "translate(35%, -35%)",
        } as React.CSSProperties
      }
      toastOptions={{
        classNames: {
          toast: "cn-toast",
        },
      }}
      {...props}
    />
  )
}

export { Toaster }
