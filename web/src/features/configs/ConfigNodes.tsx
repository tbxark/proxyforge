import { Handle, Position, useUpdateNodeInternals } from '@xyflow/react';
import type { NodeProps } from '@xyflow/react';
import { FileCog, FileText, Link2, ListFilter, Trash2 } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { Advanced, Field } from '@/shared/ui/fields.tsx';
import { Input, Textarea } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { Select } from '@/shared/ui/select';
import { Switch } from '@/shared/ui/switch';
import { TEMPLATE_FORMATS, formatRewrites, parseRewrites } from '@/features/configs/model.ts';
import type { ConfigData, ConfigNodeKind, LinkData, RulesData, SlotKind, TemplateFormat, TextData, URLRewrite } from '@/features/configs/model.ts';
import { cn } from '@/shared/lib/utils';
import { useConfigsStore } from '@/features/configs/store.ts';
import type { CanvasNode } from '@/features/configs/store.ts';

/** One colour per kind of slot, shared by the connection points of the sources and of the slots they fit. */
export const KIND_COLOR: Record<SlotKind, { handle: string; stroke: string; label: string }> = {
  link: { handle: '!border-emerald-400 !bg-emerald-950', stroke: '#34d399', label: 'Subscription link' },
  rules: { handle: '!border-amber-400 !bg-amber-950', stroke: '#fbbf24', label: 'Rules' },
  text: { handle: '!border-sky-400 !bg-sky-950', stroke: '#38bdf8', label: 'Text' },
};

/** Selectors must return what is already in the store (a new array every time would loop forever), so filter outside of them. */
function useNodeIssues(nodeId: string) {
  const preview = useConfigsStore(s => s.preview);
  return useMemo(() => preview?.issues.filter(i => i.nodeId === nodeId) ?? [], [preview, nodeId]);
}

function Card({ id, selected, icon, accent, width = 280, title, onTitle, children }: { id: string; selected?: boolean; icon: ReactNode; accent: string; width?: number; title: string; onTitle: (name: string) => void; children: ReactNode }) {
  const removeNode = useConfigsStore(s => s.removeNode);
  const issues = useNodeIssues(id);
  const hasError = issues.some(i => i.level === 'error');
  return (
    <div
      className={cn('relative rounded-2xl border border-border bg-card/95 text-foreground shadow-2xl backdrop-blur-xl transition-[box-shadow,border-color] duration-150 ease-out', selected && 'border-primary ring-2 ring-primary/60', hasError && !selected && 'border-red-500/60 ring-1 ring-red-500/40')}
      style={{ width }}
    >
      <div className="flex cursor-grab items-center gap-2 rounded-t-2xl border-b border-border bg-muted/50 px-3 py-2 active:cursor-grabbing">
        <div className={cn('flex size-6 shrink-0 items-center justify-center rounded-lg border border-border [&_svg]:size-3.5', accent)}>{icon}</div>
        <Input className="nodrag h-6 min-w-0 flex-1 border-transparent bg-transparent px-1 text-base font-bold shadow-none sm:text-xs" value={title} onChange={e => onTitle(e.target.value)} />
        <button type="button" title="Delete node" onClick={() => removeNode(id)} className="nodrag nopan cursor-pointer rounded-md p-1 text-muted-foreground transition-colors hover:bg-red-500/10 hover:text-red-400"><Trash2 className="size-3.5" /></button>
      </div>
      <div className="nodrag nopan flex flex-col gap-2.5 p-3">{children}</div>
      {issues.length > 0 && (
        <div className="nodrag nopan mx-3 mb-3 flex flex-col gap-1">
          {issues.slice(0, 3).map((issue, index) => (
            <p key={index} className={cn('rounded-md px-2 py-1 text-[11px] leading-snug', issue.level === 'error' ? 'bg-red-500/10 text-red-300' : 'bg-amber-500/10 text-amber-300')}>{issue.message}</p>
          ))}
        </div>
      )}
    </div>
  );
}

