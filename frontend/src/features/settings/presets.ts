

export const OIDC_PRESETS: Record<string, { issuerPlaceholder: string; scopes: string; groupsClaim: string; hint: string }> = {
  custom: {
    issuerPlaceholder: "https://idp.example.com",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: "Any OpenID Connect provider using discovery (.well-known/openid-configuration).",
  },
  keycloak: {
    issuerPlaceholder: "https://keycloak.example.com/realms/<realm>",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: "Keycloak: use a confidential client, register <scheme>://<host>/auth/callback as a Valid Redirect URI, and add a groups claim mapper (ID token and/or userinfo; disable Full group path for top-level groups).",
  },
  authentik: {
    issuerPlaceholder: "https://authentik.example.com/application/o/<app-slug>/",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: 'Authentik: create an OAuth2/OpenID application, set the redirect URI to <scheme>://<host>/auth/callback, and add a Groups property-mapping claim named "groups".',
  },
  dex: {
    issuerPlaceholder: "https://dex.example.com",
    scopes: "openid, profile, email, groups",
    groupsClaim: "groups",
    hint: "Dex: request the groups scope; static/password and connector groups arrive in the groups claim.",
  },
  zitadel: {
    issuerPlaceholder: "https://<instance>.zitadel.cloud",
    scopes: "openid, profile, email",
    groupsClaim: "groups",
    hint: "Zitadel: use a Web application in your project and grant project roles; ensure the groups/custom claims are included in the ID token or userinfo.",
  },
  google: {
    issuerPlaceholder: "https://accounts.google.com",
    scopes: "openid, profile, email",
    groupsClaim: "",
    hint: "Google issues no groups claim in basic tokens — map groups via a custom claim or keep Google users on the default group.",
  },
};

export const TABS = [
  { id: "server", labelKey: "common.server.logging" },
  { id: "auth", labelKey: "common.authentication.roles" },
  { id: "sessions", labelKey: "settings.user.sessions" },
  { id: "networks", labelKey: "networks.title" },
  { id: "oidc", labelKey: "settings.oidc.provider.sso" },
  { id: "ldap", labelKey: "settings.ldap.directory" },
  { id: "users", labelKey: "common.users.groups" },
  { id: "repositories", labelKey: "settings.repositories" },
  { id: "drydocks", labelKey: "common.drydocks" },
  { id: "apps", labelKey: "common.apps" },
  { id: "updates", labelKey: "settings.updates" },
  { id: "pluto", labelKey: "settings.pluto" },
  { id: "trivy", labelKey: "settings.trivy" },
  { id: "barrelmen", labelKey: "settings.barrelmen" },
  { id: "autoscaler", labelKey: "settings.node.autoscaler", experimental: true },
] as const;

export type TabId = (typeof TABS)[number]["id"];
export type TabDef = (typeof TABS)[number];

/** Experimental settings tabs always sort last (stable sort). */

export function isExperimentalTab(tb: TabDef): boolean {
  return "experimental" in tb && tb.experimental === true;
}

export function presetLabel(k: string, t: (key: string) => string): string {
  switch (k) {
    case "custom":
      return t("settings.custom.oidc.provider");
    case "keycloak":
      return "Keycloak";
    case "authentik":
      return "Authentik";
    case "dex":
      return "Dex";
    case "zitadel":
      return "Zitadel";
    case "google":
      return "Google";
    default:
      return k;
  }
}
