import { useCallback, useEffect, useState } from "react";
import {
  Activity,
  KeyRound,
  Lock,
  LogOut,
  Plus,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  UserCheck,
  UserCog,
  UserX,
  Users,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { dateTime, relativeTime } from "../lib/format";
import type { Role, SecurityOverview, SessionInfo, User } from "../lib/types";
import {
  Badge,
  Button,
  EmptyState,
  ErrorBanner,
  Field,
  IconButton,
  Modal,
  PageHeader,
  Panel,
  Select,
  Spinner,
  StatusBadge,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

export default function Security() {
  const { user, refresh } = useAuth();
  const isAdmin = user?.role === "admin";

  const [overview, setOverview] = useState<SecurityOverview | null>(null);
  const [sessions, setSessions] = useState<SessionInfo[]>([]);
  const [users, setUsers] = useState<User[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [passwordOpen, setPasswordOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<User | null>(null);
  const [resetTarget, setResetTarget] = useState<User | null>(null);

  const load = useCallback(async () => {
    try {
      const [ov, sessionList] = await Promise.all([
        api.get<SecurityOverview>("/api/v1/security/overview"),
        api.get<SessionInfo[]>("/api/v1/auth/sessions"),
      ]);
      setOverview({ ...ov, warnings: ov.warnings ?? [] });
      setSessions(sessionList ?? []);
      if (isAdmin) {
        const list = await api.get<User[]>("/api/v1/users");
        setUsers(list ?? []);
      }
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [isAdmin]);

  useEffect(() => {
    void load();
  }, [load]);

  const revoke = async (session: SessionInfo) => {
    try {
      await api.del(`/api/v1/auth/sessions/${session.id}`);
      setNotice(session.current ? "Session revoked. Signing out." : "Session revoked.");
      await load();
      if (session.current) await refresh();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const updateUser = async (target: User, patch: { displayName?: string; role?: Role; disabled?: boolean }) => {
    try {
      await api.patch(`/api/v1/users/${target.id}`, patch);
      setNotice(`${target.username} updated.`);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Security"
        description="Authentication, sessions, firewall and SSH posture. All privileged changes are audited."
        actions={
          <div className="flex items-center gap-2">
            <Button icon={<KeyRound className="h-4 w-4" />} onClick={() => setPasswordOpen(true)}>
              Change password
            </Button>
            <IconButton label="Refresh security state" onClick={() => void load()}>
              <RefreshCw className="h-4 w-4" />
            </IconButton>
          </div>
        }
      />

      <ErrorBanner error={error} onDismiss={() => setError("")} />
      {notice && (
        <div className="mb-4 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-200">
          {notice}
        </div>
      )}

      {loading ? (
        <Spinner label="Reading security posture" />
      ) : (
        <div className="space-y-4">
          {overview && overview.warnings.length > 0 && (
            <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3">
              <p className="flex items-center gap-2 text-sm font-semibold text-amber-100">
                <ShieldAlert className="h-4 w-4" /> {overview.warnings.length} security recommendation
                {overview.warnings.length === 1 ? "" : "s"}
              </p>
              <ul className="mt-2 list-inside list-disc space-y-1 text-xs leading-relaxed text-amber-200/85">
                {overview.warnings.map((warning) => (
                  <li key={warning}>{warning}</li>
                ))}
              </ul>
            </div>
          )}

          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <SecurityCard
              icon={<Lock className="h-4 w-4" />}
              label="TLS"
              value={overview?.tls ? "HTTPS" : "HTTP"}
              tone={overview?.tls ? "good" : "warn"}
              detail={overview?.tls ? "Session is encrypted" : "Use Caddy for remote access"}
            />
            <SecurityCard
              icon={<ShieldCheck className="h-4 w-4" />}
              label="Firewall"
              value={overview?.firewall.available ? (overview.firewall.enabled ? "active" : "inactive") : "unknown"}
              tone={overview?.firewall.enabled ? "good" : "warn"}
              detail={overview?.firewall.summary || `${overview?.firewall.rules ?? 0} rules`}
            />
            <SecurityCard
              icon={<Users className="h-4 w-4" />}
              label="Active users"
              value={String(overview?.activeUsers ?? 0)}
              tone="info"
              detail={`${overview?.activeSessions ?? 0} session(s)`}
            />
            <SecurityCard
              icon={<Activity className="h-4 w-4" />}
              label="Failed logins"
              value={String(overview?.failedLogins24h ?? 0)}
              tone={(overview?.failedLogins24h ?? 0) > 0 ? "warn" : "good"}
              detail="last 24 hours"
            />
          </div>

          <div className="grid gap-4 xl:grid-cols-3">
            <Panel className="xl:col-span-2" title="Sessions" description="Sessions are bound to your account and expire automatically." bodyClassName="p-0">
              {sessions.length === 0 ? (
                <EmptyState icon={<UserCog className="h-5 w-5" />} title="No active sessions" />
              ) : (
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Created</th>
                        <th>Last seen</th>
                        <th>Expires</th>
                        <th>Source</th>
                        <th className="text-right">Action</th>
                      </tr>
                    </thead>
                    <tbody>
                      {sessions.map((session) => (
                        <tr key={session.id}>
                          <td className="whitespace-nowrap text-xs text-slate-300">
                            {dateTime(session.createdAt)}
                            {session.current && (
                              <span className="ml-2">
                                <Badge tone="info">current</Badge>
                              </span>
                            )}
                          </td>
                          <td className="whitespace-nowrap text-xs text-slate-400">{relativeTime(session.lastSeen)}</td>
                          <td className="whitespace-nowrap text-xs text-slate-400">{dateTime(session.expiresAt)}</td>
                          <td>
                            <p className="mono text-[11px] text-slate-300">{session.ip || "—"}</p>
                            <p className="max-w-[240px] truncate text-[10px] text-slate-500">{session.userAgent || "unknown client"}</p>
                          </td>
                          <td>
                            <div className="flex justify-end">
                              <IconButton label="Revoke session" className="text-rose-300" onClick={() => void revoke(session)}>
                                <LogOut className="h-3.5 w-3.5" />
                              </IconButton>
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Panel>

            <Panel title="Host security" description="Reported by nftables and sshd.">
              <dl className="space-y-3 text-sm">
                <Row label="Signed in as" value={overview?.user || "—"} />
                <Row label="Role" value={overview?.role || "—"} />
                <Row label="Session expires" value={overview ? relativeTime(overview.sessionExpiresAt) : "—"} />
                <Row label="Privileged helper" value={overview?.helperAvailable ? "available" : "unavailable"} />
                <Row label="Firewall rules" value={String(overview?.firewall.rules ?? 0)} />
                <Row label="nft tables" value={String(overview?.firewall.tables ?? 0)} />
                <Row label="SSH installed" value={overview?.ssh.installed ? "yes" : "no"} />
                <Row label="SSH password auth" value={overview?.ssh.passwordAuth ? "enabled" : "disabled"} />
                <Row label="SSH root login" value={overview?.ssh.permitRootLogin ? "permitted" : "denied"} />
                {overview?.ssh.port ? <Row label="SSH port" value={String(overview.ssh.port)} /> : null}
              </dl>
            </Panel>
          </div>

          {isAdmin && (
            <Panel
              title="Dashboard accounts"
              description="Roles: administrator (full control), operator (runtime operations), viewer (read-only)."
              actions={
                <Button variant="primary" icon={<Plus className="h-4 w-4" />} onClick={() => setCreateOpen(true)}>
                  Add user
                </Button>
              }
              bodyClassName="p-0"
            >
              {users.length === 0 ? (
                <EmptyState icon={<Users className="h-5 w-5" />} title="No users" />
              ) : (
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>User</th>
                        <th>Role</th>
                        <th>Status</th>
                        <th>Last login</th>
                        <th>Created</th>
                        <th className="text-right">Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {users.map((account) => (
                        <tr key={account.id}>
                          <td>
                            <p className="text-sm text-slate-200">{account.displayName || account.username}</p>
                            <p className="mono text-[10px] text-slate-500">@{account.username}</p>
                          </td>
                          <td>
                            <Select
                              className="w-auto py-1 text-xs"
                              value={account.role}
                              disabled={account.id === user?.id}
                              onChange={(e) => void updateUser(account, { role: e.target.value as Role })}
                            >
                              <option value="admin">admin</option>
                              <option value="operator">operator</option>
                              <option value="viewer">viewer</option>
                            </Select>
                          </td>
                          <td>
                            <StatusBadge status={account.disabled ? "disabled" : "active"} />
                          </td>
                          <td className="text-xs text-slate-400">{account.lastLoginAt ? relativeTime(account.lastLoginAt) : "never"}</td>
                          <td className="text-xs text-slate-400">{dateTime(account.createdAt)}</td>
                          <td>
                            <div className="flex items-center justify-end gap-1.5">
                              <IconButton label="Reset password" onClick={() => setResetTarget(account)}>
                                <KeyRound className="h-3.5 w-3.5" />
                              </IconButton>
                              <IconButton
                                label={account.disabled ? "Enable account" : "Disable account"}
                                disabled={account.id === user?.id}
                                onClick={() => void updateUser(account, { disabled: !account.disabled })}
                              >
                                {account.disabled ? <UserCheck className="h-3.5 w-3.5" /> : <UserX className="h-3.5 w-3.5" />}
                              </IconButton>
                              <IconButton
                                label="Delete user"
                                className="text-rose-300"
                                disabled={account.id === user?.id}
                                onClick={() => setDeleteTarget(account)}
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </IconButton>
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Panel>
          )}
        </div>
      )}

      {passwordOpen && (
        <PasswordModal
          onClose={() => setPasswordOpen(false)}
          onSaved={() => {
            setPasswordOpen(false);
            setNotice("Password changed. Other sessions were revoked.");
          }}
        />
      )}

      {createOpen && (
        <CreateUserModal
          onClose={() => setCreateOpen(false)}
          onCreated={() => {
            setCreateOpen(false);
            setNotice("User created.");
            void load();
          }}
        />
      )}

      {resetTarget && (
        <ResetPasswordModal
          target={resetTarget}
          onClose={() => setResetTarget(null)}
          onSaved={() => {
            setResetTarget(null);
            setNotice(`Password reset for ${resetTarget.username}.`);
          }}
        />
      )}

      {deleteTarget && (
        <DeleteUserModal
          target={deleteTarget}
          onClose={() => setDeleteTarget(null)}
          onDeleted={() => {
            setDeleteTarget(null);
            setNotice("User deleted.");
            void load();
          }}
        />
      )}
    </div>
  );
}

function SecurityCard({
  icon,
  label,
  value,
  detail,
  tone,
}: {
  icon: React.ReactNode;
  label: string;
  value: string;
  detail: string;
  tone: "good" | "warn" | "bad" | "info";
}) {
  return (
    <div className="panel px-4 py-4">
      <div className="flex items-center justify-between">
        <span className="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-[0.12em] text-slate-400">
          <span className="text-ice-400">{icon}</span>
          {label}
        </span>
        <Badge tone={tone}>{tone === "good" ? "ok" : tone === "bad" ? "risk" : tone === "warn" ? "review" : "info"}</Badge>
      </div>
      <p className="mt-2 text-xl font-semibold capitalize text-slate-50">{value}</p>
      <p className="mt-0.5 truncate text-xs text-slate-500">{detail}</p>
    </div>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <dt className="text-xs text-slate-400">{label}</dt>
      <dd className="min-w-0 break-all text-right text-slate-200">{value}</dd>
    </div>
  );
}

function PasswordModal({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (newPassword !== confirm) {
      setError("New passwords do not match.");
      return;
    }
    setError("");
    setBusy(true);
    try {
      await api.post("/api/v1/auth/password", { currentPassword, newPassword });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Change password"
      description="The password policy requires 12 or more characters and three character classes. Other sessions are revoked."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} disabled={!currentPassword || !newPassword} onClick={() => void submit()}>
            Change password
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <Field label="Current password">
          <TextInput type="password" value={currentPassword} onChange={(e) => setCurrentPassword(e.target.value)} autoComplete="current-password" autoFocus />
        </Field>
        <Field label="New password">
          <TextInput type="password" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} autoComplete="new-password" />
        </Field>
        <Field label="Confirm new password">
          <TextInput type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="new-password" />
        </Field>
      </div>
    </Modal>
  );
}

function CreateUserModal({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.post("/api/v1/users", { username: username.trim(), displayName: displayName.trim(), role, password });
      onCreated();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Add dashboard user"
      description="The new account can sign in immediately. Passwords are stored as Argon2id hashes."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} disabled={!username.trim() || !password} onClick={() => void submit()}>
            Create user
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Username">
            <TextInput value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" />
          </Field>
          <Field label="Display name">
            <TextInput value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
          </Field>
        </div>
        <Field label="Role">
          <Select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            <option value="viewer">Viewer — read only</option>
            <option value="operator">Operator — runtime operations</option>
            <option value="admin">Administrator — full control</option>
          </Select>
        </Field>
        <Field label="Initial password" hint="At least 12 characters; the user should change it after signing in.">
          <TextInput type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
        </Field>
      </div>
    </Modal>
  );
}

function ResetPasswordModal({
  target,
  onClose,
  onSaved,
}: {
  target: User;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.put(`/api/v1/users/${target.id}/password`, { password });
      onSaved();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={`Reset password for ${target.username}`}
      description="All sessions for this account are revoked."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} disabled={!password} icon={<KeyRound className="h-4 w-4" />} onClick={() => void submit()}>
            Reset password
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <Field label="New password">
        <TextInput type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" autoFocus />
      </Field>
    </Modal>
  );
}

function DeleteUserModal({
  target,
  onClose,
  onDeleted,
}: {
  target: User;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.del(`/api/v1/users/${target.id}`);
      onDeleted();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={`Delete ${target.username}`}
      description="The account and its sessions are removed. The last administrator cannot be deleted."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" loading={busy} disabled={confirm !== target.username} icon={<Trash2 className="h-4 w-4" />} onClick={() => void submit()}>
            Delete user
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <Field label={`Type ${target.username} to confirm`}>
        <TextInput className="mono" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoFocus />
      </Field>
    </Modal>
  );
}
