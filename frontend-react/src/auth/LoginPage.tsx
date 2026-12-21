import { useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { Logo } from "@/components/Logo";
import { toast } from "sonner";
import { Button, buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { useAuth } from "./AuthProvider";

interface ProvidersResponse {
  oidcEnabled?: boolean;
}

function errorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string; message?: string };
      return parsed.error ?? parsed.message ?? fallback;
    } catch {
      return err.body || fallback;
    }
  }
  return fallback;
}

export function LoginPage() {
  const { t } = useT();
  const { login } = useAuth();
  const [identifier, setIdentifier] = useState("");
  const [password, setPassword] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const { data: providers } = useQuery<ProvidersResponse>({
    queryKey: ["auth", "providers"],
    queryFn: () => api.get<ProvidersResponse>("/api/auth/providers"),
    retry: false,
  });

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      await login(identifier, password);
    } catch (err) {
      toast.error(errorMessage(err, t("common.sign.in")));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen items-center justify-center px-4">
      <Card className="w-full max-w-sm">
        <CardHeader className="items-center text-center">
          <div className="flex w-full items-center justify-center">
            <Logo className="h-9 w-[4.5rem]" />
          </div>
          <CardTitle>{t("common.sign.in")}</CardTitle>
          <CardDescription>{t("common.sign.in.to.continue")}</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={onSubmit} className="grid gap-4">
            <div className="grid gap-2">
              <Label htmlFor="login-identifier">{t("common.username.or.email")}</Label>
              <Input
                id="login-identifier"
                autoComplete="username"
                value={identifier}
                onChange={(e) => setIdentifier(e.target.value)}
                required
              />
            </div>
            <div className="grid gap-2">
              <Label htmlFor="login-password">{t("common.password")}</Label>
              <Input
                id="login-password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
              />
            </div>
            <Button type="submit" disabled={submitting}>
              {t("common.sign.in")}
            </Button>
            {providers?.oidcEnabled ? (
              <a
                href="/auth/login"
                className={buttonVariants({ variant: "outline", className: "w-full gap-2" })}
              >
                <KeyRound className="h-4 w-4" aria-hidden="true" />
                {t("common.sign.in.with.sso")}
              </a>
            ) : null}
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