function Out({ kind }: { kind: SlotKind }) {
  return (
    // pr-3 keeps the label clear of the connection point, which sits on the card's edge.
    <div className="relative -mr-3 flex h-4 items-center justify-end gap-2 pr-3">
      <span className="whitespace-nowrap text-[11px] text-muted-foreground">Output · {KIND_COLOR[kind].label}</span>
      <Handle type="source" position={Position.Right} id="out" className={cn('!size-3.5 !rounded-full !border-2 !shadow-md transition-transform duration-150 ease-out hover:!scale-125', KIND_COLOR[kind].handle)} />
    </div>
  );
}

const field = (label: string, child: ReactNode) => (
  <div className="flex flex-col gap-1.5"><Label>{label}</Label>{child}</div>
);

export function LinkNode({ id, data, selected }: NodeProps<CanvasNode>) {
  const d = data as unknown as LinkData;
  const update = useConfigsStore(s => s.updateData);
  return (
    <Card id={id} selected={selected} icon={<Link2 />} accent="bg-emerald-500/15 text-emerald-300" title={d.name} onTitle={name => update(id, { name })}>
      {field('URL', <Input value={d.url} placeholder="https://…" onChange={e => update(id, { url: e.target.value })} />)}
      {field('Served format', <Select<TemplateFormat> value={d.format} options={TEMPLATE_FORMATS} onValueChange={format => update(id, { format })} />)}
      {(d.format === 'singbox' || d.format === 'surge') && (
        <>
          {field('Name prefix', <Input value={d.prefix} placeholder="e.g. WC-" onChange={e => update(id, { prefix: e.target.value })} />)}
          <label className="flex cursor-pointer items-center justify-between gap-2 text-[11px] text-muted-foreground">Strip spaces and emoji from names<Switch checked={d.stripEmoji} onCheckedChange={stripEmoji => update(id, { stripEmoji })} /></label>
        </>
      )}
      <Out kind="link" />
    </Card>
  );
}

function RewriteField({
  label,
  value,
  placeholder,
  onChange,
}: {
  label: string;
  value?: URLRewrite[];
  placeholder: string;
  onChange: (value: URLRewrite[] | undefined) => void;
}) {
  const formatted = formatRewrites(value);
  const [draft, setDraft] = useState(formatted);
  useEffect(() => { setDraft(formatted); }, [formatted]);
  const [error, setError] = useState('');
  const commit = () => {
    const { rewrites, error: err } = parseRewrites(draft);
    if (err) {
      setError(err);
      return;
    }
    setError('');
    if (formatRewrites(rewrites) !== formatted) onChange(rewrites);
  };
  return (
    <Field label={label} hint="One rule per line: from -> to (leave blank for default)">
      <Textarea
        rows={3}
        spellCheck={false}
        wrap="off"
        className="whitespace-pre font-mono"
        value={draft}
        placeholder={placeholder}
        onChange={(e) => {
          setDraft(e.target.value);
          setError('');
        }}
        onBlur={commit}
      />
      {error && <p className="text-[11px] text-red-400">{error}</p>}
    </Field>
  );
}

export function RulesNode({ id, data, selected }: NodeProps<CanvasNode>) {
  const d = data as unknown as RulesData;
  const update = useConfigsStore(s => s.updateData);
  return (
    <Card id={id} selected={selected} icon={<ListFilter />} accent="bg-amber-500/15 text-amber-300" width={340} title={d.name} onTitle={name => update(id, { name })}>
      {field('Rules (Surge format)', <Textarea rows={8} spellCheck={false} wrap="off" className="whitespace-pre" value={d.text} placeholder="RULE-SET,https://…/Google.list,Proxy" onChange={e => update(id, { text: e.target.value })} />)}
      <Advanced title="Rule-set options (URL rewrites, detour)">
        <Field label="sing-box download_detour" hint="Outbound tag used to download remote .srs rule sets (optional)">
          <Input
            className="font-mono"
            value={d.downloadDetour ?? ''}
            placeholder="None (omit)"
            spellCheck={false}
            onChange={e => update(id, { downloadDetour: e.target.value.trim() || undefined })}
          />
        </Field>
        <RewriteField
          label="Clash URL rewrites"
          value={d.clashRewrites}
          placeholder={'/Surge/ -> /Clash/\n.list -> .yaml'}
          onChange={clashRewrites => update(id, { clashRewrites })}
        />
        <RewriteField
          label="sing-box URL rewrites"
          value={d.singboxRewrites}
          placeholder={'/Surge/ -> /SingBox/\n.list -> .srs'}
          onChange={singboxRewrites => update(id, { singboxRewrites })}
        />
      </Advanced>
      <Out kind="rules" />
    </Card>
  );
}

