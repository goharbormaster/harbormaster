/** Pluto/Trivy binary status and download progress (Settings → Pluto/Trivy). */

export interface BinaryStatus {
  available?: boolean;
  version?: string;
  source?: string;
  path?: string;
}

export interface DownloadProgress {
  active?: boolean;
  downloaded?: number;
  total?: number;
}

/** Persisted-settings form shape (Settings API payload). */
export interface SettingsShape {
  server?: { addr?: string; logLevel?: string };
  storage?: { storeDSN?: string; jobsRetentionDays?: number | null };
  sessions?: {
    ttlMinutes?: number;
    redisURL?: string;
    redisKeyPrefix?: string;
    redisPingTimeoutSeconds?: number;
  };
  auth?: {
    tokenGroup?: string;
    defaultGroup?: string;
    groupMappings?: { external?: string; local?: string }[];
  };
  oidc?: {
    issuerURL?: string;
    clientID?: string;
    clientSecret?: string;
    redirectURL?: string;
    scopes?: string[];
    groupsClaim?: string;
    prompt?: string;
    usernameClaim?: string;
    requireMappedRole?: boolean;
  };
  ldap?: {
    url?: string;
    bindDN?: string;
    bindPassword?: string;
    baseDN?: string;
    userFilter?: string;
    usernameAttr?: string;
    emailAttr?: string;
    groupAttr?: string;
    groupBaseDN?: string;
    groupFilter?: string;
    groupNameAttr?: string;
    useStartTLS?: boolean;
    insecureSkipVerify?: boolean;
    requireMappedRole?: boolean;
  };
  repositories?: {
    helmRepositories?: { name: string; url: string }[];
    imageRegistryMirror?: string;
    defaultKubeVIPImage?: string;
  };
  updates?: { checkIntervalMinutes?: number };
  pluto?: { binPath?: string; allowDownload?: boolean };
  trivy?: { binPath?: string; allowDownload?: boolean };
  appRepositories?: { name?: string; source?: string; path?: string; branch?: string }[];
  nodeAutoscaler?: {
    enabled?: boolean;
    scaleDownEnabled?: boolean;
    pendingThresholdMinutes?: number;
    cooldownMinutes?: number;
    scaleUpUtilizationPercent?: number;
    scaleDownUtilizationPercent?: number;
  };
  metrics?: { enabled?: boolean; historyRetentionDays?: number };
  networks?: {
    autoCreateZones?: boolean;
    ptrRecords?: boolean;
    dnsAddr?: string;
    externalDnsToken?: string;
  };
  barrelmen?: {
    enabled?: boolean;
    configs?: Record<string, Record<string, string>>;
    rules?: BarrelmanRuleShape[];
    reminderIntervalMinutes?: number;
  };
  plugins?: Record<string, Record<string, string>>;
  localUser?: Record<string, unknown>;
}

/** One barrelman routing rule as edited in Settings → Barrelmen. */
export interface BarrelmanRuleShape {
  name?: string;
  events?: string[];
  actions?: string[];
  minSeverity?: string;
  clusters?: string[];
  domains?: string[];
  targets?: string[];
}

/** Installed barrelman plugin metadata. */
export interface BarrelmanInfo {
  name: string;
  os?: string;
  arch?: string;
  path?: string;
  sizeBytes?: number;
  description?: string;
  schema?: { key: string; label?: string; labels?: Record<string, string>; type?: string; required?: boolean; placeholder?: string; default?: string | number | boolean; options?: (string | { value?: string; label?: string })[] }[];
  builtin?: boolean;
}
