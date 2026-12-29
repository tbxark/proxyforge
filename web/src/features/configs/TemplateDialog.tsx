import { Copy, Loader2, Plus, RefreshCw, Trash2 } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';
import { Button } from '@/shared/ui/button';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog.tsx';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/shared/ui/dialog';
import { CommitInput } from '@/shared/ui/fields.tsx';
import { Input, Textarea } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Switch } from '@/shared/ui/switch';
import { Select } from '@/shared/ui/select';
import { SLOT_KINDS, TEMPLATE_FORMATS, slotNameError, templateNameError } from '@/features/configs/model.ts';
import type { ConfigsRender, Slot, SlotKind, Template, TemplateFormat } from '@/features/configs/model.ts';
import { previewTemplate } from './api.ts';
import { toFile, useConfigsStore } from '@/features/configs/store.ts';

/** Renders the selected template with its defaults on the backend, so what the preview shows is what the files will be. */
function useTemplatePreview(name: string, key: string) {
  const [preview, setPreview] = useState<ConfigsRender | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [refresh, setRefresh] = useState(0);
  const wantRefresh = useRef(false);
  const status = useConfigsStore(s => s.status);
  useEffect(() => {
    if (status !== 'ready' || !name) return;
    let current = true;
    const force = wantRefresh.current;
    wantRefresh.current = false;
    setBusy(true);
    const timer = setTimeout(() => {
      previewTemplate(toFile(useConfigsStore.getState()), name, force).then(
        (result) => { if (current) { setPreview(result); setError(''); setBusy(false); } },
        (reason) => { if (current) { setError(reason instanceof Error ? reason.message : String(reason)); setBusy(false); } },
      );
    }, 400);
    return () => { current = false; clearTimeout(timer); };
  }, [name, key, refresh, status]);
  return { preview, error, busy, refetch: () => { wantRefresh.current = true; setRefresh(n => n + 1); } };
}

/** The template of a config, opened by double-clicking the config: its body and slots on the left, a trial render with the defaults on the right. */
export function TemplateDialog() {
  const name = useConfigsStore(s => s.editingTemplate);
  const close = useConfigsStore(s => s.editTemplate);
  const template = useConfigsStore(s => s.templates.find(t => t.name === name));
  const { preview, error, busy, refetch } = useTemplatePreview(template ? name : '', JSON.stringify(template));
  const output = preview?.outputs[0];
  return (
    <Dialog open={!!template} onOpenChange={open => !open && close('')}>
      {template && (
        <DialogContent className="flex h-[90dvh] w-[min(1400px,95vw)] flex-col" onOpenAutoFocus={event => event.preventDefault()}>
          <div className="border-b px-5 py-3">
            <DialogTitle className="text-sm font-semibold">Template · {template.name}</DialogTitle>
            <DialogDescription className="text-[11px] text-muted-foreground">Changes save immediately. Configs using this template update too.</DialogDescription>
          </div>
          <div className="flex min-h-0 flex-1 flex-col overflow-y-auto lg:grid lg:grid-cols-2 lg:overflow-hidden">
            <section className="flex shrink-0 flex-col gap-3 border-b p-4 lg:min-h-0 lg:shrink lg:overflow-auto lg:border-r lg:border-b-0">
              <Editor template={template} />
            </section>
            <section className="flex shrink-0 flex-col gap-2 p-4 lg:min-h-0 lg:shrink">
              <div className="flex items-center gap-2">
                <h2 className="text-xs font-medium">Trial render with defaults</h2>
                {busy && <Loader2 className="size-3 animate-spin text-sky-400" />}
                <div className="flex-1" />
                {output?.content && <Button variant="outline" size="icon-sm" title="Copy" onClick={() => { void navigator.clipboard.writeText(output.content); toast.success('Copied'); }}><Copy /></Button>}
                <Button variant="outline" size="icon-sm" title="Re-fetch default subscription links" onClick={refetch}><RefreshCw /></Button>
              </div>
              {error && <p className="rounded-lg bg-red-500/10 px-3 py-2 text-xs whitespace-pre-wrap text-red-300">{error}</p>}
              {preview?.issues.map((issue, index) => <p key={index} className="rounded-lg bg-red-500/10 px-3 py-2 text-xs text-red-300">{issue.message}</p>)}
              {output?.error && <p className="rounded-lg bg-red-500/10 px-3 py-2 font-mono text-xs whitespace-pre-wrap text-red-300">{output.error}</p>}
              {output?.content && <pre className="min-h-56 flex-1 overflow-auto rounded-lg border bg-card p-3 font-mono text-[11px] leading-relaxed">{output.content}</pre>}
            </section>
          </div>
        </DialogContent>
      )}
    </Dialog>
  );
}

