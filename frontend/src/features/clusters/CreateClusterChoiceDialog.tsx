import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Box, FolderInput } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useTheme } from "@/theme/ThemeProvider";
import { useT } from "@/i18n";
import { cn } from "@/lib/utils";

/**
 * Pre-create path chooser: create from scratch (drydock builds
 * fresh VMs) or create on existing nodes (bootstrap VMs you already
 * have). Picking one opens the create form with that mode preset;
 * the mode stays switchable in the form.
 *
 * The glowing terminal styling ("Wake up, operator...") is part of
 * the Phosphor theme only — under any other theme (Default
 * included) the chooser is a plain dialog with two standard buttons.
 */
export function CreateClusterChoiceDialog({
  open,
  onClose,
  onPick,
}: {
  open: boolean;
  onClose: () => void;
  onPick: (existing: boolean) => void;
}) {
  const { t } = useT();
  const { family } = useTheme();
  const phosphor = family === "phosphor";
  const pick = (existing: boolean) => {
    onClose();
    onPick(existing);
  };
  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent
        className={
          phosphor
            ? "overflow-hidden border-emerald-500/30 bg-neutral-950 sm:max-w-md"
            : "sm:max-w-md"
        }
      >
        <DialogHeader>
          <DialogTitle
            className={
              phosphor ? "font-mono tracking-widest text-emerald-400 uppercase" : undefined
            }
          >
            {t(phosphor ? "cluster.choice.title" : "cluster.choice.title.default")}
          </DialogTitle>
        </DialogHeader>
        <p
          className={
            phosphor
              ? "font-mono text-xs text-emerald-200/70"
              : "text-sm text-muted-foreground"
          }
        >
          {t("cluster.choice.hint")}
        </p>
        <div className="grid gap-3 pt-1">
          {phosphor ? (
            <>
              <button
                type="button"
                onClick={() => pick(false)}
                className={cn(
                  "group rounded-full bg-gradient-to-r from-red-800 via-red-600 to-red-500",
                  "px-6 py-3.5 text-left text-white shadow-[0_0_28px_rgba(220,38,38,0.45)]",
                  "transition duration-200 hover:scale-[1.02] hover:brightness-110 active:scale-[0.99]",
                )}
              >
                <span className="block font-mono text-base font-bold tracking-wide">
                  {t("cluster.choice.scratch")}
                </span>
                <span className="block text-xs text-white/80">
                  {t("cluster.choice.scratch.hint")}
                </span>
              </button>
              <button
                type="button"
                onClick={() => pick(true)}
                className={cn(
                  "group rounded-full bg-gradient-to-r from-blue-800 via-blue-600 to-blue-500",
                  "px-6 py-3.5 text-left text-white shadow-[0_0_28px_rgba(37,99,235,0.45)]",
                  "transition duration-200 hover:scale-[1.02] hover:brightness-110 active:scale-[0.99]",
                )}
              >
                <span className="block font-mono text-base font-bold tracking-wide">
                  {t("cluster.choice.existing")}
                </span>
                <span className="block text-xs text-white/85">
                  {t("cluster.choice.existing.hint")}
                </span>
              </button>
            </>
          ) : (
            <>
              <Button type="button" className="w-full justify-start" onClick={() => pick(false)}><Box />
                {t("cluster.choice.scratch")}
              </Button>
              <Button
                type="button"
                variant="outline"
                className="w-full justify-start"
                onClick={() => pick(true)}
              ><FolderInput />
                {t("cluster.choice.existing")}
              </Button>
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
