import { useState } from "react";
import { Save, Play, X } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useAuth } from "@/auth/AuthProvider";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { readLocal, writeLocal } from "@/hooks/useLocalStorage";
import { useTheme } from "@/theme/ThemeProvider";
import { START_TUTORIAL_EVENT } from "@/features/tutorial/Tutorial";

const BUILTIN_FAMILIES = ["default", "phosphor", "neongrid", "neonsunset"];

const DEFAULT_VIEWS = [
  { id: "cluster", labelKey: "ui.cluster.management" },
  { id: "drydocks", labelKey: "common.drydocks" },
  { id: "barrelmen", labelKey: "barrelmen.title" },
  { id: "apps", labelKey: "common.apps" },
  { id: "jobs", labelKey: "jobs.jobs" },
  { id: "monitoring", labelKey: "monitoring.title" },
  { id: "settings", labelKey: "settings.settings" },
  { id: "about", labelKey: "common.about" },
] as const;

export const DEFAULT_VIEW_STORAGE_KEY = "hm_default_view";

interface ProfileForm {
  firstName: string;
  lastName: string;
  displayName: string;
  email: string;
  title: string;
  bio: string;
  showConsole: boolean;
}

/**
 * User settings dialog (legacy userSettingsModal parity): editable
 * profile fields (local/managed users only; OIDC/LDAP identities are
 * read-only with a note) plus personal preferences — theme family,
 * mode, language, default page — persisted to the shared localStorage
 * keys.
 */