function Editor({ template }: { template: Template }) {
  const updateTemplate = useConfigsStore(s => s.updateTemplate);
  const removeTemplate = useConfigsStore(s => s.removeTemplate);
  const addSlot = useConfigsStore(s => s.addSlot);
  const templates = useConfigsStore(s => s.templates);
  const used = useConfigsStore(s => s.nodes.filter(n => n.type === 'config' && (n.data as { template?: string }).template === template.name).length);
  const [confirmDelete, setConfirmDelete] = useState(false);
  return (
    <>
      <div className="grid grid-cols-1 items-end gap-2 sm:grid-cols-[1fr_9rem_auto]">
        <div className="flex flex-col gap-1.5"><Label>Name</Label><CommitInput value={template.name} validate={name => templateNameError(name, templates, template.name)} onCommit={name => updateTemplate(template.name, { name })} /></div>
        <div className="flex flex-col gap-1.5"><Label>Format</Label><Select<TemplateFormat> value={template.format} options={TEMPLATE_FORMATS} onValueChange={format => updateTemplate(template.name, { format, externalPolicies: format === 'surge' ? template.externalPolicies : undefined })} /></div>
        <Button variant="outline" size="icon-sm" title="Delete this template" onClick={() => setConfirmDelete(true)}><Trash2 /></Button>
      </div>
      {template.format === 'surge' && (
        <div className="flex flex-col gap-1.5">
          <Label>External policies (comma-separated)</Label>
          <CommitInput
            value={template.externalPolicies?.join(', ') ?? ''}
            placeholder="Optional names supplied outside this profile"
            onCommit={value => {
              const names = value.split(',').map(name => name.trim()).filter(Boolean);
              updateTemplate(template.name, { externalPolicies: names.length ? names : undefined });
            }}
          />
        </div>
      )}
      <ConfirmDialog
        open={confirmDelete}
        onOpenChange={setConfirmDelete}
        title={`Delete template "${template.name}"?`}
        description={`${used} config(s) using it will keep their name and output path, but lose their slot wiring.`}
        confirmLabel="Delete template"
        danger
        onConfirm={() => removeTemplate(template.name)}
      />
      <div className="flex min-h-72 flex-1 flex-col gap-1.5">
        <Label>Body</Label>
        <Textarea className="min-h-0 flex-1 resize-none whitespace-pre" spellCheck={false} wrap="off" value={template.body} onChange={e => updateTemplate(template.name, { body: e.target.value })} />
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          Go text/template; get a slot with <code>{'{{ .Slots.name }}'}</code>. Text slots are strings; rules slots have <code>.Clash</code>, <code>.Surge</code>, <code>.DomainSets "Proxy"</code> (URLs by policy), <code>.SingboxRules</code>, <code>.SingboxRuleSet</code>;
          link slots have <code>.URL</code>; fetched sing-box and Surge links also have <code>.Names</code> (node names). sing-box has <code>.Outbounds</code>; Surge has <code>.Lines</code> and <code>.Text</code> (<code>[Proxy]</code> lines). Functions: <code>json</code> <code>indent n</code> <code>list</code> <code>concat</code> <code>join</code>.
        </p>
      </div>
      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-start gap-x-2 gap-y-1">
          <Label className="pt-0.5">Slots</Label>
          <span className="text-[11px] text-muted-foreground">Filled by wires; unwired slots use the default (a link's default is its address)</span>
          <div className="flex-1" />
          <Button size="xs" variant="outline" onClick={() => addSlot(template.name)}><Plus />Add slot</Button>
        </div>
        {template.slots.map(slot => <SlotRow key={slot.name} template={template.name} slot={slot} siblings={template.slots} />)}
      </div>
    </>
  );
}

function SlotRow({ template, slot, siblings }: { template: string; slot: Slot; siblings: Slot[] }) {
  const updateSlot = useConfigsStore(s => s.updateSlot);
  const removeSlot = useConfigsStore(s => s.removeSlot);
  const patch = (change: Partial<Slot>) => updateSlot(template, slot.name, change);
  return (
    <div className="flex flex-col gap-1.5 rounded-lg border bg-card/50 p-2">
      <div className="flex items-center gap-2">
        <CommitInput className="min-w-0 flex-1 font-mono" value={slot.name} placeholder="slot_name" validate={name => slotNameError(name, siblings, slot.name)} onCommit={name => patch({ name })} />
        <Select<SlotKind> className="w-28" value={slot.kind} options={SLOT_KINDS} onValueChange={kind => patch({ kind, format: kind === 'link' ? (slot.format ?? 'singbox') : undefined, urlOnly: undefined })} />
        {slot.kind === 'link' && <Select<TemplateFormat> className="w-36" value={slot.format ?? 'singbox'} options={TEMPLATE_FORMATS} onValueChange={format => patch({ format, urlOnly: undefined })} />}
        <Button variant="ghost" size="icon-xs" title="Delete slot" onClick={() => removeSlot(template, slot.name)}><Trash2 /></Button>
      </div>
      {slot.kind === 'link' && slot.format === 'surge' && (
        <label className="flex cursor-pointer items-center justify-between gap-2 text-xs">
          <span>URL only · Surge downloads the subscription via <code>policy-path</code></span>
          <Switch checked={slot.urlOnly ?? false} onCheckedChange={checked => patch({ urlOnly: checked || undefined })} />
        </label>
      )}
      {slot.kind === 'link'
        ? <Input value={slot.default} placeholder="Default link https://… (optional)" onChange={e => patch({ default: e.target.value })} />
        : <Textarea rows={slot.kind === 'rules' ? 3 : 2} spellCheck={false} wrap="off" className="whitespace-pre" value={slot.default} placeholder={slot.kind === 'rules' ? 'Default rules (Surge format, optional)' : 'Default text (optional)'} onChange={e => patch({ default: e.target.value })} />}
    </div>
  );
}
