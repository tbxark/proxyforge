import { AlertTriangle, CheckCircle2, Loader2 } from 'lucide-react';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { toast } from 'sonner';
import { useShallow } from 'zustand/react/shallow';
import { isDirty, useConfigsStore } from '@/features/configs/store.ts';

/** Where the configs file stands: saved, saving, or why it is not. */
export function ConfigsStatus() {
  const dirty = useConfigsStore(isDirty);
  const { status, path, saving, saveError, conflict } = useConfigsStore(useShallow(s => ({ status: s.status, path: s.path, saving: s.saving, saveError: s.saveError, conflict: s.conflict })));
  if (status !== 'ready') return null;
  const label = saving ? 'Saving…' : conflict ? 'File changed externally' : saveError ? 'Save failed' : dirty ? 'Unsaved changes' : 'Saved';
  return (
    <>
      <Badge variant={conflict || saveError ? 'destructive' : dirty || saving ? 'warning' : 'success'} title={saveError || path}>
        {saving ? <Loader2 className="size-3 animate-spin" /> : saveError || dirty ? <AlertTriangle className="size-3" /> : <CheckCircle2 className="size-3" />}
        <span className="hidden max-w-[18rem] truncate xl:inline-block xl:align-middle">{path.split('/').slice(-2).join('/')} · </span>
        {label}
      </Badge>
      {conflict && <ConflictActions />}
    </>
  );
}

function ConflictActions() {
  const load = useConfigsStore(s => s.load);
  const save = useConfigsStore(s => s.save);
  return (
    <span className="flex flex-wrap items-center gap-1.5 text-xs">
      File changed on disk:
      <Button size="xs" variant="outline" onClick={() => void load().then(() => toast.success('Loaded disk version'))}>Load disk version</Button>
      <Button size="xs" variant="outline" onClick={() => void save(true)}>Overwrite with this</Button>
    </span>
  );
}