export function UserSettingsDialog({
  open,
  onClose,
}: {
  open: boolean;
  onClose: () => void;
}) {
  const { t, lang, setLang, languages } = useT();
  const theme = useTheme();
  const { me } = useAuth();
  const queryClient = useQueryClient();
  const [defaultView, setDefaultView] = useState<string>("cluster");
  const [profile, setProfile] = useState<ProfileForm>({
    firstName: "",
    lastName: "",
    displayName: "",
    email: "",
    title: "",
    bio: "",
    showConsole: true,
  });
  const [saving, setSaving] = useState(false);

  const editable = me?.provider === "local" || me?.provider === "managed";

  const [prevSeed, setPrevSeed] = useState({ open, me });
  if (prevSeed.open !== open || prevSeed.me !== me) {
    setPrevSeed({ open, me });
    if (open) {
      const saved = readLocal(DEFAULT_VIEW_STORAGE_KEY);
      setDefaultView(
        saved && DEFAULT_VIEWS.some((v) => v.id === saved) ? saved : "cluster",
      );
      setProfile({
        firstName: me?.firstName || "",
        lastName: me?.lastName || "",
        displayName: me?.displayName || "",
        email: me?.email || "",
        title: me?.title || "",
        bio: me?.bio || "",
        // Server-stored for local/managed users; browser-local pref
        // for IdP/token identities (see App.tsx showConsole gate).
        showConsole:
          me?.provider === "local" || me?.provider === "managed"
            ? me.showConsole !== false
            : readLocal("hm_show_console") !== "0",
      });
    }
  }

  const families =
    theme.families.length > 0
      ? theme.families.map((f) => ({ id: f.id, label: f.id === "default" ? t("ui.default") : f.label, modes: f.modes }))
      : BUILTIN_FAMILIES.map((id) => ({
          id,
          label: id === "default" ? t("ui.default") : id,
          modes: ["dark", "light"],
        }));

  const activeFamily = families.find((f) => f.id === theme.family) ?? families[0];
  const modeOptions = activeFamily?.modes ?? ["dark", "light"];

  // Persists a full profile snapshot (shared by the Save button and
  // the immediate show-console toggle below).
  const persistProfile = async (next: ProfileForm) => {
    if (!me) return;
    if (me.provider === "managed") {
      await api.put("/api/auth/me", next);
    } else if (me.provider === "local") {
      // The env local user round-trips settings.localUser (secrets
      // stay server-side).
      const resp = await api.get<{ settings?: Record<string, unknown> }>("/api/settings");
      const settings: Record<string, unknown> = resp?.settings ?? { version: 1 };
      settings.localUser = next;
      await api.put("/api/settings", settings);
    } else {
      // IdP/token identities have no server profile: the console
      // preference is a browser-local pref.
      writeLocal("hm_show_console", next.showConsole ? "1" : "0");
    }
    void queryClient.invalidateQueries({ queryKey: ["auth", "me"] });
  };

  const saveProfile = async () => {
    if (!me) return;
    setSaving(true);
    try {
      await persistProfile(profile);
      toast.success(t("ui.profile.saved"));
    } catch {
      toast.error(t("ui.failed.to.save.profile"));
    } finally {
      setSaving(false);
    }
  };

  const toggleShowConsole = (checked: boolean) => {
    const next = { ...profile, showConsole: checked };
    setProfile(next);
    void persistProfile(next).catch(() => {
      toast.error(t("ui.failed.to.save.profile"));
    });
  };

  const profileField = (
    labelKey: string,
    field: keyof ProfileForm,
    inputProps?: React.InputHTMLAttributes<HTMLInputElement>,
  ) => (
    <div className="grid gap-1.5">
      <Label>{t(labelKey)}</Label>
      <Input
        value={String(profile[field])}
        disabled={!editable}
        aria-label={t(labelKey)}
        onChange={(e) => setProfile((p) => ({ ...p, [field]: e.target.value }))}
        {...inputProps}
      />
    </div>
  );

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[92vh] max-w-lg overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t("ui.user.settings")}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-5">
          <section>
            <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              {t("ui.profile")}
            </h3>
            <div className="grid gap-2 sm:grid-cols-2">
              {profileField("settings.first.name", "firstName", { autoComplete: "given-name" })}
              {profileField("settings.last.name", "lastName", { autoComplete: "family-name" })}
              {profileField("jobs.display.name", "displayName", { autoComplete: "nickname" })}
              {profileField("jobs.email", "email", { type: "email" })}
              {profileField("settings.job.title", "title")}
              <div className="grid gap-1.5">
                <Label>{t("settings.bio")}</Label>
                <Input
                  value={profile.bio}
                  maxLength={140}
                  disabled={!editable}
                  aria-label={t("settings.bio")}
                  onChange={(e) => setProfile((p) => ({ ...p, bio: e.target.value }))}
                />
              </div>
            </div>
            {editable ? (
              <div className="mt-3 flex justify-end">
                <Button onClick={() => void saveProfile()} disabled={saving}><Save />
                  {t("ui.save.profile")}
                </Button>
              </div>
            ) : (
              <p className="mt-2 text-xs text-muted-foreground">
                {t("ui.profile.fields.are.managed.by.your")}
              </p>
            )}
          </section>

          <section>
            <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
              {t("ui.preferences")}
            </h3>
            <div className="grid gap-3">
              <div className="grid gap-1.5">
                <Label>{t("ui.theme")}</Label>
                <Select
                  value={theme.family}
                  items={families.map((f) => ({ value: f.id, label: f.label }))}
                  onValueChange={(v) => {
                    if (v) theme.setTheme(`${v}-${theme.mode}`);
                  }}
                >
                  <SelectTrigger className="w-full" aria-label={t("ui.theme")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {families.map((f) => (
                      <SelectItem key={f.id} value={f.id}>
                        {f.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("ui.mode")}</Label>
                <Select
                  value={theme.mode}
                  items={modeOptions.map((m) => ({ value: m, label: m === "dark" ? t("ui.mode.dark") : t("ui.mode.light") }))}
                  onValueChange={(v) => {
                    if (v) theme.setTheme(`${theme.family}-${v}`);
                  }}
                >
                  <SelectTrigger className="w-full" aria-label={t("ui.mode")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {modeOptions.map((m) => (
                      <SelectItem key={m} value={m}>
                        {m === "dark" ? t("ui.mode.dark") : t("ui.mode.light")}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("ui.language")}</Label>
                <Select
                  value={lang}
                  items={languages.map((l) => ({ value: l.code, label: l.label }))}
                  onValueChange={(v) => {
                    if (v) setLang(v);
                  }}
                >
                  <SelectTrigger className="w-full" aria-label={t("ui.language")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {languages.map((l) => (
                      <SelectItem key={l.code} value={l.code}>
                        {l.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label>{t("ui.default.page")}</Label>
                <Select
                  value={defaultView}
                  items={DEFAULT_VIEWS.map((v) => ({ value: v.id, label: t(v.labelKey) }))}
                  onValueChange={(v) => {
                    if (!v) return;
                    setDefaultView(v);
                    writeLocal(DEFAULT_VIEW_STORAGE_KEY, v);
                  }}
                >
                  <SelectTrigger className="w-full" aria-label={t("ui.default.page")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {DEFAULT_VIEWS.map((v) => (
                      <SelectItem key={v.id} value={v.id}>
                        {t(v.labelKey)}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <label className="flex cursor-pointer items-center gap-2.5 text-sm">
                  <Checkbox
                    checked={profile.showConsole}
                    aria-label={t("ui.show.console")}
                    onCheckedChange={(v) => toggleShowConsole(v === true)}
                  />
                  {t("ui.show.console")}
                </label>
                <p className="text-xs text-muted-foreground">{t("ui.show.console.hint")}</p>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("ui.preferences.are.stored.in.this.browser")}
              </p>
            </div>
          </section>
        </div>
        <DialogFooter>
          <Button
            variant="outline"
            className="mr-auto"
            onClick={() => {
              onClose();
              window.dispatchEvent(new CustomEvent(START_TUTORIAL_EVENT));
            }}
          ><Play />
            {t("tutorial.replay")}
          </Button>
          <Button variant="outline" onClick={onClose}><X />
            {t("jobs.close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
