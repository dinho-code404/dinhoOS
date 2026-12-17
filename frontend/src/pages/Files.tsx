import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowUp,
  Download,
  File as FileIcon,
  FilePenLine,
  Folder,
  FolderPlus,
  Link2,
  RefreshCw,
  Save,
  Trash2,
  Upload,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { bytes, dateTime } from "../lib/format";
import type { FileEntry, FileListing, FileRoot } from "../lib/types";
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
  Spinner,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

function baseName(path: string): string {
  const parts = path.split("/").filter(Boolean);
  return parts[parts.length - 1] ?? path;
}

export default function Files() {
  const { user } = useAuth();
  const canWrite = user?.role === "admin" || user?.role === "operator";

  const [roots, setRoots] = useState<FileRoot[]>([]);
  const [listing, setListing] = useState<FileListing | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [path, setPath] = useState("");
  const [sort, setSort] = useState<"name" | "modified" | "size">("name");
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [renameTarget, setRenameTarget] = useState<FileEntry | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<FileEntry | null>(null);
  const [editorTarget, setEditorTarget] = useState<FileEntry | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(false);

  const loadRoots = useCallback(async () => {
    const list = await api.get<FileRoot[]>("/api/v1/files/roots");
    setRoots(list ?? []);
    return list ?? [];
  }, []);

  const load = useCallback(async (target?: string) => {
    try {
      const query = target ? `?path=${encodeURIComponent(target)}` : "";
      const res = await api.get<FileListing>(`/api/v1/files${query}`);
      setListing(res);
      setPath(res.path);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const list = await loadRoots();
        if (cancelled) return;
        await load(list[0]?.path);
      } catch (err) {
        if (!cancelled) {
          setError(errorMessage(err));
          setLoading(false);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [load, loadRoots]);

  const entries = useMemo(() => {
    const list = [...(listing?.entries ?? [])];
    list.sort((a, b) => {
      if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
      if (sort === "modified") return new Date(b.modified).getTime() - new Date(a.modified).getTime();
      if (sort === "size") return b.size - a.size;
      return a.name.localeCompare(b.name);
    });
    return list;
  }, [listing, sort]);

  const root = useMemo(() => roots.find((r) => path === r.path || path.startsWith(`${r.path}/`)), [roots, path]);

  const crumbs = useMemo(() => {
    if (!root || !path) return [];
    const suffix = path.slice(root.path.length).split("/").filter(Boolean);
    const out: Array<{ label: string; path: string }> = [{ label: root.label, path: root.path }];
    let current = root.path;
    for (const part of suffix) {
      current = `${current}/${part}`;
      out.push({ label: part, path: current });
    }
    return out;
  }, [path, root]);

  const upload = async (file: File) => {
    setUploading(true);
    setError("");
    try {
      const form = new FormData();
      form.append("file", file);
      form.append("path", path);
      await api.upload("/api/v1/files/upload", form);
      setNotice(`${file.name} uploaded.`);
      await load(path);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setUploading(false);
      if (fileInput.current) fileInput.current.value = "";
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Files"
        description="Browse and edit files inside the configured DinhoOS roots. Paths outside those roots are rejected."
        actions={
          <div className="flex items-center gap-2">
            <select
              value={sort}
              onChange={(e) => setSort(e.target.value as "name" | "modified" | "size")}
              className="input w-auto py-1.5 text-xs"
            >
              <option value="name">Sort by name</option>
              <option value="modified">Sort by modified</option>
              <option value="size">Sort by size</option>
            </select>
            <IconButton label="Refresh" onClick={() => void load(path)}>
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

      <div className="mb-4 flex flex-wrap items-center gap-2">
        {roots.map((item) => (
          <button
            key={item.path}
            onClick={() => void load(item.path)}
            className={`flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs transition ${
              root?.path === item.path
                ? "border-ice-500/40 bg-ice-500/15 text-ice-200"
                : "border-ink-600/70 bg-ink-800/50 text-slate-400 hover:text-slate-200"
            }`}
          >
            <Folder className="h-3 w-3" /> {item.label}
          </button>
        ))}
      </div>

      <Panel
        title={
          <nav className="flex flex-wrap items-center gap-1 text-xs">
            {crumbs.map((crumb, index) => (
              <span key={crumb.path} className="flex items-center gap-1">
                {index > 0 && <span className="text-slate-600">/</span>}
                <button
                  onClick={() => void load(crumb.path)}
                  className={`rounded px-1.5 py-0.5 hover:bg-ink-800 ${
                    index === crumbs.length - 1 ? "text-slate-100" : "text-slate-400 hover:text-slate-200"
                  }`}
                >
                  {crumb.label}
                </button>
              </span>
            ))}
          </nav>
        }
        description={path ? <span className="mono">{path}</span> : undefined}
        actions={
          <div className="flex items-center gap-1.5">
            {listing?.parent && (
              <IconButton label="Parent directory" onClick={() => void load(listing.parent)}>
                <ArrowUp className="h-4 w-4" />
              </IconButton>
            )}
            {canWrite && (
              <>
                <Button icon={<FolderPlus className="h-4 w-4" />} onClick={() => setMkdirOpen(true)}>
                  New folder
                </Button>
                <Button
                  icon={<Upload className="h-4 w-4" />}
                  loading={uploading}
                  onClick={() => fileInput.current?.click()}
                >
                  Upload
                </Button>
              </>
            )}
            <input
              ref={fileInput}
              type="file"
              className="hidden"
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) void upload(file);
              }}
            />
          </div>
        }
        bodyClassName="p-0"
      >
        {loading ? (
          <Spinner label="Reading directory" />
        ) : entries.length === 0 ? (
          <EmptyState
            icon={<Folder className="h-5 w-5" />}
            title="This directory is empty"
            description={canWrite ? "Upload a file or create a folder to get started." : "No entries to display."}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="table-base">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Size</th>
                  <th>Modified</th>
                  <th>Mode</th>
                  <th className="text-right">Actions</th>
                </tr>
              </thead>
              <tbody>
                {entries.map((entry) => (
                  <tr key={entry.path}>
                    <td>
                      <button
                        className="flex min-w-0 items-center gap-2 text-left"
                        onClick={() => (entry.isDir ? void load(entry.path) : entry.editable ? setEditorTarget(entry) : undefined)}
                        disabled={!entry.isDir && !entry.editable}
                      >
                        {entry.isDir ? (
                          <Folder className="h-4 w-4 shrink-0 text-ice-400" />
                        ) : entry.isSymlink ? (
                          <Link2 className="h-4 w-4 shrink-0 text-slate-500" />
                        ) : (
                          <FileIcon className="h-4 w-4 shrink-0 text-slate-500" />
                        )}
                        <span className="truncate text-slate-200">{entry.name}</span>
                        {entry.isSymlink && <Badge tone="warn">symlink</Badge>}
                      </button>
                    </td>
                    <td className="mono whitespace-nowrap text-xs text-slate-400">{entry.isDir ? "—" : bytes(entry.size)}</td>
                    <td className="whitespace-nowrap text-xs text-slate-400">{dateTime(entry.modified)}</td>
                    <td className="mono text-xs text-slate-500">{entry.mode}</td>
                    <td>
                      <div className="flex items-center justify-end gap-1.5">
                        {!entry.isDir && (
                          <a
                            href={`/api/v1/files/download?path=${encodeURIComponent(entry.path)}`}
                            className="btn-icon"
                            title="Download"
                            aria-label="Download"
                          >
                            <Download className="h-3.5 w-3.5" />
                          </a>
                        )}
                        {canWrite && (
                          <>
                            <IconButton label="Rename" onClick={() => setRenameTarget(entry)}>
                              <FilePenLine className="h-3.5 w-3.5" />
                            </IconButton>
                            <IconButton label="Delete" className="text-rose-300" onClick={() => setDeleteTarget(entry)}>
                              <Trash2 className="h-3.5 w-3.5" />
                            </IconButton>
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <p className="mt-3 text-[11px] text-slate-500">
        Uploads are limited to 256 MiB. Symlinks that escape a configured root are rejected by the server.
      </p>

      {mkdirOpen && (
        <NameModal
          title="Create folder"
          label="Folder name"
          onClose={() => setMkdirOpen(false)}
          onSubmit={async (name) => {
            await api.post("/api/v1/files/mkdir", { path, name });
            setMkdirOpen(false);
            setNotice(`Folder ${name} created.`);
            await load(path);
          }}
        />
      )}

      {renameTarget && (
        <NameModal
          title={`Rename ${renameTarget.name}`}
          label="New name"
          initial={renameTarget.name}
          onClose={() => setRenameTarget(null)}
          onSubmit={async (name) => {
            await api.post("/api/v1/files/rename", { path: renameTarget.path, newName: name });
            setRenameTarget(null);
            setNotice("Renamed.");
            await load(path);
          }}
        />
      )}

      {deleteTarget && (
        <DeleteModal
          entry={deleteTarget}
          onClose={() => setDeleteTarget(null)}
          onDeleted={() => {
            setDeleteTarget(null);
            setNotice(`${deleteTarget.name} deleted.`);
            void load(path);
          }}
        />
      )}

      {editorTarget && (
        <EditorModal
          entry={editorTarget}
          readOnly={!canWrite}
          onClose={() => setEditorTarget(null)}
          onSaved={() => {
            setEditorTarget(null);
            setNotice(`${editorTarget.name} saved.`);
            void load(path);
          }}
        />
      )}
    </div>
  );
}

function NameModal({
  title,
  label,
  initial = "",
  onClose,
  onSubmit,
}: {
  title: string;
  label: string;
  initial?: string;
  onClose: () => void;
  onSubmit: (name: string) => Promise<void>;
}) {
  const [value, setValue] = useState(initial);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await onSubmit(value.trim());
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} disabled={!value.trim()} onClick={() => void submit()}>
            Save
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <Field label={label} hint="Names cannot contain a path separator.">
        <TextInput value={value} onChange={(e) => setValue(e.target.value)} autoFocus />
      </Field>
    </Modal>
  );
}

function DeleteModal({
  entry,
  onClose,
  onDeleted,
}: {
  entry: FileEntry;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const target = baseName(entry.path);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.del(
        `/api/v1/files?path=${encodeURIComponent(entry.path)}&recursive=${entry.isDir ? "true" : "false"}&confirm=${encodeURIComponent(target)}`,
      );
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
      title={`Delete ${entry.name}`}
      description={entry.isDir ? "The directory and everything inside it will be removed." : "The file will be removed."}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" loading={busy} disabled={confirm !== target} icon={<Trash2 className="h-4 w-4" />} onClick={() => void submit()}>
            Delete
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <Field label={`Type ${target} to confirm`}>
        <TextInput className="mono" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoFocus />
      </Field>
    </Modal>
  );
}

function EditorModal({
  entry,
  readOnly,
  onClose,
  onSaved,
}: {
  entry: FileEntry;
  readOnly: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [content, setContent] = useState("");
  const [original, setOriginal] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    api
      .get<{ content: string }>(`/api/v1/files/content?path=${encodeURIComponent(entry.path)}`)
      .then((res) => {
        if (cancelled) return;
        setContent(res.content ?? "");
        setOriginal(res.content ?? "");
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [entry.path]);

  const save = async () => {
    setError("");
    setBusy(true);
    try {
      await api.put("/api/v1/files/content", { path: entry.path, content });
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
      wide
      title={`Edit ${entry.name}`}
      description={`${entry.path}${readOnly ? " · read-only" : ""}`}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          {!readOnly && (
            <Button
              variant="primary"
              loading={busy}
              disabled={content === original}
              icon={<Save className="h-4 w-4" />}
              onClick={() => void save()}
            >
              Save changes
            </Button>
          )}
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      {loading ? (
        <Spinner label="Loading file" />
      ) : (
        <textarea
          value={content}
          onChange={(e) => setContent(e.target.value)}
          readOnly={readOnly}
          spellCheck={false}
          className="mono h-[50vh] w-full resize-none rounded-lg border border-ink-600/80 bg-ink-950/80 p-4 text-[12px] leading-relaxed text-slate-200 outline-none focus:border-ice-500/60"
        />
      )}
    </Modal>
  );
}
