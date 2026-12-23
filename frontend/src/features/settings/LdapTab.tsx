import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { ToggleRow } from "./fields";
import type { SettingsShape } from "./types";

type LdapValue = NonNullable<SettingsShape["ldap"]>;

interface LdapField {
  key: keyof LdapValue;
  labelKey: string;
  hintKey: string;
  placeholder?: string;
  password?: boolean;
}

/** Text fields of the LDAP form, in display order. */
const LDAP_FIELDS: LdapField[] = [
  {
    key: "url",
    labelKey: "settings.server.url.s",
    hintKey: "settings.ldap.or.ldaps.comma.separate.multiples",
    placeholder: "ldaps://ldap.example.com:636",
  },
  {
    key: "baseDN",
    labelKey: "settings.base.dn.user.search",
    hintKey: "settings.base.dn.hint",
    placeholder: "dc=example,dc=com",
  },
  {
    key: "bindDN",
    labelKey: "settings.bind.dn.optional",
    hintKey: "settings.service.account.for.searches.empty.anonymous",
    placeholder: "cn=readonly,dc=example,dc=com",
  },
  {
    key: "bindPassword",
    labelKey: "settings.bind.password.write.only",
    hintKey: "settings.stored.in.settings.json.0600.never",
    password: true,
  },
  {
    key: "userFilter",
    labelKey: "settings.user.filter",
    hintKey: "settings.s.is.replaced.with.the.escaped",
    placeholder: "(|(uid=%s)(mail=%s)(sAMAccountName=%s))",
  },
  {
    key: "usernameAttr",
    labelKey: "settings.username.attribute",
    hintKey: "settings.username.attribute.hint",
    placeholder: "uid",
  },
  {
    key: "emailAttr",
    labelKey: "settings.email.attribute",
    hintKey: "settings.email.attribute.hint",
    placeholder: "mail",
  },
  {
    key: "groupAttr",
    labelKey: "settings.group.attribute.on.user",
    hintKey: "settings.group.dns.or.names.both.the",
    placeholder: "memberOf",
  },
  {
    key: "groupBaseDN",
    labelKey: "settings.group.search.base.dn.optional",
    hintKey: "settings.set.to.also.discover.groups.by",
    placeholder: "ou=groups,dc=example,dc=com",
  },
  {
    key: "groupFilter",
    labelKey: "settings.group.filter",
    hintKey: "settings.s.is.replaced.with.the.escaped.2",
    placeholder: "(member=%s)",
  },
  {
    key: "groupNameAttr",
    labelKey: "settings.group.name.attribute",
    hintKey: "settings.group.name.attribute.hint",
    placeholder: "cn",
  },
];

interface LdapToggle {
  key: keyof LdapValue;
  titleKey: string;
  subKey: string;
}

const LDAP_TOGGLES: LdapToggle[] = [
  {
    key: "useStartTLS",
    titleKey: "settings.use.starttls",
    subKey: "settings.upgrade.ldap.connections.to.tls.not",
  },
  {
    key: "insecureSkipVerify",
    titleKey: "settings.skip.tls.certificate.verification",
    subKey: "settings.lab.only.prefer.a.directory.certificate",
  },
  {
    key: "requireMappedRole",
    titleKey: "settings.require.a.mapped.role",
    subKey: "settings.deny.ldap.logins.whose.groups.map",
  },
];

/** Settings → LDAP: directory connection, user/group search and TLS options. */
export function LdapTab({
  value,
  onChange,
}: {
  value: LdapValue | undefined;
  onChange: (next: LdapValue) => void;
}) {
  const { t } = useT();
  const v = value ?? {};
  return (
    <div>
      <div className="grid items-start gap-3 sm:grid-cols-2">
        {LDAP_FIELDS.map((f) => (
          <Field key={f.key} label={t(f.labelKey)} hint={t(f.hintKey)}>
            <Input
              type={f.password ? "password" : "text"}
              autoComplete={f.password ? "new-password" : undefined}
              value={String(v[f.key] ?? "")}
              placeholder={
                f.password ? t("common.leave.redacted.value.to.keep.existing") : f.placeholder
              }
              aria-label={t(f.labelKey)}
              onChange={(e) => onChange({ ...v, [f.key]: e.target.value })}
            />
          </Field>
        ))}
      </div>
      <div className="grid items-start gap-3 sm:grid-cols-3">
        {LDAP_TOGGLES.map((tg) => (
          <ToggleRow
            key={tg.key}
            checked={Boolean(v[tg.key])}
            title={t(tg.titleKey)}
            sub={t(tg.subKey)}
            onCheckedChange={(checked) => onChange({ ...v, [tg.key]: checked })}
          />
        ))}
      </div>
    </div>
  );
}
