import {
  createContext,
  useCallback,
  useContext,
  useMemo,
  type ReactNode,
} from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError, type MeResponse } from "@/lib/api";

interface AuthValue {
  /** null while the first /api/auth/me check is in flight. */
  me: MeResponse | null;
  loading: boolean;
  /** True when the session is missing/expired and auth is enabled. */
  needsLogin: boolean;
  login: (identifier: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();

  const meQuery = useQuery<MeResponse>({
    queryKey: ["auth", "me"],
    queryFn: () => api.get<MeResponse>("/api/auth/me"),
    retry: false,
    staleTime: 30_000,
  });

  const needsLogin =
    meQuery.isError &&
    meQuery.error instanceof ApiError &&
    meQuery.error.status === 401;

  const loginMutation = useMutation({
    mutationFn: async (input: { identifier: string; password: string }) =>
      api.post("/api/auth/login", input),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["auth", "me"] }),
  });

  const logoutMutation = useMutation({
    mutationFn: async () => api.post("/api/auth/logout"),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["auth", "me"] }),
  });

  const login = useCallback(
    async (identifier: string, password: string) => {
      await loginMutation.mutateAsync({ identifier, password });
    },
    [loginMutation],
  );
  const logout = useCallback(async () => {
    await logoutMutation.mutateAsync();
  }, [logoutMutation]);

  const value = useMemo<AuthValue>(
    () => ({
      me: meQuery.data ?? null,
      loading: meQuery.isPending,
      needsLogin,
      login,
      logout,
    }),
    [meQuery.data, meQuery.isPending, needsLogin, login, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used within AuthProvider");
  return ctx;
}
