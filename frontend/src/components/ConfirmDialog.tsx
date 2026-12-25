import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { useState } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { useT } from "@/i18n";
import { cn } from "@/lib/utils";

export interface ConfirmOptions {
  title: string;
  message: string;
  confirmText: string;
  variant?: "primary" | "warn" | "danger";
  onConfirm: () => void | Promise<void>;
  /** Optional checkbox rendered above the footer (e.g. deploy's
   * "force recreate existing VMs"). When set, onConfirmChecked
   * receives its state instead of onConfirm being called. */
  checkboxLabel?: string;
  onConfirmChecked?: (checked: boolean) => void | Promise<void>;
}

/**
 * Controlled confirm dialog (promise-free): render when options are
 * set, wire onConfirm to the action.
 */
export function ConfirmDialog({
  options,
  onCancel,
}: {
  options: ConfirmOptions | null;
  onCancel: () => void;
}) {
  const { t } = useT();
  const [checked, setChecked] = useState(false);
  // Each new confirm starts with the optional checkbox unchecked.
  const [checkedFor, setCheckedFor] = useState(options);
  if (options !== checkedFor) {
    setCheckedFor(options);
    setChecked(false);
  }
  const open = options !== null;
  return (
    <AlertDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onCancel();
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{options?.title}</AlertDialogTitle>
          <AlertDialogDescription>{options?.message}</AlertDialogDescription>
        </AlertDialogHeader>
        {options?.checkboxLabel ? (
          <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
            <Checkbox
              checked={checked}
              aria-label={options.checkboxLabel}
              onCheckedChange={(v) => setChecked(v === true)}
            />
            {options.checkboxLabel}
          </label>
        ) : null}
        <AlertDialogFooter>
          <AlertDialogCancel>{t("settings.cancel")}</AlertDialogCancel>
          <AlertDialogAction
            variant={options?.variant === "danger" ? "destructive" : undefined}
            className={cn(
              options?.variant === "warn" &&
                "bg-[color-mix(in_oklch,var(--warn)_18%,transparent)] text-[var(--warn)] hover:bg-[color-mix(in_oklch,var(--warn)_28%,transparent)]",
            )}
            onClick={() => {
              if (options?.onConfirmChecked) {
                void options.onConfirmChecked(checked);
              } else {
                void options?.onConfirm();
              }
            }}
          >
            {options?.confirmText}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