export function TextNode({ id, data, selected }: NodeProps<CanvasNode>) {
  const d = data as unknown as TextData;
  const update = useConfigsStore(s => s.updateData);
  return (
    <Card id={id} selected={selected} icon={<FileText />} accent="bg-sky-500/15 text-sky-300" width={340} title={d.name} onTitle={name => update(id, { name })}>
      {field('Text', <Textarea rows={8} spellCheck={false} wrap="off" className="whitespace-pre" value={d.text} onChange={e => update(id, { text: e.target.value })} />)}
      <Out kind="text" />
    </Card>
  );
}

export function ConfigNode({ id, data, selected }: NodeProps<CanvasNode>) {
  const d = data as unknown as ConfigData;
  const update = useConfigsStore(s => s.updateData);
  const newTemplateFor = useConfigsStore(s => s.newTemplateFor);
  const templates = useConfigsStore(s => s.templates);
  const edges = useConfigsStore(s => s.edges);
  const wired = useMemo(() => new Set(edges.filter(e => e.target === id).map(e => e.targetHandle)), [edges, id]);
  const template = templates.find(t => t.name === d.template);
  const updateInternals = useUpdateNodeInternals();
  const slotKey = template?.slots.map(s => `${s.name}:${s.kind}`).join(',') ?? '';
  useEffect(() => updateInternals(id), [id, slotKey, updateInternals]);
  return (
    <Card id={id} selected={selected} icon={<FileCog />} accent="bg-violet-500/15 text-violet-300" width={300} title={d.name} onTitle={name => update(id, { name })}>
      {field('Template', (
        <Select<string>
          value={d.template || '__none'}
          options={[{ value: '__none', label: 'Choose template…' }, ...templates.map(t => ({ value: t.name, label: `${t.name} · ${t.format}` })), { value: '__new', label: '+ New template…' }]}
          onValueChange={value => (value === '__new' ? newTemplateFor(id) : update(id, { template: value === '__none' ? '' : value }))}
        />
      ))}
      <p className="text-[11px] text-muted-foreground/70">Double-click empty space to edit the template</p>
      {field('Output file', <Input value={d.out} placeholder="clash/config.yaml" onChange={e => update(id, { out: e.target.value })} />)}
      {template && template.slots.length > 0 && (
        <div className="-mx-3 mt-1 flex flex-col border-t border-border pt-2">
          {template.slots.map(slot => (
            <div key={slot.name} className="relative flex h-6 items-center gap-2 px-3">
              <Handle type="target" position={Position.Left} id={slot.name} className={cn('!size-3.5 !rounded-full !border-2 !shadow-md transition-transform duration-150 ease-out', KIND_COLOR[slot.kind].handle)} />
              <span className="min-w-0 flex-1 truncate font-mono text-[11px]">{slot.name}</span>
              <span className="text-[11px] text-muted-foreground">{KIND_COLOR[slot.kind].label}{slot.kind === 'link' ? ` · ${slot.format}${slot.urlOnly ? ' URL' : ''}` : ''}</span>
              <span className={cn('rounded px-1 text-[11px]', wired.has(slot.name) ? 'bg-emerald-500/15 text-emerald-300' : 'bg-muted/50 text-muted-foreground/70')}>{wired.has(slot.name) ? 'Connected' : 'Default'}</span>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}

export const CONFIG_NODE_TYPES = { link: LinkNode, rules: RulesNode, text: TextNode, config: ConfigNode };

export const ADD_MENU: Array<{ kind: ConfigNodeKind; label: string; hint: string; icon: typeof Link2 }> = [
  { kind: 'link', label: 'Subscription link', hint: 'Provider or self-hosted subscription URL', icon: Link2 },
  { kind: 'rules', label: 'Rules', hint: 'Surge-format rule list', icon: ListFilter },
  { kind: 'text', label: 'Text', hint: 'Free text, e.g. a header', icon: FileText },
  { kind: 'config', label: 'Config', hint: 'Pick a template, wire it up, generate a file', icon: FileCog },
];
