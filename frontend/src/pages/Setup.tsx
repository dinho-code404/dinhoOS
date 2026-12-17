import { useState, type FormEvent } from "react";
import { KeyRound } from "lucide-react";
import { AuthShell } from "../components/AuthShell";
import { Button, ErrorBanner, Field, TextInput } from "../components/ui";
import { errorMessage } from "../lib/api";
import { useAuth } from "../state/AuthContext";

const requirements = [
  "At least 12 characters",
  "Three of: lowercase, uppercase, digits, symbols",
  "Must not contain the username or a common weak phrase",
];

export default function Setup() {
  const { setup } = useAuth();
  const [setupToken, setSetupToken] = useState("");
  const [username, setUsername] = useState("admin");
  const [displayName, setDisplayName] = useState("Administrator");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError("");
    if (password !== confirm) {
      setError("Passwords do not match.");
      return;
    }
    setBusy(true);
    try {
      await setup(setupToken.trim(), username.trim(), displayName.trim(), password);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell
      title="Create administrator"
      subtitle="First-time setup creates the only DinhoOS dashboard account with full administrative rights."
      footer={<span>Read the setup token from the server console or /var/lib/dinhoos/setup-token.</span>}
    >
      <form onSubmit={submit} className="space-y-4">
        <ErrorBanner error={error} onDismiss={() => setError("")} />
        <Field label="Setup token" hint="One-time token shown in the dinhoos-core log on first boot.">
          <TextInput value={setupToken} onChange={(e) => setSetupToken(e.target.value)} required className="mono" autoFocus />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Username">
            <TextInput value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="username" required />
          </Field>
          <Field label="Display name">
            <TextInput value={displayName} onChange={(e) => setDisplayName(e.target.value)} required />
          </Field>
        </div>
        <Field label="Password" hint={requirements.join(" · ")}>
          <TextInput
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="new-password"
            required
          />
        </Field>
        <Field label="Confirm password">
          <TextInput
            type="password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
            autoComplete="new-password"
            required
          />
        </Field>
        <Button type="submit" variant="primary" className="w-full" loading={busy} icon={<KeyRound className="h-4 w-4" />}>
          Create account and sign in
        </Button>
      </form>
    </AuthShell>
  );
}
