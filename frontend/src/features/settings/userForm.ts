export interface UserForm {
  username: string;
  email: string;
  password: string;
  displayName: string;
  firstName: string;
  lastName: string;
  title: string;
  bio: string;
  disabled: boolean;
  groups: string[];
  domains: string[];
}

export function emptyUserForm(): UserForm {
  return {
    username: "",
    email: "",
    password: "",
    displayName: "",
    firstName: "",
    lastName: "",
    title: "",
    bio: "",
    disabled: false,
    groups: [],
    domains: [],
  };
}

/**
 * Settings → Users & Groups panel (legacy js/settings/users.js
 * parity): managed users, groups with permission grants, group
 * memberships and per-user API tokens. All changes apply
 * immediately (no Save button); identical queries are shared with
 * the Jobs user-info enrichment.
 */
