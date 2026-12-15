import { useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Camera } from "lucide-react";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/auth/AuthProvider";
import { Avatar } from "@/components/Avatar";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";

const MAX_AVATAR_BYTES = 512 * 1024;

/**
 * Read-only profile summary (legacy openProfileModal parity):
 * identity fields as label/value rows, with the user's avatar
 * (changeable/removable) at the top.
 */
export function ProfileDialog({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useT();
  const { me } = useAuth();
  const queryClient = useQueryClient();
  const fileRef = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const displayName = me?.displayName || me?.username || "";

  const invalidateMe = () =>
    void queryClient.invalidateQueries({ queryKey: ["auth", "me"] });

  const uploadMutation = useMutation({
    mutationFn: async (file: File) => {
      const formData = new FormData();
      formData.append("file", file);
      return api.postForm("/api/auth/me/avatar", formData);
    },
    onSuccess: () => {
      toast.success(t("ui.avatar.updated"));
      invalidateMe();
    },
    onError: (err) => {
      toast.error(
        err instanceof ApiError ? err.body : t("ui.avatar.invalid"),
      );
    },
    onSettled: () => setBusy(false),
  });

  const deleteMutation = useMutation({
    mutationFn: async () => api.del("/api/auth/me/avatar"),
    onSuccess: () => {
      toast.success(t("ui.avatar.removed"));
      invalidateMe();
    },
    onError: (err) => {
      toast.error(err instanceof ApiError ? err.body : t("ui.avatar.removed"));
    },
    onSettled: () => setBusy(false),
  });

  const onPickFile = (file: File | undefined) => {
    if (!file) return;
    if (file.size > MAX_AVATAR_BYTES) {
      toast.error(t("ui.avatar.too.large"));
      return;
    }
    setBusy(true);
    uploadMutation.mutate(file);
  };

  const rows: [string, string][] = [
    [t("jobs.username"), me?.username || ""],
    [t("jobs.display.name"), me?.displayName || ""],
    [t("settings.first.name"), me?.firstName || ""],
    [t("settings.last.name"), me?.lastName || ""],
    [t("jobs.email"), me?.email || ""],
    [t("settings.job.title"), me?.title || ""],
    [t("settings.bio"), me?.bio || ""],
    [t("jobs.provider"), me?.provider || ""],
    [t("jobs.subject"), me?.subject || ""],
    [t("jobs.groups"), me?.groups?.length ? me.groups.join(", ") : ""],
    [t("ui.roles"), me?.roles?.length ? me.roles.join(", ") : ""],
    [t("jobs.permissions"), me?.permissions?.length ? me.permissions.join(", ") : ""],
  ];

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="flex max-h-[90vh] w-full flex-col sm:max-w-md">
        <DialogHeader className="shrink-0">
          <DialogTitle>
            {t("ui.profile")}
            {displayName ? (
              <span className="block text-xs font-normal text-muted-foreground">
                {displayName}
              </span>
            ) : null}
          </DialogTitle>
        </DialogHeader>

        <div className="min-h-0 flex-1 overflow-y-auto pr-1">
        <div className="flex flex-col items-center gap-3">
          <div className="group relative shrink-0">
            <Avatar me={me} className="h-20 w-20 text-2xl" />
            <button
              type="button"
              disabled={busy}
              onClick={() => fileRef.current?.click()}
              aria-label={t("ui.avatar.change")}
              title={t("ui.avatar.change")}
              className="absolute inset-0 flex items-center justify-center rounded-full bg-black/55 text-white opacity-0 transition-opacity group-hover:opacity-100 focus-visible:opacity-100"
            >
              <Camera className="h-6 w-6" />
            </button>
          </div>
          <div className="flex flex-wrap gap-2">
            {me?.avatarUrl ? (
              <Button
                variant="outline"
                size="sm"
                disabled={busy}
                onClick={() => {
                  setBusy(true);
                  deleteMutation.mutate();
                }}
              >
                {t("ui.avatar.remove")}
              </Button>
            ) : null}
            <input
              ref={fileRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="hidden"
              aria-hidden="true"
              tabIndex={-1}
              onChange={(e) => {
                onPickFile(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </div>
        </div>

        <dl className="mt-4 grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[140px_1fr]">
          {rows.map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="break-words">{value || "—"}</dd>
            </div>
          ))}
        </dl>
        </div>
        <DialogFooter className="shrink-0">
          <Button variant="outline" onClick={onClose}>
            {t("jobs.close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
