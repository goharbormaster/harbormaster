export interface JobRecord {
  id: string;
  cluster?: string;
  clusterId?: string;
  domain?: string;
  user?: string;
  provider?: string;
  subject?: string;
  groups?: string[];
  action?: string;
  appId?: string;
  appName?: string;
  state?: string;
  error?: string;
  startedAt?: string;
  finishedAt?: string;
  logs?: string[];
}

export interface JobsResponse {
  jobs?: JobRecord[];
  total?: number;
}

export interface DirectoryUser {
  id: string;
  username?: string;
  displayName?: string;
  email?: string;
  title?: string;
  firstName?: string;
  lastName?: string;
  provider?: string;
  disabled?: boolean;
  groups?: string[];
}

export interface DirectoryGroup {
  name: string;
  permissions?: string[];
}
